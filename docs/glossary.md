# Glossary of Terms — GKE Intelligent Inference Gateway Lab

Every definition below is grounded in how the concept is implemented and verified in **`gke-intelligent-inference-gateway-lab`**.

---

### AI Inference
The runtime process of feeding an input prompt into a trained language model (`Qwen/Qwen2.5-0.5B-Instruct`) to generate output tokens (prefill followed by autoregressive decode), as opposed to training or fine-tuning model weights.

### Base Model
The foundational pre-trained/instruction-tuned language model (`Qwen/Qwen2.5-0.5B-Instruct`, commit `7ae557604adf67be50417f59c2c2f167def9a775`, `942.3 MiB` in `bfloat16`) loaded once into memory on both `giigl-vllm-a` and `giigl-vllm-b` and shared across all LoRA adapters.

### LoRA (Low-Rank Adaptation)
A Parameter-Efficient Fine-Tuning (PEFT) technique that freezes the base model weights $W_0$ and injects small trainable low-rank matrices $A$ and $B$ ($\Delta W = \frac{\alpha}{r} B A$) into transformer layers. In this lab, `xsum-lora` (`2.09 MiB`) and `receipt-extractor` (`33.6 MiB`) specialize `Qwen/Qwen2.5-0.5B-Instruct` for news summarization and receipt JSON extraction without duplicating the `942.3 MiB` base model.

### LoRA Rank ($r$)
The inner dimension $r$ of the low-rank decomposition matrices $B \in \mathbb{R}^{d \times r}$ and $A \in \mathbb{R}^{r \times k}$. A smaller rank (`r=4` on `xsum-lora`) uses fewer parameters (`2.09 MiB`), whereas a larger rank (`r=16` on `receipt-extractor`, `33.6 MiB`) provides higher adaptation capacity for structured extraction. Both vLLM pods set `--max-lora-rank=16` to support ranks up to 16.

### `--max-loras` vs. `--max-cpu-loras`
Two distinct LoRA capacity settings in `vllm/vllm-openai-cpu:v0.31.0` (`LRUCacheLoRAModelManager`):
- **`--max-loras=1` (`self.lora_slots = 1`)**: The maximum number of distinct LoRA adapters that can be simultaneously active in a single forward-pass batch (`_active_adapters`, exported as `max_lora="1"` in `vllm:lora_requests_info`). Concurrent requests for the *same* adapter share active slot `0`; switching to a *different* adapter on the same Pod requires evicting the previous adapter from active slot `0` (`_active_adapters.remove_oldest()`) and copying the new adapter's weights from `_registered_adapters`.
- **`--max-cpu-loras=2` (`self.capacity = 2`)**: The maximum number of parsed `LoRAModel` checkpoints retained in the worker's `_registered_adapters` CPU RAM cache (`AdapterLRUCache`). Because `--max-cpu-loras=2` matches the `2` static adapters (`xsum-lora` and `receipt-extractor`), neither adapter is evicted from `_registered_adapters` back to disk once loaded.

### vLLM
An open-source, high-throughput LLM serving engine implementing PagedAttention, continuous batching, prefix caching, and multi-LoRA serving. In this lab, both serving pods run the official CPU-only image `docker.io/vllm/vllm-openai-cpu:v0.31.0` (`PunicaWrapperCPU`).

### CPU-Only Inference
Running LLM prefill and token decoding exclusively on general-purpose CPU cores (`1x c3-standard-8`, `8 vCPU`, Intel 4th Gen Xeon Sapphire Rapids with AMX `bfloat16` hardware acceleration, `0` GPUs, `0` TPUs) to keep monthly cloud infrastructure cost under the `\$500/month` guardrail (`\$330.52/month` net estimate).

### Gateway API
The official Kubernetes SIG-Network specification (`gateway.networking.k8s.io/v1`) that models L4/L7 traffic routing using role-oriented resources (`GatewayClass`, `Gateway`, `HTTPRoute`) and extension attachment points.

### GatewayClass
A cluster-scoped Gateway API resource that defines which controller provisions and manages `Gateway` instances. This lab uses GKE's built-in **`gke-l7-rilb`** class (Regional Internal Application Load Balancer backed by Google-managed Envoy proxies).

### Gateway
A namespaced Gateway API resource (`Gateway/giigl-inference-gateway`) that instantiates a load balancer entry point (`10.10.0.5:80` on listener `http`) in the cluster's VPC.

### HTTPRoute
A namespaced Gateway API resource (`HTTPRoute/giigl-inference-route`) attached to `Gateway/giigl-inference-gateway` that matches HTTP paths (`/v1`, `/benchmark-no-armor/v1`) and headers (`X-Gateway-Model-Name`) and forwards traffic to `InferencePool/giigl-qwen-pool`.

### Body-Based Routing (BBR)
The pattern of inspecting an HTTP request's JSON payload at the gateway layer (`POST /v1/chat/completions`) to extract the `"model"` field into HTTP headers (`X-Gateway-Model-Name`, `x-gateway-inference-objective`, `X-Gateway-Base-Model-Name`) before `HTTPRoute` matching occurs. Implemented in this lab via `GCPRoutingExtension/giigl-body-based-router` calling `registry.k8s.io/gateway-api-inference-extension/bbr:v1.5.0` on gRPC port `9004`.

### `GCPRoutingExtension`
A GKE Custom Resource (`networking.gke.io/v1`) that instructs the GKE Gateway Envoy proxy to invoke an external gRPC `ext_proc` service (`giigl-body-based-router:9004`) during request routing so header mutations take effect prior to `HTTPRoute` selection.

### `GCPTrafficExtension`
A GKE Custom Resource (`networking.gke.io/v1`) that hooks into Envoy request and response lifecycle events (`RequestHeaders`, `RequestBody`, `ResponseHeaders`, `ResponseBody`) on `Gateway/giigl-inference-gateway` to invoke Google Cloud Model Armor (`modelarmor.us-west1.rep.googleapis.com`).

### InferencePool
A Gateway API Inference Extension CRD (`inference.networking.k8s.io/v1`, `InferencePool/giigl-qwen-pool`) that groups a set of model-serving Pods (`selector: giigl.io/inference-pool=giigl-qwen-pool`) and delegates per-request endpoint selection to an `endpointPickerRef` (`Service/giigl-qwen-pool-epp:9002`).

### Endpoint Picker (EPP)
The in-pool scheduler (`ghcr.io/llm-d/llm-d-router-endpoint-picker:v1.0.0`, `Deployment/giigl-qwen-pool-epp`) that scrapes real-time Prometheus metrics from candidate vLLM pods every `500ms`, runs a weighted scoring pipeline (`EndpointPickerConfig`), and tells the GKE Gateway which specific Pod IP:port (`x-gateway-destination-endpoint`) should serve each request.

### Affinity Scorer (`lora-affinity-scorer`)
An EPP scheduling plugin (`weight: 4` in `ConfigMap/giigl-qwen-pool-epp`) that scores candidate vLLM pods based on their `vllm:lora_requests_info` state: `1.0` when the target adapter is actively executing on the pod, `0.8` when the pod has an open LoRA slot (`len(Active ∪ Waiting) < max_lora`), `0.6` when queued, and `0.0` when the pod's active LoRA slot (`max_lora=1`) is occupied by a different adapter.

### KV Cache (Key-Value Cache)
Memory blocks allocated on each vLLM worker (`VLLM_CPU_KVCACHE_SPACE=2` GiB per Pod, `--block-size=64`, `--enable-prefix-caching`) that store attention key and value tensors for previously processed tokens so autoregressive decoding does not recompute past tokens.

### TTFT (Time to First Token)
Monotonic elapsed time (in milliseconds) from sending the HTTP inference request until the caller receives the first non-empty generated token chunk in the SSE stream (`timings.ttft_ms`). Reflects gateway callouts, queueing, prompt prefill, and any response-inspection buffering.

### ITL (Inter-Token Latency)
Monotonic elapsed time (in milliseconds) between consecutive generated token chunks during SSE streaming decode (`timings.mean_itl_ms` and `timings.p95_itl_ms`).

### E2E Latency (End-to-End Latency)
Total wall-clock time (in milliseconds) from sending the HTTP inference request until the entire completion stream finishes (`data: [DONE]`) or returns a terminal error/block response (`timings.total_duration_ms` / `e2e_latency_ms`).

### `p50` and `p95`
The 50th percentile (median) and 95th percentile of a sorted sample distribution. In `apps/api/internal/benchmark/runner.go`, percentiles are computed using the nearest-rank formula $\text{idx} = \lceil (p / 100) \times N \rceil - 1$.

### Model Armor
Google Cloud's managed AI safety service (`modelarmor.us-west1.rep.googleapis.com`) that inspects prompts and completions against configurable security templates (`projects/your-gcp-project-id/locations/us-west1/templates/giigl-llm-safety`) covering Prompt Injection/Jailbreak, Responsible AI (RAI), Sensitive Data Protection (SDP), and Malicious URI detection.

### Request-Body Inspection
Model Armor evaluation of the incoming user prompt (`SanitizeUserPrompt` on the Envoy `RequestBody` event). When a violation is found (`MATCH_FOUND`), the GKE Gateway immediately returns `HTTP 403 Forbidden` and **never invokes** BBR, EPP, or vLLM (`backend_invoked: false`).

### Response-Body Inspection
Model Armor evaluation of the LLM-generated completion (`SanitizeModelResponse` on the Envoy `ResponseBody` event). When a violation is found (such as the assembled phishing URL in `response-malicious-uri`), vLLM has **already executed** (`backend_invoked: true`), and the GKE Gateway blocks the unsafe output by returning `HTTP 403 Forbidden` (`overall_outcome: "blocked_output"`).

### OpenTelemetry (OTel)
The open-source observability framework used for W3C Trace Context propagation (`traceparent`) and span export (`otel-collector` receiving OTLP gRPC on `:4317` from `giigl-epp` and OTLP HTTP on `:4318` from `giigl-observer-api`).

### Prometheus
The in-cluster time-series metrics server (`prometheus:v2.54.1` on `:9090`) that scrapes `llm-d-epp`, `vllm-pod-a`, `vllm-pod-b`, and `observer-api` every `5s`.

### Jaeger
The in-cluster distributed tracing backend and query service (`jaegertracing/all-in-one:1.62.0` on `:16686`) that stores and visualizes multi-service request traces (`giigl-observer-api` $\to$ `giigl-epp`).

### Terraform State
The serialized mapping between Terraform configuration (`infra/terraform/environments/lab`) and the `43` real Google Cloud resources provisioned in `your-gcp-project-id`, stored remotely in GCS bucket `gs://giigl-tfstate-123456789012` (`prefix = "giigl/lab"`).

### `ObservationKind` (Telemetry Provenance)
An explicit classification badge (`observed`, `measured`, `derived`, `aggregate`, `unavailable`, `simulated`) attached to every metric in the Go Observer API and React UI so users always know how a value was obtained.
