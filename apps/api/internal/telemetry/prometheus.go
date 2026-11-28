package telemetry

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/devenes/gke-intelligent-inference-gateway-lab/apps/api/internal/catalog"
)

// LoRARequestsMetric mirrors the latest series of vllm:lora_requests_info
// selected by highest Unix timestamp gauge value, matching EPP's LoRASpec.getLatestMetric().
type LoRARequestsMetric struct {
	MetricPresent       bool                    `json:"metric_present"`
	Provenance          catalog.ObservationKind `json:"provenance"`
	MaxLoRA             int                     `json:"max_lora"`
	RunningLoRAAdapters []string                `json:"running_lora_adapters"`
	WaitingLoRAAdapters []string                `json:"waiting_lora_adapters"`
	LastUpdatedUnix     float64                 `json:"last_updated_unix"`
	RawSeriesCount      int                     `json:"raw_series_count"`
}

// VLLMPodMetrics holds scraped Prometheus metrics and /v1/models inventory for a single vLLM Pod.
type VLLMPodMetrics struct {
	EndpointID          string                  `json:"endpoint_id"`
	PodName             string                  `json:"pod_name"`
	TargetURL           string                  `json:"target_url"`
	Reachable           bool                    `json:"reachable"`
	Provenance          catalog.ObservationKind `json:"provenance"`
	ScrapedAt           string                  `json:"scraped_at"`
	RegisteredModels    []string                `json:"registered_models"`
	ModelsProvenance    catalog.ObservationKind `json:"models_provenance"`
	RequestsRunning     *float64                `json:"requests_running"`
	RequestsWaiting     *float64                `json:"requests_waiting"`
	KVCacheUsagePerc    *float64                `json:"kv_cache_usage_perc"`
	RequestSuccessTotal float64                 `json:"request_success_total"`
	LoRARequestsInfo    LoRARequestsMetric      `json:"lora_requests_info"`
	Error               string                  `json:"error,omitempty"`
}

type EPPMetricsSnapshot struct {
	Reachable        bool                    `json:"reachable"`
	Provenance       catalog.ObservationKind `json:"provenance"`
	ScrapedAt        string                  `json:"scraped_at"`
	ReadyEndpoints   *float64                `json:"ready_endpoints"`
	TotalDecisions   *float64                `json:"total_decisions"`
	RawMetricSamples map[string]float64      `json:"raw_metric_samples"`
	Error            string                  `json:"error,omitempty"`
}

// ParseVLLMMetrics parses the Prometheus text exposition format from a vLLM /metrics endpoint.
func ParseVLLMMetrics(text string) VLLMPodMetrics {
	out := VLLMPodMetrics{
		Reachable:  true,
		Provenance: catalog.KindAggregate,
		ScrapedAt:  time.Now().UTC().Format(time.RFC3339),
		LoRARequestsInfo: LoRARequestsMetric{
			MetricPresent:       false,
			Provenance:          catalog.KindUnavailable,
			RunningLoRAAdapters: []string{},
			WaitingLoRAAdapters: []string{},
		},
	}

	var bestLoRATimestamp float64 = -1
	scanner := bufio.NewScanner(strings.NewReader(text))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name, labels, val, ok := parsePromLine(line)
		if !ok {
			continue
		}

		switch name {
		case "vllm:num_requests_running", "vllm_num_requests_running":
			v := val
			out.RequestsRunning = &v
		case "vllm:num_requests_waiting", "vllm_num_requests_waiting":
			v := val
			out.RequestsWaiting = &v
		case "vllm:kv_cache_usage_perc", "vllm_kv_cache_usage_perc", "vllm:gpu_cache_usage_perc":
			v := val
			out.KVCacheUsagePerc = &v
		case "vllm:request_success_total", "vllm_request_success_total", "vllm:e2e_request_latency_seconds_count":
			if name == "vllm:request_success_total" || name == "vllm_request_success_total" {
				out.RequestSuccessTotal += val
			} else if out.RequestSuccessTotal == 0 {
				out.RequestSuccessTotal += val
			}
		case "vllm:lora_requests_info", "vllm_lora_requests_info":
			out.LoRARequestsInfo.RawSeriesCount++
			if val > bestLoRATimestamp {
				bestLoRATimestamp = val
				out.LoRARequestsInfo.MetricPresent = true
				out.LoRARequestsInfo.Provenance = catalog.KindAggregate
				out.LoRARequestsInfo.LastUpdatedUnix = val
				if maxStr, ok := labels["max_lora"]; ok {
					if m, err := strconv.Atoi(maxStr); err == nil {
						out.LoRARequestsInfo.MaxLoRA = m
					}
				}
				out.LoRARequestsInfo.RunningLoRAAdapters = splitAdapterList(labels["running_lora_adapters"])
				out.LoRARequestsInfo.WaitingLoRAAdapters = splitAdapterList(labels["waiting_lora_adapters"])
			}
		}
	}
	return out
}

// ComputeLoRAAffinityScore implements the exact scoring logic from
// github.com/llm-d/llm-d-router/pkg/epp/framework/plugins/scheduling/scorer/loraaffinity:
//   - 1.0 if targetAdapter is in running_lora_adapters (ActiveModels)
//   - 0.8 if len(ActiveModels U WaitingModels) < max_lora
//   - 0.6 if targetAdapter is in waiting_lora_adapters (WaitingModels)
//   - 0.0 otherwise (pod at max_lora capacity with other adapters)
func ComputeLoRAAffinityScore(info LoRARequestsMetric, targetModel string) (float64, string, catalog.ObservationKind) {
	if !info.MetricPresent {
		return 0.8, "vllm:lora_requests_info series not yet emitted (pod idle prior to first step; default free-slot score 0.8)", catalog.KindDerived
	}
	activeSet := make(map[string]struct{}, len(info.RunningLoRAAdapters))
	unionSet := make(map[string]struct{})
	for _, a := range info.RunningLoRAAdapters {
		activeSet[a] = struct{}{}
		unionSet[a] = struct{}{}
	}
	waitingSet := make(map[string]struct{}, len(info.WaitingLoRAAdapters))
	for _, w := range info.WaitingLoRAAdapters {
		waitingSet[w] = struct{}{}
		unionSet[w] = struct{}{}
	}

	if _, ok := activeSet[targetModel]; ok {
		return 1.0, "adapter currently active in running_lora_adapters (score 1.0)", catalog.KindDerived
	}
	maxLoRA := info.MaxLoRA
	if maxLoRA <= 0 {
		maxLoRA = 1
	}
	if len(unionSet) < maxLoRA {
		return 0.8, "pod has free active LoRA slot below max_lora (score 0.8)", catalog.KindDerived
	}
	if _, ok := waitingSet[targetModel]; ok {
		return 0.6, "adapter queued in waiting_lora_adapters at capacity (score 0.6)", catalog.KindDerived
	}
	return 0.0, "pod active LoRA slot(s) occupied by another adapter at max_lora capacity (score 0.0)", catalog.KindDerived
}

func ParseEPPMetrics(text string) EPPMetricsSnapshot {
	snap := EPPMetricsSnapshot{
		Reachable:        true,
		Provenance:       catalog.KindAggregate,
		ScrapedAt:        time.Now().UTC().Format(time.RFC3339),
		RawMetricSamples: make(map[string]float64),
	}
	var decisions float64
	var hasDecisions bool
	scanner := bufio.NewScanner(strings.NewReader(text))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name, _, val, ok := parsePromLine(line)
		if !ok {
			continue
		}
		if strings.HasPrefix(name, "inference_") || strings.HasPrefix(name, "llm_d_") || strings.HasPrefix(name, "epp_") {
			snap.RawMetricSamples[name] += val
		}
		if strings.Contains(name, "ready_pods") || strings.Contains(name, "pool_ready") || strings.Contains(name, "ready_endpoints") {
			v := val
			snap.ReadyEndpoints = &v
		}
		if strings.Contains(name, "request_total") || strings.Contains(name, "requests_total") || strings.Contains(name, "completions_total") {
			decisions += val
			hasDecisions = true
		}
	}
	if hasDecisions {
		snap.TotalDecisions = &decisions
	}
	return snap
}

func ScrapeVLLMPod(ctx context.Context, client *http.Client, endpointID, podName, baseURL string) VLLMPodMetrics {
	baseURL = strings.TrimRight(baseURL, "/")
	out := VLLMPodMetrics{
		EndpointID:       endpointID,
		PodName:          podName,
		TargetURL:        baseURL,
		Reachable:        false,
		Provenance:       catalog.KindUnavailable,
		ModelsProvenance: catalog.KindUnavailable,
		ScrapedAt:        time.Now().UTC().Format(time.RFC3339),
		RegisteredModels: []string{},
		LoRARequestsInfo: LoRARequestsMetric{
			MetricPresent:       false,
			Provenance:          catalog.KindUnavailable,
			RunningLoRAAdapters: []string{},
			WaitingLoRAAdapters: []string{},
		},
	}
	if baseURL == "" {
		out.Error = "endpoint URL not configured"
		return out
	}

	reqCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	// 1. Scrape /metrics
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, baseURL+"/metrics", nil)
	if err == nil {
		resp, err := client.Do(req)
		if err == nil {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				parsed := ParseVLLMMetrics(string(body))
				parsed.EndpointID = endpointID
				parsed.PodName = podName
				parsed.TargetURL = baseURL
				out = parsed
			} else {
				out.Error = "HTTP " + strconv.Itoa(resp.StatusCode) + " from /metrics"
			}
		} else {
			out.Error = err.Error()
		}
	}

	// 2. Query /v1/models for static registered adapters
	mReq, err := http.NewRequestWithContext(reqCtx, http.MethodGet, baseURL+"/v1/models", nil)
	if err == nil {
		resp, err := client.Do(mReq)
		if err == nil {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				var payload struct {
					Data []struct {
						ID string `json:"id"`
					} `json:"data"`
				}
				if json.Unmarshal(body, &payload) == nil {
					models := make([]string, 0, len(payload.Data))
					for _, d := range payload.Data {
						if d.ID != "" {
							models = append(models, d.ID)
						}
					}
					out.RegisteredModels = models
					out.ModelsProvenance = catalog.KindObserved
					out.Reachable = true
				}
			}
		}
	}
	return out
}

func ScrapeEPP(ctx context.Context, client *http.Client, metricsURL string) EPPMetricsSnapshot {
	if metricsURL == "" {
		return EPPMetricsSnapshot{
			Reachable:  false,
			Provenance: catalog.KindUnavailable,
			ScrapedAt:  time.Now().UTC().Format(time.RFC3339),
			Error:      "EPP metrics URL not configured",
		}
	}
	reqCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, metricsURL, nil)
	if err != nil {
		return EPPMetricsSnapshot{Reachable: false, Provenance: catalog.KindUnavailable, Error: err.Error()}
	}
	resp, err := client.Do(req)
	if err != nil {
		return EPPMetricsSnapshot{Reachable: false, Provenance: catalog.KindUnavailable, Error: err.Error()}
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	if resp.StatusCode != http.StatusOK {
		return EPPMetricsSnapshot{
			Reachable:  false,
			Provenance: catalog.KindUnavailable,
			Error:      "HTTP " + strconv.Itoa(resp.StatusCode),
		}
	}
	return ParseEPPMetrics(string(body))
}

func splitAdapterList(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return []string{}
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		trimmed := strings.TrimSpace(p)
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func parsePromLine(line string) (string, map[string]string, float64, bool) {
	labels := make(map[string]string)
	var metricName, rest string

	openBrace := strings.IndexByte(line, '{')
	if openBrace != -1 {
		closeBrace := strings.LastIndexByte(line, '}')
		if closeBrace == -1 || closeBrace < openBrace {
			return "", nil, 0, false
		}
		metricName = strings.TrimSpace(line[:openBrace])
		labelRaw := line[openBrace+1 : closeBrace]
		rest = strings.TrimSpace(line[closeBrace+1:])
		parseLabels(labelRaw, labels)
	} else {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			return "", nil, 0, false
		}
		metricName = fields[0]
		rest = fields[1]
	}

	valFields := strings.Fields(rest)
	if len(valFields) == 0 {
		return "", nil, 0, false
	}
	val, err := strconv.ParseFloat(valFields[0], 64)
	if err != nil {
		return "", nil, 0, false
	}
	return metricName, labels, val, true
}

func parseLabels(raw string, out map[string]string) {
	i := 0
	n := len(raw)
	for i < n {
		for i < n && (raw[i] == ',' || raw[i] == ' ' || raw[i] == '\t') {
			i++
		}
		if i >= n {
			break
		}
		eq := strings.IndexByte(raw[i:], '=')
		if eq == -1 {
			break
		}
		key := strings.TrimSpace(raw[i : i+eq])
		i += eq + 1
		if i >= n || raw[i] != '"' {
			break
		}
		i++ // skip opening quote
		var sb strings.Builder
		for i < n {
			if raw[i] == '\\' && i+1 < n {
				sb.WriteByte(raw[i+1])
				i += 2
				continue
			}
			if raw[i] == '"' {
				i++ // skip closing quote
				break
			}
			sb.WriteByte(raw[i])
			i++
		}
		out[key] = sb.String()
	}
}
