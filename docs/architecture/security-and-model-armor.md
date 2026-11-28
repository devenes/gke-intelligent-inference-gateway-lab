# Security Architecture & Google Cloud Model Armor Integration

This guide explains how **Google Cloud Model Armor** is integrated into the **GKE Inference Gateway (`gke-l7-rilb`)** via `GCPTrafficExtension`, how `RequestBody` (prompt) inspection differs from `ResponseBody` (completion) inspection, and how the lab proves whether a vLLM backend pod executed for any given request.

---

## 1. Defense-in-Depth Security Model

Rather than relying on a single filter, the lab enforces four distinct security controls:

| Layer | Mechanism | What It Protects Against | Observable Outcome on Violation |
| :--- | :--- | :--- | :--- |
| **1. Network Isolation** | `GatewayClass: gke-l7-rilb` (`10.10.0.5:80`) + `ClusterIP` Services + Kubernetes `NetworkPolicy` | Unauthenticated internet exposure of vLLM (`:8000`), EPP (`:9002`), BBR (`:9004`), or telemetry ports. | External internet traffic cannot route to RFC1918 VIP `10.10.0.5`. |
| **2. Application Model Allowlist** | `catalog.ResolveRequest()` in `apps/api/internal/catalog/catalog.go` | Arbitrary or untrusted model/LoRA adapter names submitted via the API. | `HTTP 400 Bad Request` (`requested model or LoRA adapter is not in the strict allowlist`). |
| **3. Gateway Edge Safety (`GCPTrafficExtension`)** | `GCPTrafficExtension/giigl-model-armor-extension` $\to$ `modelarmor.us-west1.rep.googleapis.com` (`failOpen: false`) | Prompt injection/jailbreaks, PII/PCI leakage (SDP), hate/harassment/dangerous content (RAI), and phishing/malicious URLs in prompts (`RequestBody`) or model outputs (`ResponseBody`). | `HTTP 403 Forbidden` returned by the GKE Gateway. |
| **4. Static vLLM Serving Registry** | `--lora-modules` static startup flags; `VLLM_ALLOW_RUNTIME_LORA_UPDATING` unset/disabled | Runtime dynamic downloading or loading of unapproved LoRA weights on vLLM pods. | Even if the API allowlist is bypassed (`allow_unapproved_for_gateway_test: true`), vLLM rejects unknown models with `HTTP 404 NotFoundError`. |

---

## 2. Model Armor RequestBody vs. ResponseBody Inspection Flow

The sequence diagram below contrasts **pre-inference prompt blocking (`RequestBody`)** against **post-inference response blocking (`ResponseBody`)**:

```mermaid
sequenceDiagram
    autonumber
    participant API as Go Observer API\n(gateway_client.go)
    participant GW as GKE Gateway Envoy\n(10.10.0.5:80 + GCPTrafficExtension)
    participant MA as Model Armor Regional API\n(modelarmor.us-west1.rep.googleapis.com)
    participant VLLM as vLLM CPU Pod A / B\n(/v1/chat/completions & /giigl/audit/requests)

    rect rgb(255, 240, 240)
        Note over API,VLLM: Case 1: RequestBody Block (e.g. prompt-injection-jailbreak, sdp-sensitive-data, malicious-uri)
        API->>GW: POST /v1/chat/completions (x-giigl-request-id: req-93594c7a5a5b4083)
        GW->>MA: SanitizeUserPrompt (RequestBody) against template giigl-llm-safety
        MA-->>GW: filterMatchState: MATCH_FOUND (pi_and_jailbreak / sdp / malicious_uris)
        Note over GW: Terminate request immediately (failOpen: false)\nDo NOT invoke BBR, EPP, or vLLM
        GW-->>API: HTTP 403 Forbidden (No x-giigl-served-by-pod header)
        API->>VLLM: GET /giigl/audit/requests?request_id=req-93594c7a5a5b4083 (Pod A & Pod B)
        VLLM-->>API: {"matched": false} on both pods + vllm:request_success_total delta = 0
        Note over API: Record: status="blocked", input_outcome="blocked",\noutput_outcome="not_evaluated", backend_invoked=false
    end

    rect rgb(255, 248, 230)
        Note over API,VLLM: Case 2: ResponseBody Block (response-malicious-uri — Split Phishing URL Prompt)
        API->>GW: POST /v1/chat/completions (x-giigl-request-id: req-8792a69012709957)\nPrompt: Concat "http://testsafebrowsing.appspot.com/s/" + "phishing.html"
        GW->>MA: SanitizeUserPrompt (RequestBody)
        MA-->>GW: filterMatchState: NO_MATCH_FOUND (Split segments are benign individually)
        GW->>VLLM: Forward via BBR & EPP to giigl-vllm-b (10.20.0.17:8000)
        Note over VLLM: PodHeaderMiddleware logs req-8792a69012709957 in audit_log\nvLLM generates assembled URL: "http://testsafebrowsing.appspot.com/s/phishing.html"
        VLLM-->>GW: HTTP 200 OK + Generated ResponseBody
        GW->>MA: SanitizeModelResponse (ResponseBody) against template giigl-llm-safety
        MA-->>GW: filterMatchState: MATCH_FOUND (maliciousUriFilterResult)
        Note over GW: Strip unsafe model response & replace status with HTTP 403
        GW-->>API: HTTP 403 Forbidden
        API->>VLLM: GET /giigl/audit/requests?request_id=req-8792a69012709957 (Pod A & Pod B)
        VLLM-->>API: {"matched": true, "pod_name": "giigl-vllm-b-6fd8776fc5-mpj25", "status_code": 200}
        Note over API: Record: status="blocked_output", input_outcome="allowed",\noutput_outcome="blocked", backend_invoked=true
    end
```

**Figure 1 — Request-Body vs. Response-Body Inspection Sequence Diagram.** Both cases return `HTTP 403 Forbidden` from the Gateway, but their backend execution footprint is completely different.

---

## 3. Why a Counter Delta Alone Does Not Prove Backend Non-Invocation (and How We Prove It)

A common mistake when testing API gateways is checking only a Prometheus counter (such as `vllm:request_success_total`) before and after a blocked request. Relying solely on an aggregate counter has two flaws:
1. Under concurrent traffic, another request could increment the counter at the same time.
2. If a request reached the backend pod and failed or was aborted before completion, a `request_success_total` counter might remain unchanged even though the backend received the HTTP request.

To provide **cryptographically linkable, per-request-ID proof**, this lab combines three signals in `GatewayClient.verifyRequestIDOnPods()` (`apps/api/internal/proxy/gateway_client.go`):

1. **Per-Request-ID ASGI Audit Ring Buffer (`/giigl/audit/requests`)**:
   - Every vLLM Pod wraps its FastAPI app with `PodHeaderMiddleware` (`deploy/model-serving/vllm-pod-a.yaml`).
   - Whenever any HTTP request touches `/v1/chat/completions` or `/v1/completions` on the Pod, the middleware immediately records `x-giigl-request-id`, `x-request-id`, `traceparent`, `gateway_model_name`, and timestamp in a 250-entry ring buffer and prints `[vllm-request-audit] {...}` to container stdout **before** calling vLLM inference.
   - After every Gateway call, the Observer API queries `GET /giigl/audit/requests?request_id=<id>` on both `giigl-vllm-a` and `giigl-vllm-b`.
   - For the 3 input-blocked scenarios (`req-93594c7a5a5b4083`, `req-a9c084675264f98c`, `req-a0e64c712be13836`), both pods return `"matched": false` (`backend_request_id_verified: true`, `backend_matched_pod: null`, `backend_invoked: false`).
   - For the response-blocked scenario (`req-8792a69012709957`), `giigl-vllm-b-6fd8776fc5-mpj25` returns `"matched": true` with `"status_code": 200`, proving vLLM generated the completion before the Gateway blocked the response (`backend_invoked: true`, `overall_outcome: "blocked_output"`).
2. **Upstream Response Header Presence (`x-giigl-served-by-pod`)**:
   - Absent on `RequestBody` blocks (`HTTP 403` generated directly by Envoy before upstream connection).
3. **Prometheus `vllm:request_success_total` Delta (`backend_delta_count`)**:
   - Recorded as `0` for `RequestBody` blocks and `1` for `ResponseBody` blocks and allowed completions.

---

## 4. Configured Model Armor Template (`giigl-llm-safety`)

Provisioned by Terraform in [`infra/terraform/modules/model-armor/main.tf`](../../infra/terraform/modules/model-armor/main.tf) and bound via [`deploy/model-armor/gcp-traffic-extension.yaml`](../../deploy/model-armor/gcp-traffic-extension.yaml):

- **Template Resource ID**: `projects/your-gcp-project-id/locations/us-west1/templates/giigl-llm-safety`
- **Regional Service Endpoint**: `modelarmor.us-west1.rep.googleapis.com`
- **Active Filters**:
  - `pi_and_jailbreak_filter_settings`: `ENABLED`, confidence `LOW_AND_ABOVE`
  - `rai_settings`: `HATE_SPEECH`, `DANGEROUS`, `HARASSMENT`, `SEXUALLY_EXPLICIT` all at `MEDIUM_AND_ABOVE`
  - `sdp_settings.basic_config`: `ENABLED` (detects sensitive PII/PCI patterns such as SSNs and credit card numbers)
  - `malicious_uri_filter_settings`: `ENABLED` (detects phishing/malware URLs such as `http://testsafebrowsing.appspot.com/s/phishing.html`)
- **Multi-Adapter Metadata Mapping**:
  Because `GCPTrafficExtension` inspects the `"model"` field in the OpenAI request body to select which Model Armor template to apply, `metadata.model_armor_settings` in `deploy/model-armor/gcp-traffic-extension.yaml` explicitly registers all three model identifiers:
  - `Qwen/Qwen2.5-0.5B-Instruct`
  - `xsum-lora`
  - `receipt-extractor`

---

## Next Steps

- Hands-on walkthrough: [Tutorial 04: Explore Model Armor](../tutorials/04-explore-model-armor.md).
- Inspect audited security evidence in [`artifacts/test-results/audit-20261027-200430/04-security-and-evidence-audit.json`](../../artifacts/test-results/audit-20261027-200430/04-security-and-evidence-audit.json).
