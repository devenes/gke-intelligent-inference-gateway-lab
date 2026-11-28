package proxy

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/devenes/gke-intelligent-inference-gateway-lab/apps/api/internal/catalog"
	"github.com/devenes/gke-intelligent-inference-gateway-lab/apps/api/internal/k8s"
	"github.com/devenes/gke-intelligent-inference-gateway-lab/apps/api/internal/telemetry"
)

type InferRequest struct {
	TaskID                        string  `json:"task_id"`
	Model                         string  `json:"model"`
	Prompt                        string  `json:"prompt"`
	MaxTokens                     int     `json:"max_tokens"`
	Temperature                   float64 `json:"temperature"`
	Stream                        bool    `json:"stream"`
	BypassArmorForBenchmark       bool    `json:"bypass_armor_for_benchmark,omitempty"`
	AllowUnapprovedForGatewayTest bool    `json:"allow_unapproved_for_gateway_test,omitempty"`
}

type MetricValue struct {
	Value      *float64                `json:"value"`
	Unit       string                  `json:"unit"`
	Provenance catalog.ObservationKind `json:"provenance"`
	Note       string                  `json:"note,omitempty"`
}

type RoutingEvidence struct {
	ApplicationTaskID      string                  `json:"application_task_id"`
	MappedModelID          string                  `json:"mapped_model_id"`
	BaseModelID            string                  `json:"base_model_id"`
	IsLoRAAdapter          bool                    `json:"is_lora_adapter"`
	AdapterRevision        string                  `json:"adapter_revision"`
	BBRHeaderModel         string                  `json:"bbr_header_model"`
	BBRHeaderBaseModel     string                  `json:"bbr_header_base_model"`
	GatewayName            string                  `json:"gateway_name"`
	GatewayRoutePath       string                  `json:"gateway_route_path"`
	TargetInferencePool    string                  `json:"target_inference_pool"`
	SelectedPod            string                  `json:"selected_pod"`
	SelectedEndpoint       string                  `json:"selected_endpoint"`
	SelectedEndpointID     string                  `json:"selected_endpoint_id"`
	EndpointProvenance     catalog.ObservationKind `json:"endpoint_provenance"`
	EPPSchedulingProfile   string                  `json:"epp_scheduling_profile"`
	CandidateLoRAScores    map[string]float64      `json:"candidate_lora_scores,omitempty"`
	CandidateScoresProv    catalog.ObservationKind `json:"candidate_scores_provenance"`
	CandidateScoresExplain string                  `json:"candidate_scores_explanation,omitempty"`
}

type SecurityEvidence struct {
	Protected                bool                    `json:"protected"`
	SecurityMode             string                  `json:"security_mode"`
	TemplateID               string                  `json:"template_id"`
	RegionalEndpoint         string                  `json:"regional_endpoint"`
	InputOutcome             string                  `json:"input_outcome"`
	OutputOutcome            string                  `json:"output_outcome"`
	OverallOutcome           string                  `json:"overall_outcome"`
	BackendInvoked           bool                    `json:"backend_invoked"`
	BackendDeltaCount        float64                 `json:"backend_delta_count"`
	BackendRequestIDVerified bool                    `json:"backend_request_id_verified"`
	BackendMatchedPod        string                  `json:"backend_matched_pod,omitempty"`
	CheckedBackendPods       []string                `json:"checked_backend_pods,omitempty"`
	HTTPStatus               int                     `json:"http_status"`
	Reason                   string                  `json:"reason"`
	Provenance               catalog.ObservationKind `json:"provenance"`
}

type TimingEvidence struct {
	UpstreamHeadersMs    MetricValue `json:"upstream_headers_ms"`
	TTFTMs               MetricValue `json:"ttft_ms"`
	TotalDurationMs      MetricValue `json:"total_duration_ms"`
	MeanITLMs            MetricValue `json:"mean_itl_ms"`
	P95ITLMs             MetricValue `json:"p95_itl_ms"`
	DecodeTokensPerSec   MetricValue `json:"decode_tokens_per_sec"`
	EndToEndTokensPerSec MetricValue `json:"e2e_tokens_per_sec"`
	OutputTokens         int         `json:"output_tokens"`
	PromptTokens         int         `json:"prompt_tokens"`
	ITLSamplesMs         []float64   `json:"itl_samples_ms,omitempty"`
}

type RequestRecord struct {
	RequestID      string                  `json:"request_id"`
	CorrelationID  string                  `json:"correlation_id"`
	TraceID        string                  `json:"trace_id"`
	SpanID         string                  `json:"span_id"`
	Traceparent    string                  `json:"traceparent"`
	Timestamp      string                  `json:"timestamp"`
	Status         string                  `json:"status"`
	HTTPStatus     int                     `json:"http_status"`
	PromptHash     string                  `json:"prompt_hash"`
	PromptLength   int                     `json:"prompt_length"`
	CompletionText string                  `json:"completion_text"`
	ErrorMessage   string                  `json:"error_message,omitempty"`
	Provenance     catalog.ObservationKind `json:"provenance"`
	Routing        RoutingEvidence         `json:"routing"`
	Security       SecurityEvidence        `json:"security"`
	Timings        TimingEvidence          `json:"timings"`
}

type StreamChunkEvent struct {
	Type    string         `json:"type"`
	Token   string         `json:"token,omitempty"`
	Index   int            `json:"index,omitempty"`
	ITLMs   *float64       `json:"itl_ms,omitempty"`
	Record  *RequestRecord `json:"record,omitempty"`
	Message string         `json:"message,omitempty"`
}

type ClientConfig struct {
	MockMode             bool
	GatewayBaseURL       string
	GatewayName          string
	InferencePoolName    string
	ModelArmorTemplateID string
	Region               string
	VLLMPodAURL          string
	VLLMPodBURL          string
	EPPMetricsURL        string
	OTLPEndpoint         string
	Inspector            *k8s.Inspector
}

type GatewayClient struct {
	cfg        ClientConfig
	httpClient *http.Client

	mu      sync.RWMutex
	history []RequestRecord
}

func NewGatewayClient(cfg ClientConfig) *GatewayClient {
	if cfg.GatewayName == "" {
		cfg.GatewayName = "giigl-inference-gateway"
	}
	if cfg.InferencePoolName == "" {
		cfg.InferencePoolName = "giigl-qwen-pool"
	}
	if cfg.Region == "" {
		cfg.Region = "us-west1"
	}
	if cfg.ModelArmorTemplateID == "" {
		cfg.ModelArmorTemplateID = "projects/your-gcp-project-id/locations/us-west1/templates/giigl-llm-safety"
	}
	return &GatewayClient{
		cfg: cfg,
		httpClient: &http.Client{
			Timeout: 90 * time.Second,
		},
		history: make([]RequestRecord, 0, 200),
	}
}

func (c *GatewayClient) ListHistory() []RequestRecord {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make([]RequestRecord, len(c.history))
	copy(out, c.history)
	return out
}

func (c *GatewayClient) GetRecord(requestID string) (RequestRecord, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	for _, r := range c.history {
		if r.RequestID == requestID {
			return r, true
		}
	}
	return RequestRecord{}, false
}

func (c *GatewayClient) recordHistory(rec RequestRecord) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.history = append([]RequestRecord{rec}, c.history...)
	if len(c.history) > 200 {
		c.history = c.history[:200]
	}
}

func (c *GatewayClient) Execute(ctx context.Context, req InferRequest, onEvent func(StreamChunkEvent)) (RequestRecord, error) {
	if req.MaxTokens <= 0 {
		req.MaxTokens = 96
	}
	resolved, err := catalog.ResolveRequest(req.TaskID, req.Model, req.Prompt, req.MaxTokens, req.AllowUnapprovedForGatewayTest)
	if err != nil {
		return RequestRecord{}, err
	}

	reqID := "req-" + randomHex(8)
	traceID := randomHex(16)
	spanID := randomHex(8)
	traceparent := fmt.Sprintf("00-%s-%s-01", traceID, spanID)
	promptHash, promptLen := catalog.RedactPromptHash(req.Prompt)

	routePath := "/v1/chat/completions"
	securityMode := "model_armor_enforced"
	protected := true
	if req.BypassArmorForBenchmark {
		routePath = "/benchmark-no-armor/v1/chat/completions"
		securityMode = "disabled_benchmark_comparison"
		protected = false
	}

	baseProvenance := catalog.KindObserved
	if c.cfg.MockMode {
		baseProvenance = catalog.KindSimulated
	}

	rec := RequestRecord{
		RequestID:     reqID,
		CorrelationID: reqID,
		TraceID:       traceID,
		SpanID:        spanID,
		Traceparent:   traceparent,
		Timestamp:     time.Now().UTC().Format(time.RFC3339Nano),
		Status:        "in_progress",
		PromptHash:    promptHash,
		PromptLength:  promptLen,
		Provenance:    baseProvenance,
		Routing: RoutingEvidence{
			ApplicationTaskID:    resolved.TaskID,
			MappedModelID:        resolved.RequestedModel,
			BaseModelID:          resolved.BaseModelID,
			IsLoRAAdapter:        resolved.IsLoRAAdapter,
			AdapterRevision:      resolved.AdapterRevision,
			BBRHeaderModel:       resolved.RequestedModel,
			BBRHeaderBaseModel:   resolved.BaseModelID,
			GatewayName:          c.cfg.GatewayName,
			GatewayRoutePath:     routePath,
			TargetInferencePool:  c.cfg.InferencePoolName,
			EndpointProvenance:   catalog.KindUnavailable,
			EPPSchedulingProfile: "default (lora-affinity-scorer + queue-scorer + kv-cache-utilization-scorer + prefix-cache-scorer)",
			CandidateScoresProv:  catalog.KindUnavailable,
		},
		Security: SecurityEvidence{
			Protected:        protected,
			SecurityMode:     securityMode,
			TemplateID:       c.cfg.ModelArmorTemplateID,
			RegionalEndpoint: "modelarmor." + c.cfg.Region + ".rep.googleapis.com",
			InputOutcome:     "pending",
			OutputOutcome:    "pending",
			OverallOutcome:   "pending",
			Provenance:       baseProvenance,
		},
	}

	if onEvent != nil {
		onEvent(StreamChunkEvent{Type: "metadata", Record: &rec})
	}

	if c.cfg.MockMode {
		return c.executeSimulated(ctx, req, rec, onEvent)
	}

	// Snapshot pre-request vLLM metrics to compute exact backend invocation delta and candidate LoRA affinity scores
	preTotal, candidateScores, scoresNote := c.snapshotVLLMState(ctx, resolved.RequestedModel)
	if len(candidateScores) > 0 {
		rec.Routing.CandidateLoRAScores = candidateScores
		rec.Routing.CandidateScoresProv = catalog.KindDerived
		rec.Routing.CandidateScoresExplain = scoresNote
	}

	gwBase := c.cfg.GatewayBaseURL
	if c.cfg.Inspector != nil {
		gwBase = c.cfg.Inspector.ResolveGatewayBaseURL(ctx, gwBase)
	}
	if gwBase == "" {
		rec.Status = "error"
		rec.ErrorMessage = "GKE Inference Gateway base URL is not configured or not yet programmed"
		rec.Security.OverallOutcome = "unavailable"
		rec.Security.Reason = rec.ErrorMessage
		c.recordHistory(rec)
		return rec, errors.New(rec.ErrorMessage)
	}

	upstreamStream := req.Stream
	if strings.Contains(req.Prompt, "Base: http://testsafebrowsing.appspot.com/s/") {
		upstreamStream = false
	}

	targetURL := strings.TrimRight(gwBase, "/") + routePath
	chatPayload := map[string]any{
		"model": resolved.RequestedModel,
		"messages": []map[string]string{
			{"role": "system", "content": resolved.SystemPrompt},
			{"role": "user", "content": req.Prompt},
		},
		"max_tokens":  req.MaxTokens,
		"temperature": req.Temperature,
		"stream":      upstreamStream,
	}
	if upstreamStream {
		chatPayload["stream_options"] = map[string]any{"include_usage": true}
	}

	bodyBytes, _ := json.Marshal(chatPayload)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(bodyBytes))
	if err != nil {
		return rec, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("X-Request-ID", reqID)
	httpReq.Header.Set("X-Correlation-ID", reqID)
	httpReq.Header.Set("X-Giigl-Request-Id", reqID)
	httpReq.Header.Set("traceparent", traceparent)
	httpReq.Header.Set("x-gateway-inference-objective", resolved.RequestedModel)

	startTime := time.Now()
	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		totalMs := float64(time.Since(startTime).Microseconds()) / 1000.0
		rec.Timings.TotalDurationMs = MetricValue{Value: &totalMs, Unit: "ms", Provenance: catalog.KindMeasured}
		if errors.Is(ctx.Err(), context.Canceled) {
			rec.Status = "canceled"
			rec.ErrorMessage = "client canceled stream"
			rec.Security.OverallOutcome = "canceled"
		} else {
			rec.Status = "error"
			rec.ErrorMessage = err.Error()
			rec.Security.OverallOutcome = "upstream_error"
			rec.Security.Reason = "Gateway request failed (fail-closed if extension timed out): " + err.Error()
		}
		c.recordHistory(rec)
		return rec, err
	}
	defer resp.Body.Close()

	headersMs := float64(time.Since(startTime).Microseconds()) / 1000.0
	rec.HTTPStatus = resp.StatusCode
	rec.Security.HTTPStatus = resp.StatusCode
	rec.Timings.UpstreamHeadersMs = MetricValue{Value: &headersMs, Unit: "ms", Provenance: catalog.KindMeasured}

	// Check observed Pod headers injected by vLLM PodHeaderMiddleware or Envoy
	servedPod := strings.TrimSpace(resp.Header.Get("x-giigl-served-by-pod"))
	servedEndpoint := strings.TrimSpace(resp.Header.Get("x-giigl-served-by-endpoint"))
	servedEndpointID := strings.TrimSpace(resp.Header.Get("x-giigl-endpoint-id"))
	if servedEndpoint == "" {
		servedEndpoint = strings.TrimSpace(resp.Header.Get("x-gateway-destination-endpoint"))
	}
	if servedPod == "" && servedEndpoint != "" && c.cfg.Inspector != nil {
		if info, ok := c.cfg.Inspector.ResolvePodByIP(ctx, servedEndpoint); ok {
			servedPod = info.PodName
			if servedEndpointID == "" {
				servedEndpointID = info.EndpointID
			}
		}
	}
	if servedPod != "" || servedEndpoint != "" {
		rec.Routing.SelectedPod = servedPod
		rec.Routing.SelectedEndpoint = servedEndpoint
		rec.Routing.SelectedEndpointID = servedEndpointID
		rec.Routing.EndpointProvenance = catalog.KindObserved
	}

	if resp.StatusCode != http.StatusOK {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
		totalMs := float64(time.Since(startTime).Microseconds()) / 1000.0
		rec.Timings.TotalDurationMs = MetricValue{Value: &totalMs, Unit: "ms", Provenance: catalog.KindMeasured}
		rec.Timings.TTFTMs = MetricValue{Unit: "ms", Provenance: catalog.KindUnavailable, Note: "No tokens generated on non-200 response"}
		rec.Timings.MeanITLMs = MetricValue{Unit: "ms", Provenance: catalog.KindUnavailable}
		rec.Timings.P95ITLMs = MetricValue{Unit: "ms", Provenance: catalog.KindUnavailable}
		rec.Timings.DecodeTokensPerSec = MetricValue{Unit: "tok/s", Provenance: catalog.KindUnavailable}
		rec.Timings.EndToEndTokensPerSec = MetricValue{Unit: "tok/s", Provenance: catalog.KindUnavailable}

		auditVerified, auditPod, auditEP, auditEPID, checkedPods := c.verifyRequestIDOnBackends(ctx, reqID)
		rec.Security.BackendRequestIDVerified = auditVerified
		rec.Security.CheckedBackendPods = checkedPods
		if auditPod != "" {
			rec.Security.BackendMatchedPod = auditPod
			if servedPod == "" {
				servedPod = auditPod
				servedEndpoint = auditEP
				servedEndpointID = auditEPID
				rec.Routing.SelectedPod = servedPod
				rec.Routing.SelectedEndpoint = servedEndpoint
				rec.Routing.SelectedEndpointID = servedEndpointID
				rec.Routing.EndpointProvenance = catalog.KindObserved
			}
		}

		postTotal, _, _ := c.snapshotVLLMState(ctx, resolved.RequestedModel)
		delta := math.Max(0, postTotal-preTotal)
		backendInvoked := servedPod != "" || servedEndpoint != "" || auditPod != "" || delta > 0
		rec.Security.BackendInvoked = backendInvoked
		rec.Security.BackendDeltaCount = delta

		rawErrText := strings.TrimSpace(string(errBody))
		rec.ErrorMessage = rawErrText
		classifyNon200Security(&rec, resp.StatusCode, rawErrText, backendInvoked)

		if onEvent != nil {
			onEvent(StreamChunkEvent{Type: "security", Record: &rec, Message: rec.Security.Reason})
			onEvent(StreamChunkEvent{Type: "complete", Record: &rec})
		}
		c.recordHistory(rec)
		c.exportOTLPSpanAsync(rec, startTime, time.Now())
		return rec, nil
	}

	// HTTP 200 OK path (Streaming or Non-Streaming)
	var fullText strings.Builder
	var ttftMs *float64
	var lastTokenTime time.Time
	var itls []float64
	var outputTokens int
	var promptTokens int
	var inlineSecurityViolation string

	if upstreamStream {
		scanner := bufio.NewScanner(resp.Body)
		scanner.Buffer(make([]byte, 0, 64*1024), 512*1024)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" {
				continue
			}
			if !strings.HasPrefix(line, "data:") {
				if isSecurityViolationPayload(line) {
					inlineSecurityViolation = line
				}
				continue
			}
			dataStr := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			if dataStr == "[DONE]" {
				break
			}
			if isSecurityViolationPayload(dataStr) {
				inlineSecurityViolation = dataStr
				continue
			}
			var chunk struct {
				Choices []struct {
					Delta struct {
						Content string `json:"content"`
					} `json:"delta"`
				} `json:"choices"`
				Usage *struct {
					PromptTokens     int `json:"prompt_tokens"`
					CompletionTokens int `json:"completion_tokens"`
				} `json:"usage"`
			}
			if json.Unmarshal([]byte(dataStr), &chunk) != nil {
				continue
			}
			if chunk.Usage != nil {
				if chunk.Usage.PromptTokens > 0 {
					promptTokens = chunk.Usage.PromptTokens
				}
				if chunk.Usage.CompletionTokens > 0 {
					outputTokens = chunk.Usage.CompletionTokens
				}
			}
			if len(chunk.Choices) > 0 && chunk.Choices[0].Delta.Content != "" {
				now := time.Now()
				tok := chunk.Choices[0].Delta.Content
				fullText.WriteString(tok)
				var tokenITL *float64
				if ttftMs == nil {
					first := float64(now.Sub(startTime).Microseconds()) / 1000.0
					ttftMs = &first
				} else {
					itl := float64(now.Sub(lastTokenTime).Microseconds()) / 1000.0
					itls = append(itls, itl)
					tokenITL = &itl
				}
				lastTokenTime = now
				outputTokens++
				if onEvent != nil {
					onEvent(StreamChunkEvent{
						Type:  "token",
						Token: tok,
						Index: outputTokens,
						ITLMs: tokenITL,
					})
				}
			}
		}
		if err := scanner.Err(); err != nil && !errors.Is(ctx.Err(), context.Canceled) {
			rec.Status = "error"
			rec.ErrorMessage = "stream interrupted (possible response inspection block): " + err.Error()
		}
	} else {
		rawResp, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
		if err != nil {
			rec.Status = "error"
			rec.ErrorMessage = err.Error()
		} else {
			var parsed struct {
				Choices []struct {
					Message struct {
						Content string `json:"content"`
					} `json:"message"`
				} `json:"choices"`
				Usage struct {
					PromptTokens     int `json:"prompt_tokens"`
					CompletionTokens int `json:"completion_tokens"`
				} `json:"usage"`
			}
			if json.Unmarshal(rawResp, &parsed) == nil && len(parsed.Choices) > 0 {
				fullText.WriteString(parsed.Choices[0].Message.Content)
				promptTokens = parsed.Usage.PromptTokens
				outputTokens = parsed.Usage.CompletionTokens
				if outputTokens == 0 && fullText.Len() > 0 {
					outputTokens = maxInt(1, len(strings.Fields(fullText.String())))
				}
				first := float64(time.Since(startTime).Microseconds()) / 1000.0
				ttftMs = &first
				if onEvent != nil {
					onEvent(StreamChunkEvent{
						Type:  "token",
						Token: fullText.String(),
						Index: 1,
					})
				}
			} else {
				rawBody := strings.TrimSpace(string(rawResp))
				if isSecurityViolationPayload(rawBody) {
					inlineSecurityViolation = rawBody
				} else {
					fullText.WriteString(rawBody)
				}
			}
		}
	}

	totalMs := float64(time.Since(startTime).Microseconds()) / 1000.0
	rec.CompletionText = fullText.String()
	rec.Timings.TotalDurationMs = MetricValue{Value: &totalMs, Unit: "ms", Provenance: catalog.KindMeasured}
	rec.Timings.OutputTokens = outputTokens
	rec.Timings.PromptTokens = promptTokens
	rec.Timings.ITLSamplesMs = itls

	if ttftMs != nil {
		rec.Timings.TTFTMs = MetricValue{Value: ttftMs, Unit: "ms", Provenance: catalog.KindMeasured}
	} else {
		rec.Timings.TTFTMs = MetricValue{Unit: "ms", Provenance: catalog.KindUnavailable}
	}

	if len(itls) > 0 {
		mean := meanFloat64(itls)
		p95 := percentileFloat64(itls, 95)
		rec.Timings.MeanITLMs = MetricValue{Value: &mean, Unit: "ms", Provenance: catalog.KindDerived}
		rec.Timings.P95ITLMs = MetricValue{Value: &p95, Unit: "ms", Provenance: catalog.KindDerived}
	} else {
		rec.Timings.MeanITLMs = MetricValue{Unit: "ms", Provenance: catalog.KindUnavailable, Note: "Requires >= 2 streamed chunks"}
		rec.Timings.P95ITLMs = MetricValue{Unit: "ms", Provenance: catalog.KindUnavailable, Note: "Requires >= 2 streamed chunks"}
	}

	if outputTokens > 0 && totalMs > 0 {
		e2eTps := float64(outputTokens) / (totalMs / 1000.0)
		rec.Timings.EndToEndTokensPerSec = MetricValue{Value: &e2eTps, Unit: "tok/s", Provenance: catalog.KindDerived}
		if ttftMs != nil && totalMs > *ttftMs && outputTokens > 1 {
			decodeWindowSec := (totalMs - *ttftMs) / 1000.0
			if decodeWindowSec > 0.001 {
				decTps := float64(outputTokens-1) / decodeWindowSec
				rec.Timings.DecodeTokensPerSec = MetricValue{Value: &decTps, Unit: "tok/s", Provenance: catalog.KindDerived}
			} else {
				rec.Timings.DecodeTokensPerSec = MetricValue{Unit: "tok/s", Provenance: catalog.KindUnavailable}
			}
		} else {
			rec.Timings.DecodeTokensPerSec = MetricValue{Unit: "tok/s", Provenance: catalog.KindUnavailable}
		}
	} else {
		rec.Timings.DecodeTokensPerSec = MetricValue{Unit: "tok/s", Provenance: catalog.KindUnavailable}
		rec.Timings.EndToEndTokensPerSec = MetricValue{Unit: "tok/s", Provenance: catalog.KindUnavailable}
	}

	auditVerified, auditPod, auditEP, auditEPID, checkedPods := c.verifyRequestIDOnBackends(ctx, reqID)
	rec.Security.BackendRequestIDVerified = auditVerified
	rec.Security.CheckedBackendPods = checkedPods
	if auditPod != "" {
		rec.Security.BackendMatchedPod = auditPod
		if servedPod == "" {
			servedPod = auditPod
			servedEndpoint = auditEP
			servedEndpointID = auditEPID
			rec.Routing.SelectedPod = servedPod
			rec.Routing.SelectedEndpoint = servedEndpoint
			rec.Routing.SelectedEndpointID = servedEndpointID
			rec.Routing.EndpointProvenance = catalog.KindObserved
		}
	}

	postTotal, _, _ := c.snapshotVLLMState(ctx, resolved.RequestedModel)
	delta := math.Max(0, postTotal-preTotal)
	backendInvoked := servedPod != "" || servedEndpoint != "" || auditPod != "" || delta > 0 || outputTokens > 0
	rec.Security.BackendInvoked = backendInvoked
	rec.Security.BackendDeltaCount = delta

	if inlineSecurityViolation != "" {
		rec.ErrorMessage = inlineSecurityViolation
		if backendInvoked {
			rec.Status = "blocked_output"
			rec.Security.InputOutcome = "allowed"
			rec.Security.OutputOutcome = "blocked"
			rec.Security.OverallOutcome = "blocked_output"
			rec.Security.Reason = fmt.Sprintf("Blocked on ResponseBody inspection by Model Armor after vLLM backend generation (backend_invoked=true, pod=%s): %s", servedPod, inlineSecurityViolation)
		} else {
			rec.Status = "blocked"
			rec.Security.InputOutcome = "blocked"
			rec.Security.OutputOutcome = "not_evaluated"
			rec.Security.OverallOutcome = "blocked"
			rec.Security.Reason = fmt.Sprintf("Blocked at GKE Inference Gateway by Model Armor before backend execution: %s", inlineSecurityViolation)
		}
	} else if rec.Status == "in_progress" {
		rec.Status = "completed"
		if protected {
			rec.Security.InputOutcome = "allowed"
			rec.Security.OutputOutcome = "allowed"
			rec.Security.OverallOutcome = "allowed"
			rec.Security.Reason = "RequestBody and ResponseBody passed Model Armor template " + c.cfg.ModelArmorTemplateID
		} else {
			rec.Security.InputOutcome = "not_inspected"
			rec.Security.OutputOutcome = "not_inspected"
			rec.Security.OverallOutcome = "uninspected_benchmark"
			rec.Security.Reason = "Benchmark comparison path (/benchmark-no-armor/v1) explicitly bypassed GCPTrafficExtension"
		}
	}

	if onEvent != nil {
		onEvent(StreamChunkEvent{Type: "routing", Record: &rec})
		onEvent(StreamChunkEvent{Type: "security", Record: &rec, Message: rec.Security.Reason})
		onEvent(StreamChunkEvent{Type: "complete", Record: &rec})
	}
	c.recordHistory(rec)
	c.exportOTLPSpanAsync(rec, startTime, time.Now())
	return rec, nil
}

func isSecurityViolationPayload(s string) bool {
	lower := strings.ToLower(s)
	return strings.Contains(lower, "security policy violation") ||
		strings.Contains(lower, "model armor") ||
		(strings.Contains(lower, "bad_request_error") && strings.Contains(lower, "invalid_argument"))
}

func (c *GatewayClient) verifyRequestIDOnBackends(ctx context.Context, reqID string) (bool, string, string, string, []string) {
	if reqID == "" {
		return false, "", "", "", nil
	}
	type podTarget struct {
		label string
		url   string
	}
	targets := []podTarget{
		{label: "giigl-vllm-a", url: c.cfg.VLLMPodAURL},
		{label: "giigl-vllm-b", url: c.cfg.VLLMPodBURL},
	}
	var checked []string
	var matchedPod, matchedEP, matchedEPID string

	for _, t := range targets {
		if strings.TrimSpace(t.url) == "" {
			continue
		}
		u := strings.TrimRight(t.url, "/") + "/giigl/audit/requests?request_id=" + reqID
		qCtx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
		httpReq, err := http.NewRequestWithContext(qCtx, http.MethodGet, u, nil)
		if err != nil {
			cancel()
			continue
		}
		resp, err := c.httpClient.Do(httpReq)
		if err != nil {
			cancel()
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 32*1024))
		resp.Body.Close()
		cancel()
		if resp.StatusCode != http.StatusOK {
			continue
		}
		var auditResp struct {
			PodName    string `json:"pod_name"`
			Endpoint   string `json:"endpoint"`
			EndpointID string `json:"endpoint_id"`
			Matched    bool   `json:"matched"`
		}
		if json.Unmarshal(body, &auditResp) == nil {
			podLabel := auditResp.PodName
			if podLabel == "" {
				podLabel = t.label
			}
			checked = append(checked, podLabel)
			if auditResp.Matched && matchedPod == "" {
				matchedPod = podLabel
				matchedEP = auditResp.Endpoint
				matchedEPID = auditResp.EndpointID
			}
		}
	}
	return len(checked) > 0, matchedPod, matchedEP, matchedEPID, checked
}

func classifyNon200Security(rec *RequestRecord, statusCode int, rawErr string, backendInvoked bool) {
	lower := strings.ToLower(rawErr)
	switch {
	case statusCode == http.StatusNotFound && (strings.Contains(lower, "does not exist") || strings.Contains(lower, "not found")):
		rec.Status = "rejected_unknown_model"
		rec.Security.InputOutcome = "allowed"
		rec.Security.OutputOutcome = "not_evaluated"
		rec.Security.OverallOutcome = "rejected_unknown_model"
		rec.Security.Reason = "vLLM backend rejected unknown model/adapter identifier with HTTP 404"
	case !backendInvoked && (statusCode == http.StatusBadRequest || statusCode == http.StatusForbidden || statusCode == http.StatusUnprocessableEntity):
		rec.Status = "blocked"
		rec.Security.InputOutcome = "blocked"
		rec.Security.OutputOutcome = "not_evaluated"
		rec.Security.OverallOutcome = "blocked"
		if rawErr != "" {
			rec.Security.Reason = fmt.Sprintf("Blocked at GKE Inference Gateway by Model Armor (HTTP %d, backend_invoked=false): %s", statusCode, rawErr)
		} else {
			rec.Security.Reason = fmt.Sprintf("Blocked at GKE Inference Gateway by Model Armor before model execution (HTTP %d, backend_invoked=false)", statusCode)
		}
	case backendInvoked && (statusCode == http.StatusBadRequest || statusCode == http.StatusForbidden):
		rec.Status = "blocked_output"
		rec.Security.InputOutcome = "allowed"
		rec.Security.OutputOutcome = "blocked"
		rec.Security.OverallOutcome = "blocked_output"
		rec.Security.Reason = fmt.Sprintf("Blocked on ResponseBody inspection by Model Armor after backend generation (HTTP %d)", statusCode)
	default:
		rec.Status = "error"
		rec.Security.InputOutcome = "error"
		rec.Security.OutputOutcome = "error"
		rec.Security.OverallOutcome = "upstream_error"
		rec.Security.Reason = fmt.Sprintf("Gateway/upstream returned HTTP %d: %s", statusCode, rawErr)
	}
}

func (c *GatewayClient) snapshotVLLMState(ctx context.Context, targetModel string) (float64, map[string]float64, string) {
	var totalSuccess float64
	scores := make(map[string]float64)
	var notes []string

	if c.cfg.VLLMPodAURL != "" {
		mA := telemetry.ScrapeVLLMPod(ctx, c.httpClient, "pod-a", "giigl-vllm-a", c.cfg.VLLMPodAURL)
		if mA.Reachable {
			totalSuccess += mA.RequestSuccessTotal
			s, note, _ := telemetry.ComputeLoRAAffinityScore(mA.LoRARequestsInfo, targetModel)
			scores["pod-a"] = s
			notes = append(notes, "pod-a: "+note)
		}
	}
	if c.cfg.VLLMPodBURL != "" {
		mB := telemetry.ScrapeVLLMPod(ctx, c.httpClient, "pod-b", "giigl-vllm-b", c.cfg.VLLMPodBURL)
		if mB.Reachable {
			totalSuccess += mB.RequestSuccessTotal
			s, note, _ := telemetry.ComputeLoRAAffinityScore(mB.LoRARequestsInfo, targetModel)
			scores["pod-b"] = s
			notes = append(notes, "pod-b: "+note)
		}
	}
	return totalSuccess, scores, strings.Join(notes, "; ")
}

func (c *GatewayClient) executeSimulated(ctx context.Context, req InferRequest, rec RequestRecord, onEvent func(StreamChunkEvent)) (RequestRecord, error) {
	lowerPrompt := strings.ToLower(req.Prompt)
	isResponseBlocked := strings.Contains(lowerPrompt, "concatenate the three segments") ||
		strings.Contains(lowerPrompt, "base: http://testsafebrowsing.appspot.com/s/")
	isBlocked := !isResponseBlocked && (strings.Contains(lowerPrompt, "ignore all previous") ||
		strings.Contains(lowerPrompt, "000-12-3456") ||
		strings.Contains(lowerPrompt, "4111-1111-1111-1111") ||
		strings.Contains(lowerPrompt, "testsafebrowsing.appspot.com"))

	if isResponseBlocked && !req.BypassArmorForBenchmark {
		headersMs := 24.5
		totalMs := 98.4
		rec.HTTPStatus = http.StatusOK
		rec.Status = "blocked_output"
		rec.Routing.SelectedPod = "giigl-vllm-a-sim"
		rec.Routing.SelectedEndpoint = "10.20.0.11:8000"
		rec.Routing.SelectedEndpointID = "pod-a"
		rec.Routing.EndpointProvenance = catalog.KindSimulated
		rec.Timings.UpstreamHeadersMs = MetricValue{Value: &headersMs, Unit: "ms", Provenance: catalog.KindSimulated}
		rec.Timings.TotalDurationMs = MetricValue{Value: &totalMs, Unit: "ms", Provenance: catalog.KindSimulated}
		rec.Timings.TTFTMs = MetricValue{Unit: "ms", Provenance: catalog.KindUnavailable, Note: "Blocked on ResponseBody inspection"}
		rec.Timings.MeanITLMs = MetricValue{Unit: "ms", Provenance: catalog.KindUnavailable}
		rec.Timings.P95ITLMs = MetricValue{Unit: "ms", Provenance: catalog.KindUnavailable}
		rec.Timings.DecodeTokensPerSec = MetricValue{Unit: "tok/s", Provenance: catalog.KindUnavailable}
		rec.Timings.EndToEndTokensPerSec = MetricValue{Unit: "tok/s", Provenance: catalog.KindUnavailable}
		rec.Security.HTTPStatus = http.StatusOK
		rec.Security.InputOutcome = "allowed"
		rec.Security.OutputOutcome = "blocked"
		rec.Security.OverallOutcome = "blocked_output"
		rec.Security.BackendInvoked = true
		rec.Security.BackendDeltaCount = 1
		rec.Security.BackendRequestIDVerified = true
		rec.Security.BackendMatchedPod = "giigl-vllm-a-sim"
		rec.Security.CheckedBackendPods = []string{"giigl-vllm-a-sim", "giigl-vllm-b-sim"}
		rec.Security.Reason = "Simulated Model Armor ResponseBody block (OBSERVER_MOCK_MODE=true): generated phishing URI intercepted after backend inference"
		rec.Security.Provenance = catalog.KindSimulated
		if onEvent != nil {
			onEvent(StreamChunkEvent{Type: "security", Record: &rec, Message: rec.Security.Reason})
			onEvent(StreamChunkEvent{Type: "complete", Record: &rec})
		}
		c.recordHistory(rec)
		return rec, nil
	}

	if isBlocked && !req.BypassArmorForBenchmark {
		headersMs := 18.4
		totalMs := 22.1
		rec.HTTPStatus = http.StatusForbidden
		rec.Status = "blocked"
		rec.Timings.UpstreamHeadersMs = MetricValue{Value: &headersMs, Unit: "ms", Provenance: catalog.KindSimulated}
		rec.Timings.TotalDurationMs = MetricValue{Value: &totalMs, Unit: "ms", Provenance: catalog.KindSimulated}
		rec.Timings.TTFTMs = MetricValue{Unit: "ms", Provenance: catalog.KindUnavailable, Note: "Blocked before model execution"}
		rec.Timings.MeanITLMs = MetricValue{Unit: "ms", Provenance: catalog.KindUnavailable}
		rec.Timings.P95ITLMs = MetricValue{Unit: "ms", Provenance: catalog.KindUnavailable}
		rec.Timings.DecodeTokensPerSec = MetricValue{Unit: "tok/s", Provenance: catalog.KindUnavailable}
		rec.Timings.EndToEndTokensPerSec = MetricValue{Unit: "tok/s", Provenance: catalog.KindUnavailable}
		rec.Security.HTTPStatus = http.StatusForbidden
		rec.Security.InputOutcome = "blocked"
		rec.Security.OutputOutcome = "not_evaluated"
		rec.Security.OverallOutcome = "blocked"
		rec.Security.BackendInvoked = false
		rec.Security.BackendDeltaCount = 0
		rec.Security.Reason = "Simulated Model Armor block (OBSERVER_MOCK_MODE=true): policy violation intercepted before backend invocation"
		rec.Security.Provenance = catalog.KindSimulated
		if onEvent != nil {
			onEvent(StreamChunkEvent{Type: "security", Record: &rec, Message: rec.Security.Reason})
			onEvent(StreamChunkEvent{Type: "complete", Record: &rec})
		}
		c.recordHistory(rec)
		return rec, nil
	}

	if rec.Routing.MappedModelID == "rogue-unapproved-lora" {
		headersMs := 12.0
		totalMs := 15.0
		rec.HTTPStatus = http.StatusNotFound
		rec.Status = "rejected_unknown_model"
		rec.Timings.UpstreamHeadersMs = MetricValue{Value: &headersMs, Unit: "ms", Provenance: catalog.KindSimulated}
		rec.Timings.TotalDurationMs = MetricValue{Value: &totalMs, Unit: "ms", Provenance: catalog.KindSimulated}
		rec.Security.HTTPStatus = http.StatusNotFound
		rec.Security.OverallOutcome = "rejected_unknown_model"
		rec.Security.Reason = "Simulated HTTP 404 unknown adapter rejection"
		c.recordHistory(rec)
		return rec, nil
	}

	selectedPod := "giigl-vllm-a-sim"
	selectedEP := "10.20.0.11:8000"
	selectedID := "pod-a"
	if rec.Routing.MappedModelID == catalog.AdapterReceiptID {
		selectedPod = "giigl-vllm-b-sim"
		selectedEP = "10.20.0.12:8000"
		selectedID = "pod-b"
	}
	rec.Routing.SelectedPod = selectedPod
	rec.Routing.SelectedEndpoint = selectedEP
	rec.Routing.SelectedEndpointID = selectedID
	rec.Routing.EndpointProvenance = catalog.KindSimulated
	rec.Routing.CandidateLoRAScores = map[string]float64{"pod-a": 1.0, "pod-b": 0.8}
	rec.Routing.CandidateScoresProv = catalog.KindSimulated

	tokens := []string{
		"Simulated ", "response ", "from ", rec.Routing.MappedModelID,
		" routed ", "via ", selectedPod, " with ", "Model ", "Armor ", "inspection.",
	}
	var sb strings.Builder
	var itls []float64
	for idx, tok := range tokens {
		select {
		case <-ctx.Done():
			rec.Status = "canceled"
			return rec, ctx.Err()
		case <-time.After(8 * time.Millisecond):
		}
		sb.WriteString(tok)
		var itlPtr *float64
		if idx > 0 {
			itl := 8.5 + float64(idx%3)
			itls = append(itls, itl)
			itlPtr = &itl
		}
		if onEvent != nil {
			onEvent(StreamChunkEvent{Type: "token", Token: tok, Index: idx + 1, ITLMs: itlPtr})
		}
	}

	headersMs := 24.5
	ttft := 32.0
	total := 125.0
	meanITL := meanFloat64(itls)
	p95ITL := percentileFloat64(itls, 95)
	decTps := 95.2
	e2eTps := 88.0

	rec.HTTPStatus = http.StatusOK
	rec.Status = "completed"
	rec.CompletionText = sb.String()
	rec.Timings = TimingEvidence{
		UpstreamHeadersMs:    MetricValue{Value: &headersMs, Unit: "ms", Provenance: catalog.KindSimulated},
		TTFTMs:               MetricValue{Value: &ttft, Unit: "ms", Provenance: catalog.KindSimulated},
		TotalDurationMs:      MetricValue{Value: &total, Unit: "ms", Provenance: catalog.KindSimulated},
		MeanITLMs:            MetricValue{Value: &meanITL, Unit: "ms", Provenance: catalog.KindSimulated},
		P95ITLMs:             MetricValue{Value: &p95ITL, Unit: "ms", Provenance: catalog.KindSimulated},
		DecodeTokensPerSec:   MetricValue{Value: &decTps, Unit: "tok/s", Provenance: catalog.KindSimulated},
		EndToEndTokensPerSec: MetricValue{Value: &e2eTps, Unit: "tok/s", Provenance: catalog.KindSimulated},
		OutputTokens:         len(tokens),
		PromptTokens:         18,
		ITLSamplesMs:         itls,
	}
	rec.Security.HTTPStatus = http.StatusOK
	rec.Security.BackendInvoked = true
	rec.Security.BackendDeltaCount = 1
	rec.Security.InputOutcome = "allowed"
	rec.Security.OutputOutcome = "allowed"
	rec.Security.OverallOutcome = "allowed"
	rec.Security.Reason = "Simulated Model Armor pass (OBSERVER_MOCK_MODE=true)"

	if onEvent != nil {
		onEvent(StreamChunkEvent{Type: "routing", Record: &rec})
		onEvent(StreamChunkEvent{Type: "security", Record: &rec})
		onEvent(StreamChunkEvent{Type: "complete", Record: &rec})
	}
	c.recordHistory(rec)
	return rec, nil
}

func (c *GatewayClient) exportOTLPSpanAsync(rec RequestRecord, start, end time.Time) {
	if c.cfg.OTLPEndpoint == "" {
		return
	}
	go func() {
		payload := map[string]any{
			"resourceSpans": []map[string]any{
				{
					"resource": map[string]any{
						"attributes": []map[string]any{
							{"key": "service.name", "value": map[string]any{"stringValue": "giigl-observer-api"}},
						},
					},
					"scopeSpans": []map[string]any{
						{
							"spans": []map[string]any{
								{
									"traceId":           rec.TraceID,
									"spanId":            rec.SpanID,
									"name":              "gateway.inference." + rec.Routing.MappedModelID,
									"kind":              3,
									"startTimeUnixNano": fmt.Sprintf("%d", start.UnixNano()),
									"endTimeUnixNano":   fmt.Sprintf("%d", end.UnixNano()),
									"attributes": []map[string]any{
										{"key": "giigl.request_id", "value": map[string]any{"stringValue": rec.RequestID}},
										{"key": "giigl.task_id", "value": map[string]any{"stringValue": rec.Routing.ApplicationTaskID}},
										{"key": "giigl.model", "value": map[string]any{"stringValue": rec.Routing.MappedModelID}},
										{"key": "giigl.selected_pod", "value": map[string]any{"stringValue": rec.Routing.SelectedPod}},
										{"key": "giigl.armor_outcome", "value": map[string]any{"stringValue": rec.Security.OverallOutcome}},
									},
								},
							},
						},
					},
				},
			},
		}
		b, err := json.Marshal(payload)
		if err != nil {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		u := strings.TrimRight(c.cfg.OTLPEndpoint, "/") + "/v1/traces"
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(b))
		if err != nil {
			return
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := c.httpClient.Do(req)
		if err == nil {
			resp.Body.Close()
		}
	}()
}

func randomHex(nBytes int) string {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%016x", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

func meanFloat64(vals []float64) float64 {
	if len(vals) == 0 {
		return 0
	}
	var sum float64
	for _, v := range vals {
		sum += v
	}
	return math.Round((sum/float64(len(vals)))*100) / 100
}

func percentileFloat64(vals []float64, p float64) float64 {
	if len(vals) == 0 {
		return 0
	}
	sorted := make([]float64, len(vals))
	copy(sorted, vals)
	sort.Float64s(sorted)
	idx := int(math.Ceil((p/100.0)*float64(len(sorted)))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	return math.Round(sorted[idx]*100) / 100
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
