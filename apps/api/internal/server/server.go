package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/devenes/gke-intelligent-inference-gateway-lab/apps/api/internal/benchmark"
	"github.com/devenes/gke-intelligent-inference-gateway-lab/apps/api/internal/catalog"
	"github.com/devenes/gke-intelligent-inference-gateway-lab/apps/api/internal/k8s"
	"github.com/devenes/gke-intelligent-inference-gateway-lab/apps/api/internal/proxy"
	"github.com/devenes/gke-intelligent-inference-gateway-lab/apps/api/internal/telemetry"
)

type Config struct {
	ListenAddr           string
	MockMode             bool
	ProjectID            string
	Region               string
	Namespace            string
	GatewayName          string
	InferencePoolName    string
	GatewayBaseURL       string
	ModelArmorTemplateID string
	VLLMPodAURL          string
	VLLMPodBURL          string
	EPPMetricsURL        string
	PrometheusURL        string
	JaegerURL            string
	OTLPEndpoint         string
}

type Server struct {
	cfg        Config
	logger     *slog.Logger
	gwClient   *proxy.GatewayClient
	inspector  *k8s.Inspector
	expRunner  *benchmark.Runner
	httpClient *http.Client

	totalRequests atomic.Int64
	totalBlocked  atomic.Int64
	totalErrors   atomic.Int64
}

func New(cfg Config, logger *slog.Logger) *Server {
	if logger == nil {
		logger = slog.Default()
	}
	ins := k8s.NewInspector(cfg.Namespace, cfg.GatewayName, cfg.InferencePoolName)
	gwClient := proxy.NewGatewayClient(proxy.ClientConfig{
		MockMode:             cfg.MockMode,
		GatewayBaseURL:       cfg.GatewayBaseURL,
		GatewayName:          cfg.GatewayName,
		InferencePoolName:    cfg.InferencePoolName,
		ModelArmorTemplateID: cfg.ModelArmorTemplateID,
		Region:               cfg.Region,
		VLLMPodAURL:          cfg.VLLMPodAURL,
		VLLMPodBURL:          cfg.VLLMPodBURL,
		EPPMetricsURL:        cfg.EPPMetricsURL,
		OTLPEndpoint:         cfg.OTLPEndpoint,
		Inspector:            ins,
	})
	expRunner := benchmark.NewRunner(gwClient, cfg.Region, "c3-standard-8", cfg.MockMode)

	return &Server{
		cfg:        cfg,
		logger:     logger,
		gwClient:   gwClient,
		inspector:  ins,
		expRunner:  expRunner,
		httpClient: &http.Client{Timeout: 4 * time.Second},
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", s.handleHealthz)
	mux.HandleFunc("GET /readyz", s.handleReadyz)
	mux.HandleFunc("GET /version", s.handleVersion)
	mux.HandleFunc("GET /metrics", s.handlePromMetrics)

	mux.HandleFunc("GET /api/catalog", s.handleCatalog)
	mux.HandleFunc("GET /api/telemetry", s.handleTelemetry)
	mux.HandleFunc("GET /api/cluster-status", s.handleClusterStatus)
	mux.HandleFunc("GET /api/requests", s.handleListRequests)
	mux.HandleFunc("GET /api/requests/{id}", s.handleGetRequest)
	mux.HandleFunc("POST /api/infer", s.handleInfer)
	mux.HandleFunc("POST /api/infer/stream", s.handleInferStream)
	mux.HandleFunc("GET /api/experiments", s.handleListExperiments)
	mux.HandleFunc("POST /api/experiments/run", s.handleRunExperiment)

	return withCORSAndSecurityHeaders(mux)
}

func (s *Server) handleHealthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":    "ok",
		"mock_mode": s.cfg.MockMode,
		"timestamp": time.Now().UTC().Format(time.RFC3339),
	})
}

func (s *Server) handleReadyz(w http.ResponseWriter, r *http.Request) {
	gwURL := s.inspector.ResolveGatewayBaseURL(r.Context(), s.cfg.GatewayBaseURL)
	writeJSON(w, http.StatusOK, map[string]any{
		"status":      "ready",
		"mock_mode":   s.cfg.MockMode,
		"in_cluster":  s.inspector.InCluster(),
		"gateway_url": gwURL,
	})
}

func (s *Server) handleVersion(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"service":    "giigl-observer-api",
		"version":    "v0.1.0",
		"base_model": catalog.BaseModelID,
		"base_rev":   catalog.BaseModelRevision,
		"adapters":   []string{catalog.AdapterXSumID, catalog.AdapterReceiptID},
		"region":     s.cfg.Region,
		"mock_mode":  s.cfg.MockMode,
		"provenance": s.modeProvenance(),
	})
}

func (s *Server) handlePromMetrics(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	fmt.Fprintf(w, "# HELP giigl_observer_requests_total Total inference requests handled by Observer API.\n")
	fmt.Fprintf(w, "# TYPE giigl_observer_requests_total counter\n")
	fmt.Fprintf(w, "giigl_observer_requests_total %d\n", s.totalRequests.Load())
	fmt.Fprintf(w, "# HELP giigl_observer_blocked_total Total requests blocked by Model Armor.\n")
	fmt.Fprintf(w, "# TYPE giigl_observer_blocked_total counter\n")
	fmt.Fprintf(w, "giigl_observer_blocked_total %d\n", s.totalBlocked.Load())
	fmt.Fprintf(w, "# HELP giigl_observer_errors_total Total upstream errors.\n")
	fmt.Fprintf(w, "# TYPE giigl_observer_errors_total counter\n")
	fmt.Fprintf(w, "giigl_observer_errors_total %d\n", s.totalErrors.Load())
}

func (s *Server) handleCatalog(w http.ResponseWriter, r *http.Request) {
	gwURL := s.inspector.ResolveGatewayBaseURL(r.Context(), s.cfg.GatewayBaseURL)
	writeJSON(w, http.StatusOK, map[string]any{
		"catalog":                 catalog.DefaultCatalog(),
		"mock_mode":               s.cfg.MockMode,
		"provenance":              s.modeProvenance(),
		"project_id":              s.cfg.ProjectID,
		"region":                  s.cfg.Region,
		"namespace":               s.cfg.Namespace,
		"gateway_name":            s.cfg.GatewayName,
		"gateway_base_url":        gwURL,
		"inference_pool_name":     s.cfg.InferencePoolName,
		"model_armor_template_id": s.cfg.ModelArmorTemplateID,
	})
}

type PodAffinityMatrix struct {
	EndpointID string                  `json:"endpoint_id"`
	PodName    string                  `json:"pod_name"`
	Scores     map[string]float64      `json:"scores"`
	Notes      map[string]string       `json:"notes"`
	Provenance catalog.ObservationKind `json:"provenance"`
}

func (s *Server) handleTelemetry(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if s.cfg.MockMode {
		running0 := 0.0
		running1 := 1.0
		kvA := 0.04
		kvB := 0.06
		readyPods := 2.0
		decisions := float64(s.totalRequests.Load())
		podA := telemetry.VLLMPodMetrics{
			EndpointID:          "pod-a",
			PodName:             "giigl-vllm-a-sim",
			TargetURL:           "http://giigl-vllm-a:8000",
			Reachable:           true,
			Provenance:          catalog.KindSimulated,
			ModelsProvenance:    catalog.KindSimulated,
			ScrapedAt:           time.Now().UTC().Format(time.RFC3339),
			RegisteredModels:    []string{catalog.BaseModelID, catalog.AdapterXSumID, catalog.AdapterReceiptID},
			RequestsRunning:     &running1,
			RequestsWaiting:     &running0,
			KVCacheUsagePerc:    &kvA,
			RequestSuccessTotal: 12,
			LoRARequestsInfo: telemetry.LoRARequestsMetric{
				MetricPresent:       true,
				Provenance:          catalog.KindSimulated,
				MaxLoRA:             1,
				RunningLoRAAdapters: []string{catalog.AdapterXSumID},
				WaitingLoRAAdapters: []string{},
				LastUpdatedUnix:     float64(time.Now().Unix()),
				RawSeriesCount:      2,
			},
		}
		podB := telemetry.VLLMPodMetrics{
			EndpointID:          "pod-b",
			PodName:             "giigl-vllm-b-sim",
			TargetURL:           "http://giigl-vllm-b:8000",
			Reachable:           true,
			Provenance:          catalog.KindSimulated,
			ModelsProvenance:    catalog.KindSimulated,
			ScrapedAt:           time.Now().UTC().Format(time.RFC3339),
			RegisteredModels:    []string{catalog.BaseModelID, catalog.AdapterXSumID, catalog.AdapterReceiptID},
			RequestsRunning:     &running0,
			RequestsWaiting:     &running0,
			KVCacheUsagePerc:    &kvB,
			RequestSuccessTotal: 10,
			LoRARequestsInfo: telemetry.LoRARequestsMetric{
				MetricPresent:       true,
				Provenance:          catalog.KindSimulated,
				MaxLoRA:             1,
				RunningLoRAAdapters: []string{},
				WaitingLoRAAdapters: []string{},
				LastUpdatedUnix:     float64(time.Now().Unix()),
				RawSeriesCount:      1,
			},
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"mock_mode":  true,
			"provenance": catalog.KindSimulated,
			"scraped_at": time.Now().UTC().Format(time.RFC3339),
			"vllm_pods":  []telemetry.VLLMPodMetrics{podA, podB},
			"affinity_matrix": []PodAffinityMatrix{
				buildAffinityMatrix(podA, catalog.KindSimulated),
				buildAffinityMatrix(podB, catalog.KindSimulated),
			},
			"epp": telemetry.EPPMetricsSnapshot{
				Reachable:      true,
				Provenance:     catalog.KindSimulated,
				ScrapedAt:      time.Now().UTC().Format(time.RFC3339),
				ReadyEndpoints: &readyPods,
				TotalDecisions: &decisions,
			},
			"cluster": k8s.ClusterStatus{
				InCluster:  false,
				Namespace:  s.cfg.Namespace,
				GatewayVIP: "10.10.0.50 (simulated)",
				Provenance: catalog.KindSimulated,
				CheckedAt:  time.Now().UTC().Format(time.RFC3339),
			},
		})
		return
	}

	clusterStatus := s.inspector.GetClusterStatus(ctx)
	podAName := "giigl-vllm-a"
	podBName := "giigl-vllm-b"
	for _, p := range clusterStatus.Pods {
		if p.EndpointID == "pod-a" {
			podAName = p.PodName
		} else if p.EndpointID == "pod-b" {
			podBName = p.PodName
		}
	}

	podA := telemetry.ScrapeVLLMPod(ctx, s.httpClient, "pod-a", podAName, s.cfg.VLLMPodAURL)
	podB := telemetry.ScrapeVLLMPod(ctx, s.httpClient, "pod-b", podBName, s.cfg.VLLMPodBURL)
	eppSnap := telemetry.ScrapeEPP(ctx, s.httpClient, s.cfg.EPPMetricsURL)

	writeJSON(w, http.StatusOK, map[string]any{
		"mock_mode":  false,
		"provenance": catalog.KindAggregate,
		"scraped_at": time.Now().UTC().Format(time.RFC3339),
		"vllm_pods":  []telemetry.VLLMPodMetrics{podA, podB},
		"affinity_matrix": []PodAffinityMatrix{
			buildAffinityMatrix(podA, catalog.KindDerived),
			buildAffinityMatrix(podB, catalog.KindDerived),
		},
		"epp":     eppSnap,
		"cluster": clusterStatus,
	})
}

func buildAffinityMatrix(pod telemetry.VLLMPodMetrics, prov catalog.ObservationKind) PodAffinityMatrix {
	targets := []string{catalog.BaseModelID, catalog.AdapterXSumID, catalog.AdapterReceiptID}
	scores := make(map[string]float64, len(targets))
	notes := make(map[string]string, len(targets))
	for _, t := range targets {
		sc, note, _ := telemetry.ComputeLoRAAffinityScore(pod.LoRARequestsInfo, t)
		scores[t] = sc
		notes[t] = note
	}
	return PodAffinityMatrix{
		EndpointID: pod.EndpointID,
		PodName:    pod.PodName,
		Scores:     scores,
		Notes:      notes,
		Provenance: prov,
	}
}

func (s *Server) handleClusterStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.inspector.GetClusterStatus(r.Context()))
}

func (s *Server) handleListRequests(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"requests": s.gwClient.ListHistory(),
	})
}

func (s *Server) handleGetRequest(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	rec, ok := s.gwClient.GetRecord(id)
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "request_id not found"})
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleInfer(w http.ResponseWriter, r *http.Request) {
	var req proxy.InferRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128*1024)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid JSON request body: " + err.Error()})
		return
	}
	s.totalRequests.Add(1)

	rec, err := s.gwClient.Execute(r.Context(), req, nil)
	if err != nil {
		if errors.Is(err, catalog.ErrUnknownAdapter) || errors.Is(err, catalog.ErrUnknownTask) || errors.Is(err, catalog.ErrEmptyPrompt) || errors.Is(err, catalog.ErrInvalidTokens) {
			writeJSON(w, http.StatusBadRequest, map[string]any{
				"error":      err.Error(),
				"allowlist":  []string{catalog.BaseModelID, catalog.AdapterXSumID, catalog.AdapterReceiptID},
				"tasks":      []string{catalog.TaskGeneralChat, catalog.TaskNewsSummarization, catalog.TaskReceiptExtraction},
				"provenance": catalog.KindObserved,
			})
			return
		}
		s.totalErrors.Add(1)
		s.logRedactedResult(rec)
		writeJSON(w, http.StatusBadGateway, map[string]any{
			"error":  err.Error(),
			"record": rec,
		})
		return
	}

	if rec.Security.OverallOutcome == "blocked" || rec.Security.OverallOutcome == "blocked_output" {
		s.totalBlocked.Add(1)
	}
	s.logRedactedResult(rec)
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleInferStream(w http.ResponseWriter, r *http.Request) {
	var req proxy.InferRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128*1024)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid JSON request body: " + err.Error()})
		return
	}
	req.Stream = true
	if req.MaxTokens <= 0 {
		req.MaxTokens = 96
	}

	if _, err := catalog.ResolveRequest(req.TaskID, req.Model, req.Prompt, req.MaxTokens, req.AllowUnapprovedForGatewayTest); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error":      err.Error(),
			"allowlist":  []string{catalog.BaseModelID, catalog.AdapterXSumID, catalog.AdapterReceiptID},
			"tasks":      []string{catalog.TaskGeneralChat, catalog.TaskNewsSummarization, catalog.TaskReceiptExtraction},
			"provenance": catalog.KindObserved,
		})
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "streaming not supported by response writer"})
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	s.totalRequests.Add(1)

	rec, err := s.gwClient.Execute(r.Context(), req, func(ev proxy.StreamChunkEvent) {
		b, mErr := json.Marshal(ev)
		if mErr != nil {
			return
		}
		fmt.Fprintf(w, "data: %s\n\n", string(b))
		flusher.Flush()
	})
	if err != nil && !errors.Is(r.Context().Err(), context.Canceled) {
		s.totalErrors.Add(1)
		errEv, _ := json.Marshal(proxy.StreamChunkEvent{
			Type:    "error",
			Message: err.Error(),
			Record:  &rec,
		})
		fmt.Fprintf(w, "data: %s\n\n", string(errEv))
		flusher.Flush()
	}
	if rec.Security.OverallOutcome == "blocked" || rec.Security.OverallOutcome == "blocked_output" {
		s.totalBlocked.Add(1)
	}
	s.logRedactedResult(rec)
}

func (s *Server) handleListExperiments(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"reports": s.expRunner.ListReports(),
	})
}

func (s *Server) handleRunExperiment(w http.ResponseWriter, r *http.Request) {
	var req benchmark.ExperimentRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid experiment request: " + err.Error()})
		return
	}
	rep, err := s.expRunner.Run(r.Context(), req)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

func (s *Server) logRedactedResult(rec proxy.RequestRecord) {
	s.logger.Info("inference_completed",
		slog.String("request_id", rec.RequestID),
		slog.String("trace_id", rec.TraceID),
		slog.String("task_id", rec.Routing.ApplicationTaskID),
		slog.String("model", rec.Routing.MappedModelID),
		slog.String("selected_pod", rec.Routing.SelectedPod),
		slog.String("status", rec.Status),
		slog.Int("http_status", rec.HTTPStatus),
		slog.String("armor_outcome", rec.Security.OverallOutcome),
		slog.Bool("backend_invoked", rec.Security.BackendInvoked),
		slog.String("prompt_sha256_prefix", rec.PromptHash),
		slog.Int("prompt_chars", rec.PromptLength),
		slog.Int("output_tokens", rec.Timings.OutputTokens),
	)
}

func (s *Server) modeProvenance() catalog.ObservationKind {
	if s.cfg.MockMode {
		return catalog.KindSimulated
	}
	return catalog.KindObserved
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(payload)
}

func withCORSAndSecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-Request-ID, X-Correlation-ID, traceparent")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/v1/load_lora_adapter") || strings.HasPrefix(r.URL.Path, "/v1/unload_lora_adapter") {
			writeJSON(w, http.StatusForbidden, map[string]any{
				"error": "dynamic runtime LoRA loading/unloading is strictly disabled in this environment",
			})
			return
		}
		next.ServeHTTP(w, r)
	})
}
