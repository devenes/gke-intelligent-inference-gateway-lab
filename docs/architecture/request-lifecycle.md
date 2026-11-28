# End-to-End Inference Request Lifecycle

This document traces the exact sequence of events when a request flows through **`gke-intelligent-inference-gateway-lab`**, including all three possible execution outcomes:
1. **Branch A — Input Blocked Before Inference (`HTTP 403`)**: Model Armor blocks the prompt during `RequestBody` inspection; neither EPP nor vLLM is invoked (`backend_invoked: false`).
2. **Branch B — Allowed End-to-End Completion (`HTTP 200`)**: The prompt passes `RequestBody` inspection, traverses BBR and EPP, executes on the selected vLLM CPU Pod, passes `ResponseBody` inspection, and returns to the caller (`backend_invoked: true`).
3. **Branch C — Output Blocked After Inference (`HTTP 403`)**: The prompt passes `RequestBody` inspection and executes on the selected vLLM CPU Pod (`backend_invoked: true`), but the generated model output triggers a Model Armor `ResponseBody` filter (e.g., `malicious_uri_filter_settings`) and is replaced with `HTTP 403` before reaching the caller.

---

## 1. End-to-End Inference Sequence Diagram

```mermaid
sequenceDiagram
    autonumber
    actor User as User / Browser
    participant UI as React UI\n(giigl-web)
    participant API as Go Observer API\n(giigl-observer-api)
    participant GW as GKE Internal Gateway\n(10.10.0.5:80 Envoy)
    participant MA as Google Cloud Model Armor\n(us-west1 REP)
    participant BBR as Body-Based Router\n(bbr:v1.5.0 :9004)
    participant EPP as llm-d Endpoint Picker\n(epp:v1.0.0 :9002)
    participant VLLM as Selected vLLM CPU Pod\n(giigl-vllm-a or b :8000)
    participant Obs as Prometheus / OTel / Jaeger

    User->>UI: Select task (e.g. news_summarization) & submit prompt
    UI->>API: POST /api/infer (or /api/infer/stream)\n{task_id, model, prompt, max_tokens}
    Note over API: 1. Validate against strict allowlist\n(Qwen2.5-0.5B-Instruct, xsum-lora, receipt-extractor)\n2. Generate x-giigl-request-id & W3C traceparent\n3. Snapshot vLLM request counters (beforeCounts)

    alt Unapproved Model/Adapter (AllowUnapprovedForGatewayTest=false)
        API-->>UI: HTTP 400 Bad Request (Rejected at API allowlist boundary)
    else Approved Model/Adapter
        API->>GW: POST /v1/chat/completions\nHeaders: x-giigl-request-id, x-request-id, traceparent\nBody: {"model": "xsum-lora", "messages": [...], "stream": true}

        Note over GW,MA: GCPTrafficExtension (giigl-model-armor-extension)\nMatches CEL: request.path.startsWith("/v1/")
        GW->>MA: gRPC SanitizeUserPrompt (RequestBody)\nTemplate: giigl-llm-safety (PI/Jailbreak, RAI, SDP, Malicious URI)

        alt Branch A: Input Violates Model Armor Policy (MATCH_FOUND)
            MA-->>GW: Filter Match (Block Request)
            GW-->>API: HTTP 403 Forbidden (No x-giigl-served-by-pod header)
            API->>VLLM: GET /giigl/audit/requests?request_id=req-... (Both Pods A & B)
            VLLM-->>API: {"matched": false} on both Pods (backend_invoked: false)
            API-.->Obs: Export OTLP Span & Increment blocked counter
            API-->>UI: Record: status="blocked", overall_outcome="blocked", backend_invoked=false
        else Input Allowed by Model Armor (NO_MATCH_FOUND)
            MA-->>GW: Allow RequestBody

            Note over GW,BBR: GCPRoutingExtension (giigl-body-based-router)
            GW->>BBR: gRPC ext_proc (:9004) RequestBody
            Note over BBR: Parse JSON "model": "xsum-lora"\nLookup ConfigMap/giigl-qwen-adapters
            BBR-->>GW: Inject Headers:\nX-Gateway-Model-Name: xsum-lora\nx-gateway-inference-objective: xsum-lora\nX-Gateway-Base-Model-Name: Qwen/Qwen2.5-0.5B-Instruct

            Note over GW,EPP: HTTPRoute (giigl-inference-route Rule 1)\nMatches X-Gateway-Model-Name -> InferencePool/giigl-qwen-pool
            loop Every 500ms (Out-of-Band Background Scrape)
                EPP-.->VLLM: GET /metrics (vllm:lora_requests_info, queue, kv_cache)
            end
            GW->>EPP: gRPC ext_proc (:9002) Pick Endpoint for TargetModel="xsum-lora"
            Note over EPP: Score giigl-vllm-a & giigl-vllm-b:\nlora-affinity-scorer (w=4) + queue (w=2)\n+ kv-cache (w=2) + prefix-cache (w=2)
            EPP-.->Obs: Export OTLP Span (request_orchestration) & JSON score log (--v=4)
            EPP-->>GW: Select winning Pod (e.g. 10.20.0.17:8000)\nSet x-gateway-destination-endpoint: 10.20.0.17:8000

            GW->>VLLM: POST /v1/chat/completions to selected Pod (:8000)
            Note over VLLM: 1. PodHeaderMiddleware records request_id in audit deque\n& prints [vllm-request-audit] to stdout\n2. vLLM executes Qwen2.5-0.5B + xsum-lora (PunicaWrapperCPU)\n3. Attaches x-giigl-served-by-pod & x-giigl-served-by-endpoint
            VLLM-->>GW: HTTP 200 SSE Stream (completion tokens)

            GW->>MA: gRPC SanitizeModelResponse (ResponseBody)\nInspect generated completion against giigl-llm-safety

            alt Branch C: Generated Output Violates Model Armor Policy (MATCH_FOUND)
                MA-->>GW: Filter Match on ResponseBody (e.g. assembled phishing URL)
                GW-->>API: HTTP 403 Forbidden (Response replaced by Gateway Traffic Extension)
                API->>VLLM: GET /giigl/audit/requests?request_id=req-... (Both Pods A & B)
                VLLM-->>API: {"matched": true, "pod_name": "giigl-vllm-b-..."} (backend_invoked: true)
                API-.->Obs: Export OTLP Span & Correlate EPP/vLLM logs
                API-->>UI: Record: status="blocked_output", input_outcome="allowed",\noutput_outcome="blocked", backend_invoked=true
            else Branch B: Generated Output Allowed (NO_MATCH_FOUND)
                MA-->>GW: Allow ResponseBody
                GW-->>API: HTTP 200 OK + SSE chunks + x-giigl-served-by-pod header
                Note over API: Measure monotonic TTFT (1st token),\nper-token ITL, and TotalDurationMs
                API->>VLLM: GET /giigl/audit/requests?request_id=req-... (Verify backend record)
                VLLM-->>API: {"matched": true, "pod_name": "giigl-vllm-b-..."}
                API-.->Obs: Export OTLP Span & Query EPP candidate scores
                API-->>UI: HTTP 200 JSON / SSE Stream with Provenance-Labeled RequestRecord
            end
        end
    end
```

**Figure 1 — End-to-End Inference Sequence Diagram.** Notice that `RequestBody` blocks (Branch A) terminate at step 7 before `bbr`, `epp`, or `vLLM` execute, whereas `ResponseBody` blocks (Branch C) occur at step 18 *after* `vLLM` has already generated the completion.

---

## 2. Header & Payload Transformations Across the Request Path

As a request moves from the Go Observer API (`apps/api/internal/proxy/gateway_client.go`) through the Gateway to a vLLM Pod and back, specific headers are injected and consumed at each hop:

| Hop | Component | Header / Field | Value in Example Request (`xsum-lora`) | Purpose & Consumer |
| :--- | :--- | :--- | :--- | :--- |
| **1. Client $\to$ Gateway** | `giigl-observer-api` (`gateway_client.go`) | `x-giigl-request-id` & `x-request-id` | `req-6956988f858cf1c9` | Unique correlation ID used to join Observer API records, EPP `--v=4` logs, and vLLM `/giigl/audit/requests` entries. |
| **1. Client $\to$ Gateway** | `giigl-observer-api` (`gateway_client.go`) | `traceparent` | `00-70b8b962d0f438abfdf3a42dd47ba506-29963a84f362d910-01` | W3C Trace Context propagated into Envoy, EPP (`giigl-epp`), and Jaeger. |
| **1. Client $\to$ Gateway** | `giigl-observer-api` (`gateway_client.go`) | JSON Body `"model"` | `"xsum-lora"` | Standard OpenAI chat completions model identifier. |
| **2. Gateway $\leftrightarrow$ BBR** | `giigl-body-based-router` (`bbr:v1.5.0`) | `X-Gateway-Model-Name` | `xsum-lora` | Extracted from JSON `"model"` by `body-field-to-header:model-extractor`; matched by `HTTPRoute/giigl-inference-route` Rule 1. |
| **2. Gateway $\leftrightarrow$ BBR** | `giigl-body-based-router` (`bbr:v1.5.0`) | `x-gateway-inference-objective` | `xsum-lora` | Extracted from JSON `"model"` by `body-field-to-header:objective-extractor`; informs EPP which `InferenceObjective` priority (`20`) applies. |
| **2. Gateway $\leftrightarrow$ BBR** | `giigl-body-based-router` (`bbr:v1.5.0`) | `X-Gateway-Base-Model-Name` | `Qwen/Qwen2.5-0.5B-Instruct` | Resolved by `base-model-to-header:base-model-mapper` using `ConfigMap/giigl-qwen-adapters`. |
| **3. Gateway $\leftrightarrow$ EPP** | `giigl-qwen-pool-epp` (`epp:v1.0.0`) | `x-gateway-destination-endpoint` | `10.20.0.17:8000` | Instructs the GKE Gateway Envoy proxy which specific vLLM Pod IP:port in `InferencePool/giigl-qwen-pool` must receive the request. |
| **4. vLLM $\to$ Client** | `PodHeaderMiddleware` (`vllm-pod-a/b.yaml`) | `x-giigl-served-by-pod` | `giigl-vllm-b-6fd8776fc5-mpj25` | Directly observed Pod name (`ObservationKind = "observed"`) returned in HTTP response headers. |
| **4. vLLM $\to$ Client** | `PodHeaderMiddleware` (`vllm-pod-a/b.yaml`) | `x-giigl-served-by-endpoint` & `x-giigl-endpoint-id` | `10.20.0.17:8000` / `pod-b` | Directly observed Pod IP:port and short endpoint ID (`pod-a` or `pod-b`). |

---

## 3. How Timing Metrics Are Measured on Streaming Responses

In `apps/api/internal/proxy/gateway_client.go`, the Go Observer API uses a monotonic clock (`start := time.Now()`) around the HTTP request to `http://10.10.0.5:80`:

1. **`upstream_headers_ms` (`measured`)**: Elapsed milliseconds from sending the HTTP request until `httpClient.Do(req)` returns the HTTP response headers (`HTTP 200` or `HTTP 403`).
2. **`ttft_ms` — Time to First Token (`measured`)**: Elapsed milliseconds from `start` until the first SSE `data: {...}` chunk containing a non-empty `choices[0].delta.content` token arrives from the Gateway.
   - *Important Nuance:* When `GCPTrafficExtension` (`ResponseBody` inspection) is active on `/v1/chat/completions`, the Gateway buffers response chunks to run Model Armor output inspection before releasing the stream to the client. This increases observed client-side `ttft_ms` compared to the uninspected benchmark route (`/benchmark-no-armor/v1/chat/completions`).
3. **`itl_samples_ms` — Inter-Token Latency (`measured`)**: Elapsed milliseconds between consecutive non-empty token chunks (`now.Sub(prevTokenTime)`).
4. **`mean_itl_ms` and `p95_itl_ms` (`derived`)**: Arithmetic mean and 95th percentile calculated from `itl_samples_ms`.
5. **`total_duration_ms` (`measured`)**: Total end-to-end wall-clock milliseconds from `start` until `data: [DONE]` (or error/block completion).

---

## Next Steps

- Examine the security inspection branch in detail in [Security & Google Cloud Model Armor](security-and-model-armor.md).
- Understand how `bbr` and `HTTPRoute` interact in [Gateway API & Body-Based Routing](body-based-routing.md).
