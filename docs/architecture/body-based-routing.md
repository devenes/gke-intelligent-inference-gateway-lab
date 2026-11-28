# Kubernetes Gateway API & Body-Based Routing

This guide explains the Kubernetes Gateway API resources deployed in **`gke-intelligent-inference-gateway-lab`** and why **Body-Based Routing (`bbr`)** is required to route OpenAI-compatible LLM requests.

---

## 1. Gateway API Resource Hierarchy in This Lab

Kubernetes [Gateway API](https://gateway-api.sigs.k8s.io/) separates infrastructure provisioning (`GatewayClass` and `Gateway`) from application traffic routing (`HTTPRoute`) and GKE-specific Envoy service extensions (`GCPTrafficExtension`, `GCPRoutingExtension`, `GCPBackendPolicy`, and `HealthCheckPolicy`).

```mermaid
flowchart TB
    GC["GatewayClass: gke-l7-rilb\n(Cluster-Scoped Google Cloud Controller)"]
    GW["Gateway: giigl-inference-gateway\n(10.10.0.5:80 — Listener: http)"]
    TE["GCPTrafficExtension: giigl-model-armor-extension\n(CEL: request.path.startsWith('/v1/'))"]
    RE["GCPRoutingExtension: giigl-body-based-router\n(gRPC ext_proc -> Service/giigl-body-based-router:9004)"]
    CM["ConfigMap: giigl-qwen-adapters\n(Label: inference.networking.k8s.io/bbr-managed: 'true')\nbaseModel: Qwen/Qwen2.5-0.5B-Instruct\nadapters: [xsum-lora, receipt-extractor]"]
    HR["HTTPRoute: giigl-inference-route\n• Rule 1: /v1 + Exact Header X-Gateway-Model-Name\n• Rule 2: /benchmark-no-armor/v1 + URLRewrite -> /v1\n• Rule 3: /v1 Default Fallback"]
    IP["InferencePool: giigl-qwen-pool\n(inference.networking.k8s.io/v1)\nSelector: giigl.io/inference-pool=giigl-qwen-pool"]
    BP["GCPBackendPolicy: giigl-qwen-pool\n(timeoutSec: 300, logging: enabled)"]
    HCP["HealthCheckPolicy: giigl-qwen-pool\n(HTTP GET :8000/health every 5s)"]

    GC -->|"Instantiates Regional Internal Envoy"| GW
    TE -->|"targetRefs"| GW
    RE -->|"targetRefs"| GW
    CM -.->|"Watched by BBR Pod"| RE
    HR -->|"parentRefs"| GW
    HR -->|"backendRefs"| IP
    BP -->|"targetRef"| IP
    HCP -->|"targetRef"| IP
```

**Figure 1 — Gateway API and GKE Extension Resource Relationships.** Every resource above is deployed in namespace `gke-intelligent-inference-gateway-lab` (`deploy/gateway/`, `deploy/model-armor/`, `deploy/llm-d/`) and verified with `Accepted=True` / `Programmed=True` in [`01-gateway-crds-images-tfstate.txt`](../../artifacts/test-results/audit-20261027-200430/01-gateway-crds-images-tfstate.txt).

---

## 2. Why Ordinary HTTP Routing Is Not Enough for OpenAI Requests

In standard REST APIs, the target resource is encoded in the URL path (e.g., `/models/xsum-lora/chat`) or an HTTP request header. However, the industry-standard **OpenAI Chat Completions API** sends every request to the exact same URL path (`POST /v1/chat/completions`) and places the target model or LoRA adapter identifier inside the JSON body:

```json
{
  "model": "xsum-lora",
  "messages": [
    {"role": "user", "content": "Summarize the following article in one sentence: ..."}
  ],
  "max_tokens": 48,
  "stream": true
}
```

Standard Kubernetes `Ingress` or `HTTPRoute` controllers only inspect HTTP headers and URL paths; they do **not** parse JSON request bodies. Without body-based routing, an `HTTPRoute` cannot distinguish `"model": "xsum-lora"` from `"model": "Qwen/Qwen2.5-0.5B-Instruct"` or route different models/adapter families to different `InferencePool`s.

---

## 3. How `GCPRoutingExtension` and Body-Based Router (`bbr`) Work

To bridge this gap, GKE Inference Gateway uses `GCPRoutingExtension/giigl-body-based-router` ([`deploy/llm-d/body-based-router.yaml`](../../deploy/llm-d/body-based-router.yaml)) to call the upstream **Body-Based Router** (`registry.k8s.io/gateway-api-inference-extension/bbr:v1.5.0@sha256:7b7fc8739fab501f0fc9f73bc6d5be8a27f135f570e1555fae6914494298a24d`) over Envoy `ext_proc` on port `9004` (`requestBodySendMode: "FullDuplexStreamed"`).

`bbr` runs three plugins configured via container arguments (`deploy/llm-d/body-based-router.yaml:92-97`):

1. **`body-field-to-header:model-extractor`**:
   - Configuration: `{"fieldName":"model","headerName":"X-Gateway-Model-Name"}`
   - Reads `"model"` from the JSON request body and sets the HTTP request header `X-Gateway-Model-Name` (e.g., `X-Gateway-Model-Name: xsum-lora`).
2. **`body-field-to-header:objective-extractor`**:
   - Configuration: `{"fieldName":"model","headerName":"x-gateway-inference-objective"}`
   - Sets `x-gateway-inference-objective: xsum-lora` so downstream components can match the corresponding `InferenceObjective` resource (`priority: 20` for LoRA adapters, `priority: 10` for base model in [`deploy/llm-d/inference-objectives.yaml`](../../deploy/llm-d/inference-objectives.yaml)).
3. **`base-model-to-header:base-model-mapper`**:
   - Watches all `ConfigMap`s in namespace `gke-intelligent-inference-gateway-lab` carrying label `inference.networking.k8s.io/bbr-managed: "true"` ([`deploy/model-serving/bbr-adapters-configmap.yaml`](../../deploy/model-serving/bbr-adapters-configmap.yaml)):
     ```yaml
     data:
       baseModel: Qwen/Qwen2.5-0.5B-Instruct
       adapters: |
         - xsum-lora
         - receipt-extractor
     ```
   - When the requested `"model"` is `xsum-lora` or `receipt-extractor`, `bbr` injects `X-Gateway-Base-Model-Name: Qwen/Qwen2.5-0.5B-Instruct`.

---

## 4. `HTTPRoute/giigl-inference-route` Rules Explained

Once `bbr` has injected `X-Gateway-Model-Name`, the Gateway evaluates the three rules in [`deploy/gateway/httproute.yaml`](../../deploy/gateway/httproute.yaml):

| Rule | Match Predicate(s) | Envoy Filter(s) | Target Backend | Purpose |
| :--- | :--- | :--- | :--- | :--- |
| **Rule 1 (Primary Protected Route)** | `PathPrefix: /v1` **AND** `Exact` header `X-Gateway-Model-Name` $\in$ `{Qwen/Qwen2.5-0.5B-Instruct, xsum-lora, receipt-extractor}` | None (Already matched `GCPTrafficExtension` via `request.path.startsWith("/v1/")`) | `InferencePool/giigl-qwen-pool` | Routes all approved base model and LoRA adapter requests after Model Armor `RequestBody` inspection and BBR header injection. |
| **Rule 2 (Benchmark Comparison Route)** | `PathPrefix: /benchmark-no-armor/v1` (No header match predicate) | `URLRewrite`: `ReplacePrefixMatch: /v1` | `InferencePool/giigl-qwen-pool` | Used only by the `model_armor_overhead` benchmark experiment to skip the `/v1/` `GCPTrafficExtension` CEL matcher while still traversing the same Gateway, BBR, and `InferencePool`. |
| **Rule 3 (Default `/v1` Fallback)** | `PathPrefix: /v1` | None (Protected by `GCPTrafficExtension`) | `InferencePool/giigl-qwen-pool` | Allows controlled negative-test requests (such as `"model": "rogue-unapproved-lora"` when `allow_unapproved_for_gateway_test: true`) to reach the pool so we can verify that vLLM rejects unknown adapters with `HTTP 404`. |

> [!WARNING]
> **Why Rule 1 vs. Rule 2 Matters for Benchmarking:**
> Because Rule 1 and Rule 2 are distinct rules inside `HTTPRoute/giigl-inference-route` (Rule 2 includes an Envoy `URLRewrite` filter and is programmed as a separate GKE Gateway `BackendService`), latency comparisons between `/v1/chat/completions` and `/benchmark-no-armor/v1/chat/completions` measure an **observed path-to-path latency difference**, not isolated Model Armor RPC latency alone. See [Benchmark Methodology](../benchmark-methodology.md) for the complete analysis.

---

## Next Steps

- See how `InferencePool/giigl-qwen-pool` selects a specific vLLM Pod in [LoRA-Aware Routing & `llm-d` Endpoint Picker](lora-aware-routing.md).
- Test base model and LoRA routing hands-on in [Tutorial 02](../tutorials/02-run-base-model-inference.md) and [Tutorial 03](../tutorials/03-run-lora-inference.md).
