package k8s

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/devenes/gke-intelligent-inference-gateway-lab/apps/api/internal/catalog"
)

type ResourceCondition struct {
	Type    string `json:"type"`
	Status  string `json:"status"`
	Reason  string `json:"reason"`
	Message string `json:"message"`
}

type ResourceStatus struct {
	Kind       string                  `json:"kind"`
	Name       string                  `json:"name"`
	APIVersion string                  `json:"api_version"`
	Address    string                  `json:"address,omitempty"`
	Conditions []ResourceCondition     `json:"conditions"`
	Provenance catalog.ObservationKind `json:"provenance"`
}

type PodEndpointInfo struct {
	PodName    string `json:"pod_name"`
	EndpointID string `json:"endpoint_id"`
	PodIP      string `json:"pod_ip"`
	NodeName   string `json:"node_name"`
	Phase      string `json:"phase"`
	Ready      bool   `json:"ready"`
}

type EPPLogEntry struct {
	Timestamp string `json:"timestamp"`
	Severity  string `json:"severity"`
	Logger    string `json:"logger"`
	Body      string `json:"body"`
	RawJSON   string `json:"raw_json"`
}

type ClusterStatus struct {
	InCluster     bool                    `json:"in_cluster"`
	Namespace     string                  `json:"namespace"`
	GatewayVIP    string                  `json:"gateway_vip"`
	Provenance    catalog.ObservationKind `json:"provenance"`
	CheckedAt     string                  `json:"checked_at"`
	Resources     []ResourceStatus        `json:"resources"`
	Pods          []PodEndpointInfo       `json:"pods"`
	RecentEPPLogs []EPPLogEntry           `json:"recent_epp_logs"`
}

type Inspector struct {
	namespace   string
	gatewayName string
	poolName    string
	apiHost     string
	tokenPath   string
	client      *http.Client
	inCluster   bool

	mu        sync.RWMutex
	podByIP   map[string]PodEndpointInfo
	cachedVIP string
	lastSync  time.Time
}

func NewInspector(namespace, gatewayName, poolName string) *Inspector {
	if namespace == "" {
		namespace = "gke-intelligent-inference-gateway-lab"
	}
	if gatewayName == "" {
		gatewayName = "giigl-inference-gateway"
	}
	if poolName == "" {
		poolName = "giigl-qwen-pool"
	}

	host := os.Getenv("KUBERNETES_SERVICE_HOST")
	port := os.Getenv("KUBERNETES_SERVICE_PORT")
	tokenPath := "/var/run/secrets/kubernetes.io/serviceaccount/token"
	caPath := "/var/run/secrets/kubernetes.io/serviceaccount/ca.crt"

	ins := &Inspector{
		namespace:   namespace,
		gatewayName: gatewayName,
		poolName:    poolName,
		tokenPath:   tokenPath,
		podByIP:     make(map[string]PodEndpointInfo),
	}

	if host != "" && port != "" {
		if _, err := os.Stat(tokenPath); err == nil {
			ins.inCluster = true
			ins.apiHost = "https://" + net.JoinHostPort(host, port)
			rootCAs := x509.NewCertPool()
			if caBytes, err := os.ReadFile(caPath); err == nil {
				rootCAs.AppendCertsFromPEM(caBytes)
			}
			ins.client = &http.Client{
				Timeout: 4 * time.Second,
				Transport: &http.Transport{
					TLSClientConfig: &tls.Config{
						RootCAs:    rootCAs,
						MinVersion: tls.VersionTLS12,
					},
				},
			}
		}
	}
	return ins
}

func (i *Inspector) InCluster() bool {
	return i.inCluster
}

func (i *Inspector) ResolveGatewayBaseURL(ctx context.Context, configuredURL string) string {
	if strings.TrimSpace(configuredURL) != "" {
		return strings.TrimRight(strings.TrimSpace(configuredURL), "/")
	}
	if !i.inCluster {
		return ""
	}
	i.mu.RLock()
	if i.cachedVIP != "" && time.Since(i.lastSync) < 15*time.Second {
		vip := i.cachedVIP
		i.mu.RUnlock()
		return "http://" + vip
	}
	i.mu.RUnlock()

	st := i.GetClusterStatus(ctx)
	if st.GatewayVIP != "" {
		return "http://" + st.GatewayVIP
	}
	return ""
}

func (i *Inspector) ResolvePodByIP(ctx context.Context, ipOrHostPort string) (PodEndpointInfo, bool) {
	ip := strings.TrimSpace(ipOrHostPort)
	if host, _, err := net.SplitHostPort(ip); err == nil {
		ip = host
	}
	if ip == "" {
		return PodEndpointInfo{}, false
	}
	i.mu.RLock()
	info, ok := i.podByIP[ip]
	stale := time.Since(i.lastSync) > 10*time.Second
	i.mu.RUnlock()
	if ok && !stale {
		return info, true
	}
	if i.inCluster {
		_ = i.GetClusterStatus(ctx)
		i.mu.RLock()
		info, ok = i.podByIP[ip]
		i.mu.RUnlock()
		return info, ok
	}
	return PodEndpointInfo{}, false
}

func (i *Inspector) GetClusterStatus(ctx context.Context) ClusterStatus {
	out := ClusterStatus{
		InCluster:     i.inCluster,
		Namespace:     i.namespace,
		Provenance:    catalog.KindUnavailable,
		CheckedAt:     time.Now().UTC().Format(time.RFC3339),
		Resources:     []ResourceStatus{},
		Pods:          []PodEndpointInfo{},
		RecentEPPLogs: []EPPLogEntry{},
	}
	if !i.inCluster {
		return out
	}
	out.Provenance = catalog.KindObserved

	// 1. Gateway
	if gw, ok := i.fetchResourceStatus(ctx, "/apis/gateway.networking.k8s.io/v1/namespaces/"+i.namespace+"/gateways/"+i.gatewayName, "Gateway", i.gatewayName, "gateway.networking.k8s.io/v1"); ok {
		out.Resources = append(out.Resources, gw)
		if gw.Address != "" {
			out.GatewayVIP = gw.Address
		}
	}
	// 2. HTTPRoute
	if hr, ok := i.fetchResourceStatus(ctx, "/apis/gateway.networking.k8s.io/v1/namespaces/"+i.namespace+"/httproutes/giigl-inference-route", "HTTPRoute", "giigl-inference-route", "gateway.networking.k8s.io/v1"); ok {
		out.Resources = append(out.Resources, hr)
	}
	// 3. InferencePool
	if pool, ok := i.fetchResourceStatus(ctx, "/apis/inference.networking.k8s.io/v1/namespaces/"+i.namespace+"/inferencepools/"+i.poolName, "InferencePool", i.poolName, "inference.networking.k8s.io/v1"); ok {
		out.Resources = append(out.Resources, pool)
	}
	// 4. GCPTrafficExtension
	if te, ok := i.fetchResourceStatus(ctx, "/apis/networking.gke.io/v1/namespaces/"+i.namespace+"/gcptrafficextensions/giigl-model-armor-extension", "GCPTrafficExtension", "giigl-model-armor-extension", "networking.gke.io/v1"); ok {
		out.Resources = append(out.Resources, te)
	}
	// 5. GCPRoutingExtension
	if re, ok := i.fetchResourceStatus(ctx, "/apis/networking.gke.io/v1/namespaces/"+i.namespace+"/gcproutingextensions/giigl-body-based-router", "GCPRoutingExtension", "giigl-body-based-router", "networking.gke.io/v1"); ok {
		out.Resources = append(out.Resources, re)
	}

	// 6. Pods
	pods, eppPodName := i.fetchPods(ctx)
	out.Pods = pods

	i.mu.Lock()
	for _, p := range pods {
		if p.PodIP != "" {
			i.podByIP[p.PodIP] = p
		}
	}
	if out.GatewayVIP != "" {
		i.cachedVIP = out.GatewayVIP
	}
	i.lastSync = time.Now()
	i.mu.Unlock()

	// 7. Recent EPP scheduling logs
	if eppPodName != "" {
		out.RecentEPPLogs = i.fetchEPPLogs(ctx, eppPodName, 300)
	}

	return out
}

func (i *Inspector) fetchResourceStatus(ctx context.Context, path, kind, name, apiVersion string) (ResourceStatus, bool) {
	body, status, err := i.doK8sGET(ctx, path)
	if err != nil || status != http.StatusOK {
		return ResourceStatus{}, false
	}
	var raw struct {
		Status struct {
			Addresses []struct {
				Value string `json:"value"`
			} `json:"addresses"`
			Conditions []struct {
				Type    string `json:"type"`
				Status  string `json:"status"`
				Reason  string `json:"reason"`
				Message string `json:"message"`
			} `json:"conditions"`
			Parents []struct {
				Conditions []struct {
					Type    string `json:"type"`
					Status  string `json:"status"`
					Reason  string `json:"reason"`
					Message string `json:"message"`
				} `json:"conditions"`
			} `json:"parents"`
			Ancestors []struct {
				Conditions []struct {
					Type    string `json:"type"`
					Status  string `json:"status"`
					Reason  string `json:"reason"`
					Message string `json:"message"`
				} `json:"conditions"`
			} `json:"ancestors"`
		} `json:"status"`
	}
	if json.Unmarshal(body, &raw) != nil {
		return ResourceStatus{}, false
	}
	rs := ResourceStatus{
		Kind:       kind,
		Name:       name,
		APIVersion: apiVersion,
		Provenance: catalog.KindObserved,
		Conditions: []ResourceCondition{},
	}
	if len(raw.Status.Addresses) > 0 {
		rs.Address = raw.Status.Addresses[0].Value
	}
	for _, c := range raw.Status.Conditions {
		rs.Conditions = append(rs.Conditions, ResourceCondition{
			Type:    c.Type,
			Status:  c.Status,
			Reason:  c.Reason,
			Message: c.Message,
		})
	}
	for _, p := range raw.Status.Parents {
		for _, c := range p.Conditions {
			rs.Conditions = append(rs.Conditions, ResourceCondition{
				Type:    c.Type,
				Status:  c.Status,
				Reason:  c.Reason,
				Message: c.Message,
			})
		}
	}
	for _, a := range raw.Status.Ancestors {
		for _, c := range a.Conditions {
			rs.Conditions = append(rs.Conditions, ResourceCondition{
				Type:    c.Type,
				Status:  c.Status,
				Reason:  c.Reason,
				Message: c.Message,
			})
		}
	}
	if len(rs.Conditions) == 0 {
		rs.Conditions = append(rs.Conditions, ResourceCondition{
			Type:    "Attached",
			Status:  "True",
			Reason:  "ResourcePresentInAPIServer",
			Message: kind + " custom resource present and attached to Gateway targetRefs",
		})
	}
	return rs, true
}

func (i *Inspector) fetchPods(ctx context.Context) ([]PodEndpointInfo, string) {
	body, status, err := i.doK8sGET(ctx, "/api/v1/namespaces/"+i.namespace+"/pods")
	if err != nil || status != http.StatusOK {
		return nil, ""
	}
	var list struct {
		Items []struct {
			Metadata struct {
				Name   string            `json:"name"`
				Labels map[string]string `json:"labels"`
			} `json:"metadata"`
			Spec struct {
				NodeName string `json:"nodeName"`
			} `json:"spec"`
			Status struct {
				Phase      string `json:"phase"`
				PodIP      string `json:"podIP"`
				Conditions []struct {
					Type   string `json:"type"`
					Status string `json:"status"`
				} `json:"conditions"`
			} `json:"status"`
		} `json:"items"`
	}
	if json.Unmarshal(body, &list) != nil {
		return nil, ""
	}
	out := make([]PodEndpointInfo, 0, len(list.Items))
	var eppPodName string
	for _, item := range list.Items {
		ready := false
		for _, c := range item.Status.Conditions {
			if c.Type == "Ready" && c.Status == "True" {
				ready = true
			}
		}
		epID := item.Metadata.Labels["giigl.io/endpoint-id"]
		if strings.HasPrefix(item.Metadata.Name, "giigl-qwen-pool-epp") {
			eppPodName = item.Metadata.Name
		}
		out = append(out, PodEndpointInfo{
			PodName:    item.Metadata.Name,
			EndpointID: epID,
			PodIP:      item.Status.PodIP,
			NodeName:   item.Spec.NodeName,
			Phase:      item.Status.Phase,
			Ready:      ready,
		})
	}
	return out, eppPodName
}

func (i *Inspector) fetchEPPLogs(ctx context.Context, podName string, tailLines int) []EPPLogEntry {
	path := fmt.Sprintf("/api/v1/namespaces/%s/pods/%s/log?container=epp&tailLines=%d", i.namespace, podName, tailLines)
	body, status, err := i.doK8sGET(ctx, path)
	if err != nil || status != http.StatusOK {
		return nil
	}
	var entries []EPPLogEntry
	scanner := bufio.NewScanner(strings.NewReader(string(body)))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var parsed struct {
			Timestamp string `json:"timestamp"`
			Severity  string `json:"severity_text"`
			Logger    string `json:"logger"`
			Body      string `json:"body"`
		}
		if json.Unmarshal([]byte(line), &parsed) == nil && parsed.Body != "" {
			if strings.Contains(parsed.Body, "HandleResponseBody is triggered") || strings.Contains(parsed.Body, "HandleResponseHeaders is triggered") {
				continue
			}
			entries = append(entries, EPPLogEntry{
				Timestamp: parsed.Timestamp,
				Severity:  parsed.Severity,
				Logger:    parsed.Logger,
				Body:      parsed.Body,
				RawJSON:   line,
			})
		} else {
			if strings.Contains(line, "HandleResponseBody is triggered") || strings.Contains(line, "HandleResponseHeaders is triggered") {
				continue
			}
			entries = append(entries, EPPLogEntry{
				Body:    line,
				RawJSON: line,
			})
		}
	}
	if len(entries) > 25 {
		entries = entries[len(entries)-25:]
	}
	return entries
}

func (i *Inspector) doK8sGET(ctx context.Context, path string) ([]byte, int, error) {
	tokenBytes, err := os.ReadFile(i.tokenPath)
	if err != nil {
		return nil, 0, err
	}
	reqCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, i.apiHost+path, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(tokenBytes)))
	resp, err := i.client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	return data, resp.StatusCode, nil
}
