# System Overview & Infrastructure Topology

This guide explains the complete system architecture of **`gke-intelligent-inference-gateway-lab`**, the exact boundaries between synchronous inference traffic, routing callouts, telemetry collection, and control-plane reconciliation, and the regional Google Cloud infrastructure that hosts the lab.

---

## 1. System Context & Component Architecture

The diagram below distinguishes four relationship types:
1. **Solid thick arrows (`==>`)**: Synchronous HTTP/SSE inference request and response data path.
2. **Solid bi-directional arrows (`<-->`)**: Synchronous Envoy external processing (`ext_proc`) and Service Extension gRPC callouts made by the GKE Gateway during request/response processing.
3. **Dashed arrows (`-.->`)**: Out-of-band telemetry (Prometheus metric scrapes, OTLP trace exports, audit queries, and Cloud Logging).
4. **Dotted arrows (`..->`)**: Kubernetes / GCP control-plane reconciliation.

```mermaid
flowchart TB
    User["Developer / Operator\n(Browser or curl via kubectl port-forward)"]

    subgraph AppLayer["Educational Application & Observer Layer (Namespace: gke-intelligent-inference-gateway-lab)"]
        Web["React Educational UI\n(giigl-web :8080)\nPlayground • Routing • Adapters • Security • Benchmarks"]
        API["Go Observer API\n(giigl-observer-api :8080)\nTask Mapping • Strict Allowlist • Monotonic Timers • Audit Correlator"]
    end

    subgraph GatewayLayer["GKE Inference Gateway Layer (Regional Managed Envoy Proxy Fleet — gke-l7-rilb)"]
        GW["Internal Gateway VIP\n(giigl-inference-gateway — 10.10.0.5:80)\nHTTPRoute: giigl-inference-route"]
        MAExt["GCPTrafficExtension\n(giigl-model-armor-extension)\nCEL: request.path.startsWith('/v1/')"]
        BBRExt["GCPRoutingExtension\n(giigl-body-based-router)"]
    end

    subgraph ExtPods["In-Cluster Gateway Extension Pods"]
        BBR["Body-Based Router Pod\n(bbr:v1.5.0 :9004 gRPC)\nExtracts JSON 'model' -> X-Gateway-Model-Name\nMaps Base Model via ConfigMap/giigl-qwen-adapters"]
        EPP["llm-d Endpoint Picker Pod\n(giigl-qwen-pool-epp — epp:v1.0.0 :9002 gRPC)\nlora-affinity-scorer (w=4) • queue (w=2)\nkv-cache (w=2) • prefix-cache (w=2)"]
    end

    subgraph ServingPool["InferencePool: giigl-qwen-pool (CPU-Only vLLM v0.31.0 on 1x c3-standard-8)"]
        subgraph PodA["vLLM Backend Pod A (giigl-vllm-a — 10.20.0.16:8000)"]
            BaseA["Base Model: Qwen/Qwen2.5-0.5B-Instruct (bf16)"]
            LoRA1A["Static LoRA: xsum-lora (r=4)"]
            LoRA2A["Static LoRA: receipt-extractor (r=16)"]
        end
        subgraph PodB["vLLM Backend Pod B (giigl-vllm-b — 10.20.0.17:8000)"]
            BaseB["Base Model: Qwen/Qwen2.5-0.5B-Instruct (bf16)"]
            LoRA1B["Static LoRA: xsum-lora (r=4)"]
            LoRA2B["Static LoRA: receipt-extractor (r=16)"]
        end
    end

    subgraph ObsStack["In-Cluster Observability Stack"]
        Prom["Prometheus\n(prometheus:v2.54.1 :9090)\n5s Scrape Interval"]
        OTel["OpenTelemetry Collector\n(otel-collector :4317/:4318)"]
        Jaeger["Jaeger All-in-One\n(jaeger:1.62.0 :16686)"]
    end

    subgraph GCPManaged["Google Cloud Regional Managed Services (us-west1)"]
        MASvc["Google Cloud Model Armor API\n(modelarmor.us-west1.rep.googleapis.com)\nTemplate: giigl-llm-safety"]
        CloudLog["Cloud Logging & Cloud Monitoring"]
    end

    %% Synchronous Request Data Path
    User ==>|"1. HTTP / SSE\n(port-forward)"| Web
    Web ==>|"2. POST /api/infer(/stream)"| API
    API ==>|"3. POST /v1/chat/completions\n+ x-giigl-request-id + traceparent"| GW
    GW <-->|"4. RequestBody & 9. ResponseBody\nService Extension Callout"| MAExt
    MAExt <-->|"gRPC SanitizeUserPrompt /\nSanitizeModelResponse"| MASvc
    GW <-->|"5. RequestBody ext_proc"| BBRExt
    BBRExt <-->|"gRPC :9004"| BBR
    GW <-->|"6. InferencePool ext_proc :9002"| EPP
    GW ==>|"7. Routed HTTP Request\n(x-gateway-destination-endpoint)"| PodA
    GW ==>|"7. Routed HTTP Request\n(x-gateway-destination-endpoint)"| PodB

    %% Out-of-Band Telemetry & Audit Queries
    EPP -.->|"500ms HTTP Scrape /metrics\n(vllm:lora_requests_info)"| PodA
    EPP -.->|"500ms HTTP Scrape /metrics\n(vllm:lora_requests_info)"| PodB
    Prom -.->|"5s Scrape :9090 / :8000 / :8080"| EPP
    Prom -.->|"5s Scrape /metrics"| PodA
    Prom -.->|"5s Scrape /metrics"| PodB
    Prom -.->|"5s Scrape /metrics"| API
    API -.->|"OTLP HTTP :4318"| OTel
    EPP -.->|"OTLP gRPC :4317"| OTel
    OTel -.->|"OTLP :4317"| Jaeger
    API -.->|"Per-Request Audit Check\nGET /giigl/audit/requests"| PodA
    API -.->|"Per-Request Audit Check\nGET /giigl/audit/requests"| PodB
    API -.->|"Query Metrics & Traces"| Prom
    API -.->|"Query Traces"| Jaeger
    ServingPool -.->|"Container stdout/stderr"| CloudLog
```

**Figure 1 — System Context and Component Architecture.** The Go Observer API (`giigl-observer-api`) is the in-cluster client of the internal GKE Inference Gateway (`10.10.0.5:80`) for interactive UI and benchmark traffic, while direct OpenAI-compatible callers inside the VPC can also invoke `http://10.10.0.5:80/v1/chat/completions` directly. Prometheus, OpenTelemetry Collector, and Jaeger sit entirely out-of-band of the inference data path.

### Key Abbreviations
- **ALB / RILB**: Application Load Balancer / Regional Internal Load Balancer (`gke-l7-rilb`).
- **BBR**: Body-Based Router (`registry.k8s.io/gateway-api-inference-extension/bbr:v1.5.0`), an Envoy `ext_proc` server that promotes JSON body fields into HTTP headers.
- **EPP**: Endpoint Picker (`ghcr.io/llm-d/llm-d-router-endpoint-picker:v1.0.0`), the `llm-d` pool scheduler that selects a specific model server Pod IP:port.
- **LoRA / PEFT**: Low-Rank Adaptation / Parameter-Efficient Fine-Tuning.
- **REP**: Regional Endpoint (`modelarmor.us-west1.rep.googleapis.com`).
- **SDP / RAI / PI**: Sensitive Data Protection, Responsible AI, and Prompt Injection filters in Google Cloud Model Armor.

---

## 2. Control Plane vs. Data Plane Boundaries

Understanding which component acts during cluster reconciliation versus during an active HTTP request is critical for debugging:

| Layer | Control-Plane Responsibility (Config & Reconciliation) | Synchronous Data-Plane Responsibility (Per Request) | Out-of-Band Telemetry Responsibility |
| :--- | :--- | :--- | :--- |
| **GKE Gateway Controller** | Watches `Gateway`, `HTTPRoute`, `GCPTrafficExtension`, `GCPRoutingExtension`, `InferencePool`, `GCPBackendPolicy`, and `HealthCheckPolicy`; programs regional internal Envoy proxies in `10.10.1.0/24`. | Regional Envoy proxy (`10.10.0.5:80`) terminates HTTP, executes extension chains, matches `HTTPRoute` rules, and forwards to the selected vLLM Pod IP:port. | Emits L7 load balancer logs when enabled on `GCPBackendPolicy`. |
| **Model Armor (`GCPTrafficExtension`)** | Terraform provisions `google_model_armor_template.llm_safety` (`giigl-llm-safety`) and IAM bindings for `service-123456789012@gcp-sa-dep.iam.gserviceaccount.com`. | Envoy pauses on `RequestBody` and `ResponseBody` events (on `/v1/*`) and calls `modelarmor.us-west1.rep.googleapis.com`; blocks with `HTTP 403` on filter match (`failOpen: false`). | Returns structured filter match states when queried or logged. |
| **Body-Based Router (`bbr`)** | Watches `ConfigMap/giigl-qwen-adapters` (`inference.networking.k8s.io/bbr-managed: "true"`) via Kubernetes RBAC to map adapter names to `Qwen/Qwen2.5-0.5B-Instruct`. | Parses JSON `"model"` field over gRPC `ext_proc` (`:9004`) and injects `X-Gateway-Model-Name`, `x-gateway-inference-objective`, and `X-Gateway-Base-Model-Name`. | Exposes gRPC health check on `:9005`. |
| **Endpoint Picker (`epp`)** | Watches `InferencePool/giigl-qwen-pool`, `InferenceObjective`s, and member `Pod`s (`giigl.io/inference-pool: giigl-qwen-pool`); loads `/config/lora-affinity-plugins.yaml`. | Evaluates candidate pods over gRPC `ext_proc` (`:9002`) using `lora-affinity-scorer` (weight `4`) + `queue-scorer` (`2`) + `kv-cache-utilization-scorer` (`2`) + `prefix-cache-scorer` (`2`), returning `x-gateway-destination-endpoint`. | Scrapes vLLM `:8000/metrics` every `500ms`; exports Prometheus metrics on `:9090` and OTLP spans to `otel-collector:4317`. |
| **vLLM CPU Pods (`giigl-vllm-a`, `giigl-vllm-b`)** | Init container `model-and-adapter-bootstrap` downloads pinned Hugging Face snapshots (`Qwen2.5-0.5B-Instruct`, `xsum-lora`, `receipt-extractor`) into `/var/cache/huggingface`. | Executes causal LM prefill and token-by-token SSE decode on Intel Sapphire Rapids CPU (AMX `bfloat16`); `PodHeaderMiddleware` injects `x-giigl-served-by-pod` and `x-giigl-served-by-endpoint`. | Exposes Prometheus `/metrics` (`vllm:lora_requests_info`) and in-memory request audit ring buffer (`GET /giigl/audit/requests`) + `[vllm-request-audit]` stdout logs. |
| **Go Observer API & React UI** | Discovers `Gateway/giigl-inference-gateway` VIP (`10.10.0.5`) via in-cluster Kubernetes API (`internal/k8s/inspector.go`). | Translates UI task selection (`general_chat`, `news_summarization`, `receipt_extraction`) into OpenAI `/v1/chat/completions` calls through `10.10.0.5:80` and measures monotonic `TTFT` / `ITL` / `E2E`. | Correlates response headers, vLLM `/giigl/audit/requests`, EPP logs, Prometheus metrics, and Jaeger traces into `RequestRecord` JSON. |

> [!NOTE]
> **Is the Go Observer API required by GKE Inference Gateway?**
> No. Any OpenAI-compatible client inside the VPC can send `POST http://10.10.0.5:80/v1/chat/completions` directly to the internal Gateway. In this lab, `giigl-observer-api` acts as an **instrumented client and educational observer**: it enforces the application-level task-to-adapter allowlist, measures client-side streaming `TTFT` and `ITL` with monotonic timers, and correlates per-request evidence from vLLM, EPP, Prometheus, and Jaeger for the React UI and benchmark suite.

---

## 3. Regional Google Cloud & GKE Infrastructure Topology

The diagram below shows the concrete Google Cloud network, subnets, firewall boundaries, IAM identities, and storage buckets provisioned by Terraform in project `your-gcp-project-id` (`123456789012`), region `us-west1`, zone `us-west1-a`.

```mermaid
flowchart TB
    subgraph GCS["Google Cloud Global / Multi-Region Storage"]
        TFState["GCS Remote State Bucket\ngs://giigl-tfstate-123456789012\nprefix: giigl/lab (43 resources)"]
    end

    subgraph Region["GCP Region: us-west1 (Oregon)"]
        AR["Artifact Registry\nus-west1-docker.pkg.dev/your-gcp-project-id/giigl-repo\n(observer-api & web images)"]
        MATemplate["Model Armor Regional Service & Template\nmodelarmor.us-west1.rep.googleapis.com\nprojects/your-gcp-project-id/locations/us-west1/templates/giigl-llm-safety"]

        subgraph IAM["IAM Service Accounts & Service Agents"]
            NodeSA["giigl-node-sa@\n(Least-Privilege Node SA)"]
            ObsSA["giigl-observer-sa@\n(Workload Identity -> KSA giigl-observer-api)"]
            DepSA["service-123456789012@gcp-sa-dep.iam.gserviceaccount.com\n(roles/modelarmor.calloutUser + user + container.admin)"]
        end

        subgraph VPC["VPC Network: giigl-vpc (REGIONAL Routing)"]
            RouterNAT["Cloud Router (giigl-router) + Cloud NAT (giigl-nat)\nNATs only giigl-nodes-subnet (10.10.0.0/24) for outbound image/HF pulls"]

            subgraph ProxySubnet["Subnet: giigl-proxy-only (10.10.1.0/24)\npurpose: REGIONAL_MANAGED_PROXY, role: ACTIVE"]
                EnvoyFleet["Google-Managed Regional Envoy Proxy Fleet\n(Backs GatewayClass: gke-l7-rilb)"]
            end

            subgraph NodesSubnet["Subnet: giigl-nodes-subnet (10.10.0.0/24)\nSecondary Ranges: pods (10.20.0.0/16), services (10.30.0.0/20)"]
                GWVIP["Internal Forwarding Rule VIP\n10.10.0.5:80 (Gateway: giigl-inference-gateway)"]

                subgraph Zone["Zone: us-west1-a — GKE Standard Cluster: giigl-cluster (v1.36.4-gke.2046003)"]
                    subgraph Node["Node Pool: giigl-cpu-pool — 1x c3-standard-8 (10.10.0.4)\n8 vCPU (Intel Sapphire Rapids AMX BF16), 32 GiB RAM, 100 GiB pd-balanced, 0 GPUs/TPUs"]
                        Pods["9 Running Pods (10.20.0.13 – 10.20.0.22)\n• giigl-vllm-a (10.20.0.16:8000)\n• giigl-vllm-b (10.20.0.17:8000)\n• giigl-qwen-pool-epp (10.20.0.18:9002/:9090)\n• giigl-body-based-router (10.20.0.19:9004)\n• giigl-observer-api (10.20.0.22:8080)\n• giigl-web (10.20.0.21:8080)\n• prometheus / otel-collector / jaeger"]
                        HFCache["Node hostPath Cache (/var/cache/huggingface)\nflock-synchronized model & LoRA weights"]
                    end
                end
            end
        end
    end

    GWVIP --> EnvoyFleet
    EnvoyFleet <-->|"Firewall: giigl-allow-gateway-hc\n(10.10.1.0/24, 130.211.0.0/22, 35.191.0.0/16\n-> ports 8000, 9002-9005)"| Pods
    EnvoyFleet <-->|"Service Extensions Callout"| DepSA
    DepSA --> MATemplate
    Node --> NodeSA
    NodeSA --> AR
    Pods -.->|"Workload Identity"| ObsSA
    Node --> RouterNAT
```

**Figure 2 — Regional GCP and GKE Infrastructure Topology (`us-west1` / `us-west1-a`).** Notice how the internal Gateway VIP (`10.10.0.5:80`) is allocated from `giigl-nodes-subnet` (`10.10.0.0/24`), while the managed Envoy proxies that execute `GCPTrafficExtension`, `GCPRoutingExtension`, and `InferencePool` `ext_proc` callouts run in the dedicated `REGIONAL_MANAGED_PROXY` subnet (`10.10.1.0/24`).

---

## 4. Terraform vs. Kubernetes Ownership Boundary

A clean platform architecture separates cloud-layer infrastructure (provisioned by Terraform) from in-cluster Kubernetes workloads and routing policies (applied via `kubectl` in `scripts/deploy.sh`):

| Ownership Layer | Managed By | Exact Resources Owned |
| :--- | :--- | :--- |
| **Bootstrap State** | `infra/terraform/bootstrap` | GCS bucket `gs://giigl-tfstate-123456789012` (versioning enabled, uniform bucket-level access, public access prevention enforced). |
| **Cloud Infrastructure (`43` resources)** | `infra/terraform/environments/lab` (`modules/network`, `iam`, `gke`, `artifact-registry`, `model-armor`, `observability`) | 11 enabled GCP APIs (`modelarmor`, `networkservices`, `container`, etc.); `giigl-vpc`, `giigl-nodes-subnet` (`10.10.0.0/24` + `pods` `10.20.0.0/16` + `services` `10.30.0.0/20`), `giigl-proxy-only` (`10.10.1.0/24`), `giigl-router`, `giigl-nat`, 2 firewall rules (`giigl-allow-internal`, `giigl-allow-gateway-hc`); `giigl-node-sa`, `giigl-observer-sa`, Workload Identity binding, and `gcp-sa-dep` Model Armor IAM roles; GKE cluster `giigl-cluster` and CPU node pool `giigl-cpu-pool` (`1x c3-standard-8`); Artifact Registry `giigl-repo`; Model Armor template `giigl-llm-safety`; 2 log-based metrics. |
| **Kubernetes CRDs & Workloads (`47` resources across `19` files)** | `scripts/deploy.sh` (`deploy/`) | Namespace `gke-intelligent-inference-gateway-lab`; Gateway API Inference Extension CRDs (`v1.5.0`); `prometheus`, `otel-collector`, `jaeger`, and `NetworkPolicy`s; `ConfigMap/giigl-qwen-adapters`, `giigl-vllm-a`, `giigl-vllm-b`, `giigl-vllm-headless`; `InferencePool/giigl-qwen-pool`, `giigl-qwen-pool-epp`, `InferenceObjective`s, `GCPBackendPolicy`, `HealthCheckPolicy`; `Gateway/giigl-inference-gateway`, `giigl-body-based-router`, `GCPRoutingExtension`, `GCPTrafficExtension`, `HTTPRoute/giigl-inference-route`; `giigl-observer-api` and `giigl-web`. |

---

## Next Steps

- Trace a single inference request step-by-step in [End-to-End Request Lifecycle](request-lifecycle.md).
- Inspect these live resources on the cluster in [Tutorial 01: Explore the Architecture](../tutorials/01-explore-the-architecture.md).
