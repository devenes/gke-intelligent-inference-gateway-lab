# Observability & Telemetry Provenance Architecture

This guide explains how metrics, structured audit logs, and distributed traces are collected across **`gke-intelligent-inference-gateway-lab`**, how a single request ID (`x-giigl-request-id`) and W3C `traceparent` correlate evidence across every layer, and how the `ObservationKind` provenance model prevents misleading telemetry claims.

---

## 1. Observability Architecture Diagram

```mermaid
flowchart TB
    subgraph Caller["Request Origin & Correlation Headers"]
        API["Go Observer API\n(giigl-observer-api :8080)\nGenerates:\n• x-giigl-request-id: req-...\n• x-request-id: req-...\n• traceparent: 00-<trace_id>-<span_id>-01"]
    end

    subgraph DataPlane["Instrumented Inference Data Plane"]
        GW["GKE Internal Gateway\n(10.10.0.5:80 Envoy)\nPropagates x-request-id,\nx-giigl-request-id, traceparent"]
        EPP["llm-d Endpoint Picker\n(giigl-qwen-pool-epp)\n• :9090/metrics (Prometheus)\n• --v=4 JSON stdout logs\n• OTLP gRPC traces (service: giigl-epp)"]
        PodA["vLLM CPU Pod A (giigl-vllm-a)\n• :8000/metrics (vllm:lora_requests_info)\n• :8000/giigl/audit/requests (Ring Buffer)\n• [vllm-request-audit] stdout JSON\n• Response header: x-giigl-served-by-pod"]
        PodB["vLLM CPU Pod B (giigl-vllm-b)\n• :8000/metrics (vllm:lora_requests_info)\n• :8000/giigl/audit/requests (Ring Buffer)\n• [vllm-request-audit] stdout JSON\n• Response header: x-giigl-served-by-pod"]
    end

    subgraph Collectors["In-Cluster Observability Backend (deploy/observability/)"]
        Prom["Prometheus (prometheus:v2.54.1 :9090)\nScrape Interval: 5s\n4 Active Jobs:\n1. llm-d-epp (:9090)\n2. vllm-pod-a (:8000)\n3. vllm-pod-b (:8000)\n4. observer-api (:8080)"]
        OTel["OpenTelemetry Collector\n(otel-collector :4317 gRPC / :4318 HTTP)\nBatch Processor (200ms)"]
        Jaeger["Jaeger All-in-One\n(jaeger:1.62.0 :16686 Query / :4317 OTLP)\nServices: giigl-observer-api, giigl-epp"]
    end

    subgraph GCP["Google Cloud Observability (us-west1)"]
        CloudLog["Cloud Logging & Log-Based Metrics\n• giigl_observer_inference_requests_total\n• giigl_observer_model_armor_blocks_total"]
    end

    API ==>|"HTTP Request + Correlation Headers"| GW
    GW <-->|"gRPC ext_proc :9002"| EPP
    GW ==>|"Forwarded HTTP Request"| PodA
    GW ==>|"Forwarded HTTP Request"| PodB

    %% Metrics Scraping
    EPP -.->|"500ms Live Scheduling Scrape\nGET :8000/metrics"| PodA
    EPP -.->|"500ms Live Scheduling Scrape\nGET :8000/metrics"| PodB
    Prom -.->|"5s Scrape"| EPP
    Prom -.->|"5s Scrape"| PodA
    Prom -.->|"5s Scrape"| PodB
    Prom -.->|"5s Scrape"| API

    %% Distributed Tracing
    API -.->|"OTLP HTTP :4318\n(service: giigl-observer-api)"| OTel
    EPP -.->|"OTLP gRPC :4317\n(service: giigl-epp)"| OTel
    OTel -.->|"OTLP :4317"| Jaeger

    %% Audit & Correlation Queries
    API -.->|"GET /giigl/audit/requests?request_id=..."| PodA
    API -.->|"GET /giigl/audit/requests?request_id=..."| PodB
    API -.->|"K8s API: Pod Logs (--v=4 EPP scores)"| EPP
    API -.->|"HTTP Query :9090/api/v1/..."| Prom
    API -.->|"HTTP Query :16686/api/traces"| Jaeger
    DataPlane -.->|"Container stdout/stderr"| CloudLog
    API -.->|"Structured JSON slog"| CloudLog
```

**Figure 1 — Observability and Telemetry Correlation Architecture.** Notice the two distinct metric-scraping loops: EPP scrapes vLLM `/metrics` every **`500ms`** for real-time scheduling decisions, while Prometheus scrapes EPP, both vLLM Pods, and the Observer API every **`5s`** for time-series storage and UI inspection.

---

## 2. Prometheus Scrape Targets & Key Metrics

Configured in [`deploy/observability/prometheus.yaml`](../../deploy/observability/prometheus.yaml) and verified with `4/4` `health: "up"` targets in [`10-prometheus-targets.json`](../../artifacts/test-results/20261027-190600/10-prometheus-targets.json):

| Prometheus `job_name` | Scrape Endpoint | Key Exported Metrics | Metric Type & Semantics |
| :--- | :--- | :--- | :--- |
| **`vllm-pod-a`** & **`vllm-pod-b`** | `giigl-vllm-a:8000/metrics` `giigl-vllm-b:8000/metrics` | `vllm:lora_requests_info{max_lora, running_lora_adapters, waiting_lora_adapters}` | **Timestamp-Encoded Gauge**: Value is the Unix timestamp when the label tuple `(max_lora, running_lora_adapters, waiting_lora_adapters)` was last recorded. Selects the highest-timestamp series to determine current in-flight adapters. |
| **`vllm-pod-a`** & **`vllm-pod-b`** | `:8000/metrics` | `vllm:num_requests_running`, `vllm:num_requests_waiting`, `vllm:kv_cache_usage_perc`, `vllm:request_success_total` | **Gauges & Counter**: Real-time active requests, queue depth, KV cache block utilization (`0.0–1.0`), and cumulative completed requests per `model_name`. |
| **`llm-d-epp`** | `giigl-qwen-pool-epp:9090/metrics` | `inference_pool_ready_pods`, `inference_objective_request_total`, `inference_objective_running_requests` | **Gauges & Counters**: Pool readiness and per-model/adapter request counters tracked by `llm-d` EPP (`v1.0.0`). |
| **`observer-api`** | `giigl-observer-api:8080/metrics` | `giigl_observer_requests_total`, `giigl_observer_blocked_requests_total`, `giigl_observer_error_requests_total` | **Counters**: Total inference requests, Model Armor blocks (`RequestBody` + `ResponseBody`), and upstream errors observed by the Go Observer API. |

---

## 3. Distributed Tracing (OpenTelemetry Collector & Jaeger)

Both the Go Observer API and `llm-d` EPP export OpenTelemetry (OTLP) spans to `Deployment/otel-collector` ([`deploy/observability/otel-collector.yaml`](../../deploy/observability/otel-collector.yaml)), which batches and forwards them to `Deployment/jaeger` ([`deploy/observability/jaeger.yaml`](../../deploy/observability/jaeger.yaml)):

1. **Trace Context Generation (`giigl-observer-api`)**:
   - For every inference request, `GatewayClient` generates a 16-byte `trace_id` and 8-byte `span_id`, formats `traceparent: 00-<trace_id>-<span_id>-01`, attaches it to the outbound HTTP request to `10.10.0.5:80`, and exports the parent span (`POST /v1/chat/completions`, service `giigl-observer-api`) to `otel-collector:4318/v1/traces`.
2. **Child Span Propagation in EPP (`giigl-epp`)**:
   - The GKE Gateway forwards `traceparent` over gRPC `ext_proc` to `giigl-qwen-pool-epp:9002`.
   - Because EPP runs with `--tracing=true` and `OTEL_EXPORTER_OTLP_ENDPOINT=http://otel-collector...:4317`, EPP creates a child span (`request_orchestration`, scope `llm-d-router/pkg/epp/requestcontrol`, service `giigl-epp`) under the **exact same `traceID`**.
   - Verified in [`10-jaeger-traces.json`](../../artifacts/test-results/20261027-190600/10-jaeger-traces.json) (e.g., `traceID: 27626aa56b2da1020ade88897ea3d6bd` for `base_qwen`, `70b8b962d0f438abfdf3a42dd47ba506` for `xsum-lora`, `b3def2b3811e8ee2258e80377649c014` for `receipt-extractor`).

> [!NOTE]
> **Deployed Trace Scope:** In the current deployment, `giigl-observer-api` and `giigl-epp` actively export spans to Jaeger (`10-jaeger-services.json` lists `["giigl-observer-api", "giigl-epp"]`). `giigl-body-based-router` runs with `--tracing=false`, and `vLLM` records `traceparent` inside its `/giigl/audit/requests` JSON audit entries rather than exporting OTLP spans directly.

---

## 4. How Request IDs Correlate Evidence Across 4 Sources

Every request is assigned a deterministic correlation ID (`req-<16 hex chars>`, e.g., `req-8792a69012709957`) sent in both `x-giigl-request-id` and `x-request-id`:

| Source | How to Look Up `req-8792a69012709957` | What It Proves |
| :--- | :--- | :--- |
| **1. Observer API (`GET /api/requests/{id}`)** | `curl http://127.0.0.1:18080/api/requests/req-8792a69012709957` | Full `RequestRecord`: task mapping, timings, `status`, `security` outcomes, and `routing` evidence. |
| **2. EPP Structured Logs (`kubectl logs deploy/giigl-qwen-pool-epp`)** | `kubectl logs -n gke-intelligent-inference-gateway-lab deploy/giigl-qwen-pool-epp \| grep req-8792a69012709957` | Per-pod `lora-affinity-scorer`, `queue-scorer`, `kv-cache-utilization-scorer`, and `prefix-cache-scorer` candidate scores and selected Pod IP:port. |
| **3. vLLM Per-Pod Audit Ring Buffer (`GET /giigl/audit/requests`)** | `GET http://giigl-vllm-b:8000/giigl/audit/requests?request_id=req-8792a69012709957` | Proves whether the HTTP request actually reached the vLLM Pod, which `X-Gateway-Model-Name` header arrived, and what HTTP status vLLM returned (`200` vs. not reached). |
| **4. Jaeger Trace Query (`GET :16686/api/traces/{trace_id}`)** | Look up `trace_id` from the `RequestRecord` in Jaeger | End-to-end span hierarchy across `giigl-observer-api` and `giigl-epp`. |

---

## 5. The `ObservationKind` Provenance Model

Defined in [`apps/api/internal/catalog/catalog.go`](../../apps/api/internal/catalog/catalog.go) and rendered via [`ObservationBadge.tsx`](../../apps/web/src/components/ObservationBadge.tsx) in the React UI, every telemetry field carries one of six explicit provenance labels:

| `ObservationKind` Badge | Definition in This Lab | Concrete Examples |
| :--- | :--- | :--- |
| **`observed`** | Directly read from an authoritative upstream HTTP header, Kubernetes resource status, EPP structured decision log, or vLLM audit record. | `selected_pod` (from `x-giigl-served-by-pod`), `candidate_lora_scores` (from EPP `--v=4` logs), `backend_request_id_verified` (from `/giigl/audit/requests`). |
| **`measured`** | Directly timed on the live request stream using a monotonic clock in the Go Observer API. | `upstream_headers_ms`, `ttft_ms`, `total_duration_ms`, `itl_samples_ms`. |
| **`derived`** | Deterministically computed from `measured` or `observed` values using a documented formula. | `mean_itl_ms`, `p95_itl_ms`, `decode_tokens_per_sec`, `e2e_tokens_per_sec`, or deterministic EPP score reconstruction when log scrape is pending. |
| **`aggregate`** | Scraped from a pod-level or pool-level Prometheus counter/gauge (`GET /metrics`). | `vllm:lora_requests_info`, `vllm:num_requests_running`, `vllm:kv_cache_usage_perc`. |
| **`unavailable`** | Signal is not emitted by the upstream component or does not apply to the request outcome. | `ttft_ms` and `mean_itl_ms` on a request blocked by Model Armor (`HTTP 403`) where no tokens were generated (`value: null`, never coerced to `0`). |
| **`simulated`** | Generated by the offline in-process simulator (`OBSERVER_MOCK_MODE=true`) for unit/local tests. | Never used in live GKE mode (`mock_mode: false`). |

---

## Next Steps

- Practice inspecting EPP logs, Prometheus metrics, and Jaeger traces in [Tutorial 05: Observe EPP and vLLM](../tutorials/05-observe-epp-and-vllm.md).
- Review statistical aggregation rules in [Benchmark Methodology & Interpretation](../benchmark-methodology.md).
