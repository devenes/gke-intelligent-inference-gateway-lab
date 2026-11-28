# System Architecture — GKE Intelligent Inference Gateway Lab

## 1. Architectural Purpose & Separation of Concerns

`gke-intelligent-inference-gateway-lab` demonstrates secure, LoRA-aware intelligent routing of LLM inference requests on Google Kubernetes Engine (GKE) Standard using CPU-only nodes (`c3-standard-8` with Intel Sapphire Rapids AMX BF16).

A foundational principle of this lab is **strict separation of responsibilities across five distinct layers**:

1. **Task-to-Adapter Mapping (Application / Go Observer API Layer)**:
   - Maps a user's selected task (`general_chat`, `news_summarization`, or `receipt_extraction`) or explicit model selection to an allowlisted model/adapter identifier (`Qwen/Qwen2.5-0.5B-Instruct`, `xsum-lora`, or `receipt-extractor`).
   - Rejects unapproved or unknown adapter names at the API boundary (while also supporting a controlled raw-gateway test mode to prove that the Gateway/vLLM stack itself rejects unknown adapters with HTTP 404).
   - **Important**: Semantic task selection is an application concern, **not** an Endpoint Picker (EPP) responsibility.

2. **Request & Response Safety Policy Enforcement (Google Cloud Model Armor via `GCPTrafficExtension`)**:
   - The GKE Regional Internal Application Load Balancer (`gke-l7-rilb`) invokes Google Cloud Model Armor (`modelarmor.us-west1.rep.googleapis.com`) synchronously on both `RequestBody` and `ResponseBody` events (`failOpen: false`) using template `projects/your-gcp-project-id/locations/us-west1/templates/giigl-llm-safety`.
   - Prompts violating Prompt Injection / Jailbreak, Responsible AI (RAI), Sensitive Data Protection (SDP), or Malicious URI policies are blocked at the Gateway **before** reaching any vLLM Pod.

3. **Gateway Body-Based Pool Routing (`GCPRoutingExtension` + `HTTPRoute`)**:
   - The GKE Body-Based Router (`bbr:v1.5.0`) inspects the OpenAI JSON request body, extracts `"model"` into the `X-Gateway-Model-Name` HTTP header, and resolves adapter-to-base-model relationships via the `inference.networking.k8s.io/bbr-managed: "true"` ConfigMap (`X-Gateway-Base-Model-Name: Qwen/Qwen2.5-0.5B-Instruct`).
   - `HTTPRoute/giigl-inference-route` matches `X-Gateway-Model-Name` and routes traffic to `InferencePool/giigl-qwen-pool`.

4. **In-Pool Endpoint Selection (`llm-d` Endpoint Picker `epp:v1.0.0`)**:
   - The GKE Load Balancer calls `Service/giigl-qwen-pool-epp:9002` over gRPC `ext_proc`.
   - EPP scrapes Prometheus `/metrics` (`vllm:lora_requests_info`, `vllm:num_requests_waiting`, `vllm:num_requests_running`, `vllm:kv_cache_usage_perc`) from candidate vLLM Pods (`giigl-vllm-a` and `giigl-vllm-b`) every 500ms.
   - EPP evaluates `EndpointPickerConfig` (`apiVersion: llm-d.ai/v1`) using:
     - `lora-affinity-scorer` (weight `4`)
     - `queue-scorer` (weight `2`)
     - `kv-cache-utilization-scorer` (weight `2`)
     - `prefix-cache-scorer` (weight `2`)
   - EPP selects the winning vLLM Pod IP:port and injects `x-gateway-destination-endpoint`.

5. **Multi-LoRA Inference Execution (CPU-Only vLLM `v0.31.0`)**:
   - Two independent vLLM CPU Pods (`giigl-vllm-a` and `giigl-vllm-b`) serve `Qwen/Qwen2.5-0.5B-Instruct` (`7ae557604adf67be50417f59c2c2f167def9a775`) along with two statically registered PEFT LoRA adapters:
     - `xsum-lora` (`MarkFirst/qwen2.5-0.5b-instruct-xsum-lora-r4` @ `ad6fae3a05b54585de622291dda3eea45ed0c543`, `r=4`)
     - `receipt-extractor` (`avatar63/qwen-receipt-extractor` @ `804fa33114143abac0df50c9ec140ce5ce628318`, `r=16`)
   - An ASGI middleware (`pod_header_middleware.PodHeaderMiddleware`) attaches `x-giigl-served-by-pod` and `x-giigl-served-by-endpoint` to every HTTP response so the Observer API records `Observed` Pod provenance without guesswork.

---

## 2. End-to-End Request Topology

```mermaid
flowchart TB
    subgraph Dev["Developer Workstation (kubectl port-forward)"]
        UI["React + TypeScript Educational UI<br/>(Playground, Routing Explorer, Adapters, Security, Experiments)"]
    end

    subgraph GKE["GKE Standard Cluster (us-west1-a, 1x c3-standard-8, Namespace: gke-intelligent-inference-gateway-lab)"]
        API["Go Observer API<br/>(Task Mapping, Allowlist, SSE, Telemetry Correlation)"]

        subgraph GWLayer["GKE Inference Gateway Layer (gke-l7-rilb Internal ALB)"]
            GW["Gateway: giigl-inference-gateway<br/>(Internal VPC IP)"]
            BBR["GCPRoutingExtension<br/>Body-Based Router (bbr:v1.5.0 :9004)<br/>Sets X-Gateway-Model-Name & Base-Model"]
            MA["GCPTrafficExtension<br/>Model Armor Callout (failOpen: false)<br/>Req + Resp Inspection"]
            ROUTE["HTTPRoute: giigl-inference-route<br/>(/v1 Protected & /benchmark-no-armor/v1 Comparison)"]
        end

        subgraph PoolLayer["InferencePool & llm-d Scheduling Layer"]
            POOL["InferencePool: giigl-qwen-pool"]
            EPP["llm-d Endpoint Picker (epp:v1.0.0 :9002)<br/>EndpointPickerConfig (llm-d.ai/v1)<br/>lora-affinity-scorer + queue + kv-cache + prefix-cache"]
        end

        subgraph ServingLayer["CPU-Only vLLM Serving Layer (vllm-openai-cpu:v0.31.0)"]
            PODA["Deployment/Pod: giigl-vllm-a<br/>Base: Qwen2.5-0.5B-Instruct<br/>LoRAs: xsum-lora (r=4), receipt-extractor (r=16)"]
            PODB["Deployment/Pod: giigl-vllm-b<br/>Base: Qwen2.5-0.5B-Instruct<br/>LoRAs: xsum-lora (r=4), receipt-extractor (r=16)"]
        end

        subgraph ObsLayer["In-Cluster Observability"]
            PROM["Prometheus (:9090)"]
            OTEL["OpenTelemetry Collector (:4317/:4318)"]
            JAEGER["Jaeger (:16686)"]
        end
    end

    subgraph GCP["Google Cloud Managed Services (us-west1)"]
        MASVC["Model Armor Regional API<br/>modelarmor.us-west1.rep.googleapis.com<br/>Template: giigl-llm-safety"]
        CMON["Cloud Logging & Cloud Monitoring"]
    end

    UI -->|"HTTP / SSE"| API
    API -->|"POST /v1/chat/completions<br/>+ W3C traceparent"| GW
    GW <-->|"1. RequestBody Inspection"| MA
    MA <-->|"Regional REP Callout"| MASVC
    GW <-->|"2. Extract JSON model -> Header"| BBR
    GW -->|"3. Match X-Gateway-Model-Name"| ROUTE
    ROUTE --> POOL
    POOL <-->|"4. ext_proc Pick Endpoint (:9002)"| EPP
    EPP -.->|"500ms /metrics scrape<br/>(vllm:lora_requests_info)"| PODA
    EPP -.->|"500ms /metrics scrape<br/>(vllm:lora_requests_info)"| PODB
    POOL -->|"5. Route to Chosen Pod (:8000)"| PODA
    POOL -->|"5. Route to Chosen Pod (:8000)"| PODB
    PODA -->|"6. ResponseBody Inspection"| MA
    PODB -->|"6. ResponseBody Inspection"| MA
    PROM -.->|"Scrape"| EPP
    PROM -.->|"Scrape"| PODA
    PROM -.->|"Scrape"| PODB
    API -.->|"Query Metrics, Logs & Traces"| PROM
    API -.->|"Query Traces"| JAEGER
    EPP -.->|"OTLP Traces"| OTEL
    API -.->|"OTLP Traces"| OTEL
    OTEL --> JAEGER
    GKE -.->|"Logs & Metrics"| CMON
```

---

## 3. Telemetry Provenance Model

Every metric displayed in the UI or exported in benchmark reports carries an explicit provenance classification (`ObservationKind`):

- **`observed`**: Directly observed from an upstream HTTP response header (`x-giigl-served-by-pod`, `x-giigl-served-by-endpoint`), Kubernetes CR status, EPP structured decision log, or Model Armor HTTP response/log outcome.
- **`measured`**: Directly timed by the Go Observer API using monotonic clocks (`UpstreamHeadersMs`, `TTFTMs` on first non-empty token delta, per-token `ITL`, `TotalDurationMs`).
- **`derived`**: Calculated deterministically from `measured` values (`MeanITLMs`, `P95ITLMs`, `DecodeTokensPerSec`, `EndToEndTokensPerSec`).
- **`aggregate`**: Scraped from a Prometheus counter or gauge (`vllm:lora_requests_info`, `vllm:num_requests_running`, `vllm:kv_cache_usage_perc`, EPP scheduler counters); never misrepresented as a per-request measurement.
- **`unavailable`**: Explicitly marked when a signal is not emitted by the active stack (never replaced with `0` or simulated values in live mode).
- **`simulated`**: Used exclusively when `OBSERVER_MOCK_MODE=true` is explicitly enabled for offline local unit/E2E testing.

---

## 4. Architecture Deep-Dive Guides (`docs/architecture/`)

For detailed diagrams, sequence flows, and code/manifest walkthroughs of each subsystem, see:
1. [System Overview & Regional GCP/GKE Infrastructure Topology](architecture/system-overview.md)
2. [End-to-End Inference Request Lifecycle](architecture/request-lifecycle.md)
3. [Security Architecture & Google Cloud Model Armor](architecture/security-and-model-armor.md)
4. [Kubernetes Gateway API & Body-Based Routing (`bbr`)](architecture/body-based-routing.md)
5. [Model Selection vs. LoRA-Aware EPP Routing & CPU vLLM Serving](architecture/lora-aware-routing.md)
6. [Observability & Telemetry Provenance Architecture](architecture/observability.md)
