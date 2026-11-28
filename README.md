<div align="center">

# `gke-intelligent-inference-gateway-lab`

**Secure, LoRA-Aware Intelligent LLM Routing on GKE with Gateway API Body-Based Routing, Google Cloud Model Armor, `llm-d` EPP & CPU `vLLM`**

[![GKE Standard](https://img.shields.io/badge/GKE_Standard-1.36.4--gke.2046003_(CPU--Only)-326CE5?logo=kubernetes&logoColor=white)](https://cloud.google.com/kubernetes-engine)
[![Gateway API & BBR](https://img.shields.io/badge/Gateway_API-Body--Based_Router_(bbr_v1.5.0)-0EA5E9?logo=kubernetes&logoColor=white)](./docs/architecture/body-based-routing.md)
[![Model Armor](https://img.shields.io/badge/Google_Cloud-Model_Armor_(GCPTrafficExtension)-4285F4?logo=googlecloud&logoColor=white)](./docs/architecture/security-and-model-armor.md)
[![llm-d EPP](https://img.shields.io/badge/llm--d_EPP-v1.0.0_(lora--affinity--scorer)-10B981)](./docs/architecture/lora-aware-routing.md)
[![vLLM CPU Multi-LoRA](https://img.shields.io/badge/vLLM_CPU-v0.31.0_(Multi--LoRA)-06B6D4)](./docs/lora-routing.md)
[![Go Backend](https://img.shields.io/badge/Backend-Go_1.24%2B-00ADD8?logo=go&logoColor=white)](./apps/api)
[![React Frontend](https://img.shields.io/badge/Frontend-React_19_%2B_TypeScript-61DAFB?logo=react&logoColor=black)](./apps/web)
[![Observability](https://img.shields.io/badge/Telemetry-OpenTelemetry_%2B_Jaeger_%2B_Prometheus-E6522C?logo=prometheus&logoColor=white)](./docs/architecture/observability.md)
[![Terraform](https://img.shields.io/badge/IaC-Terraform_(GKE_%2B_Model_Armor)-7B42BC?logo=terraform&logoColor=white)](./infra/terraform)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](./LICENSE)

[**Purpose & Learning**](#1-project-purpose--target-audience) •
[**Architecture**](#2-system-architecture-overview) •
[**Tech Stack**](#3-key-capabilities--technology-stack) •
[**Boundaries**](#4-architectural-boundaries--what-this-lab-does-not-prove) •
[**Quickstart**](#5-quickstart--local-access-guide) •
[**Cost & Security**](#6-cost--security-guardrails) •
[**Docs & Evidence**](#7-documentation-map--live-evidence-bundles)

</div>

---

An educational reference architecture and live Google Kubernetes Engine (GKE) lab demonstrating **secure, LoRA-aware intelligent routing of OpenAI-compatible LLM inference requests on CPU-only infrastructure (`<= \$500/month`)**.

---

## 1. Project Purpose & Target Audience

This project is built for **platform engineers, Kubernetes administrators, AI infrastructure engineers, and SREs** who want to understand how modern LLM gateways operate beyond simple round-robin load balancing.

### What You Will Learn
- **Gateway API & Body-Based Routing (`bbr`)**: How to route OpenAI `POST /v1/chat/completions` traffic when the target model or LoRA adapter identifier (`"model": "xsum-lora"`) lives inside the JSON request body rather than the URL path or headers.
- **Edge AI Safety (`Google Cloud Model Armor`)**: How `GCPTrafficExtension` inspects both incoming prompts (`RequestBody`, blocking threats *before* model execution) and generated completions (`ResponseBody`, blocking unsafe outputs *after* model execution), and how to prove backend non-invocation per request ID.
- **In-Pool Endpoint Scheduling (`InferencePool` + `llm-d` EPP)**: How Gateway model/pool selection differs from in-pool replica scheduling, and how `lora-affinity-scorer` uses `vllm:lora_requests_info` to score candidate pods (`1.0`, `0.8`, `0.6`, `0.0`).
- **Static Multi-LoRA Serving on CPU (`vLLM v0.31.0`)**: How two CPU-only vLLM pods serve a shared `Qwen/Qwen2.5-0.5B-Instruct` base model (`942.3 MiB`) alongside pinned task-specific PEFT LoRA adapters (`xsum-lora` `2.09 MiB` and `receipt-extractor` `33.6 MiB`) with dynamic runtime adapter loading disabled.
- **Provenance-Labeled Observability & Benchmarking**: How to correlate requests across Prometheus, OpenTelemetry/Jaeger, EPP decision logs, and vLLM audit logs, and how to interpret LLM streaming latency metrics (`TTFT`, `ITL`, `E2E`, `p50`, `p95`) honestly.

---

## 2. System Architecture Overview

```mermaid
flowchart LR
    User["User / Browser\n(kubectl port-forward)"] ==> Web["React Educational UI\n(giigl-web)"]
    Web ==> API["Go Observer API\n(giigl-observer-api)"]
    API ==>|"POST /v1/chat/completions\n+ x-giigl-request-id + traceparent"| GW["Internal GKE Gateway\n(gke-l7-rilb — 10.10.0.5:80)"]

    subgraph Extensions["GKE Gateway Extensions"]
        MA["GCPTrafficExtension\nModel Armor (us-west1 REP)\nTemplate: giigl-llm-safety"]
        BBR["GCPRoutingExtension\nBody-Based Router (bbr:v1.5.0 :9004)\nSets X-Gateway-Model-Name"]
    end

    GW <-->|"1. RequestBody &\n6. ResponseBody Scan"| MA
    GW <-->|"2. JSON model -> Header"| BBR
    GW <-->|"3. InferencePool ext_proc :9002\n(giigl-qwen-pool)"| EPP["llm-d Endpoint Picker\n(epp:v1.0.0)\nlora-affinity-scorer (w=4)"]
    EPP -.->|"500ms /metrics scrape\nvllm:lora_requests_info"| PodA["vLLM CPU Pod A (:8000)\nQwen2.5-0.5B + 2 LoRAs"]
    EPP -.->|"500ms /metrics scrape\nvllm:lora_requests_info"| PodB["vLLM CPU Pod B (:8000)\nQwen2.5-0.5B + 2 LoRAs"]
    GW ==>|"4. Routed to Selected Pod"| PodA
    GW ==>|"4. Routed to Selected Pod"| PodB

    subgraph Obs["Out-of-Band Observability"]
        Prom["Prometheus (:9090)"]
        OTel["OTel Collector -> Jaeger (:16686)"]
    end

    Prom -.->|"5s Scrape"| EPP & PodA & PodB & API
    API & EPP -.->|"OTLP Spans"| OTel
```

**Figure 1 — High-Level System Architecture.** Solid thick arrows (`==>`) represent the synchronous HTTP/SSE inference path; bi-directional arrows (`<-->`) represent synchronous Gateway extension callouts; dashed arrows (`-.->`) represent out-of-band metric scrapes and trace exports. For the full component and regional VPC topology diagrams, see [System Overview & Infrastructure Topology](docs/architecture/system-overview.md).

---

## 3. Key Capabilities & Technology Stack

| Layer | Component | Verified Version / Digest | Responsibility |
| :--- | :--- | :--- | :--- |
| **Cloud & Cluster** | GKE Standard (`giigl-cluster`) | `1.36.4-gke.2046003` (`us-west1-a`) | `1x c3-standard-8` (`8 vCPU`, `32 GiB RAM`, Intel Sapphire Rapids AMX BF16, `0` GPUs/TPUs) provisioned via Terraform (`hashicorp/google ~> 7.25.0`). |
| **L7 Gateway** | GKE Inference Gateway (`giigl-inference-gateway`) | `gatewayClassName: gke-l7-rilb` (`10.10.0.5:80`) | Regional Internal Application Load Balancer backed by Google-managed Envoy proxies in `10.10.1.0/24`. |
| **Edge AI Safety** | Google Cloud Model Armor + `GCPTrafficExtension` | `modelarmor.us-west1.rep.googleapis.com` (`giigl-llm-safety`) | Synchronous `RequestBody` and `ResponseBody` inspection (`failOpen: false`) for PI/Jailbreak, RAI, SDP, and Malicious URIs. |
| **Body-Based Router** | GKE Body-Based Router (`bbr`) + `GCPRoutingExtension` | `registry.k8s.io/gateway-api-inference-extension/bbr:v1.5.0@sha256:7b7fc873...` | Extracts JSON `"model"` into `X-Gateway-Model-Name` and maps base model via `ConfigMap/giigl-qwen-adapters`. |
| **In-Pool Scheduler** | `InferencePool` + `llm-d` Endpoint Picker (`epp`) | `ghcr.io/llm-d/llm-d-router-endpoint-picker:v1.0.0@sha256:024188e9...` | Scrapes vLLM `/metrics` every `500ms`; evaluates `lora-affinity-scorer` (weight `4`), `queue-scorer` (`2`), `kv-cache-utilization-scorer` (`2`), and `prefix-cache-scorer` (`2`). |
| **Model Serving** | 2x CPU vLLM Pods (`giigl-vllm-a`, `giigl-vllm-b`) | `docker.io/vllm/vllm-openai-cpu:v0.31.0@sha256:80242483...` | Serves `Qwen/Qwen2.5-0.5B-Instruct` (`7ae55760...`) + static LoRAs `xsum-lora` ($r=4$, `ad6fae3a...`) and `receipt-extractor` ($r=16$, `804fa331...`). |
| **Observer & UI** | Go Observer API + React/Vite Educational UI | Go `1.24+` / React `19` + TypeScript | Task-to-adapter allowlist enforcement, monotonic SSE `TTFT`/`ITL` timers, per-request backend audit verification, and provenance-labeled UI. |
| **Observability** | Prometheus, OTel Collector, Jaeger | `v2.54.1` / `0.111.0` / `1.62.0` | `5s` Prometheus scraping (`4/4` targets `up`) and W3C `traceparent` distributed tracing (`giigl-observer-api` $\to$ `giigl-epp`). |

---

## 4. Architectural Boundaries & What This Lab Does Not Prove

1. **Observed Path-to-Path Model Armor Latency Comparison (`+131.84 ms` p50 E2E, `+74.13 ms` p95 E2E)**:
   - The benchmark suite compares the protected route (`/v1/chat/completions`, `HTTPRoute` Rule 1 + `GCPTrafficExtension`) against the uninspected benchmark route (`/benchmark-no-armor/v1/chat/completions`, `HTTPRoute` Rule 2 with an Envoy `URLRewrite` filter and a separate Gateway `BackendService`).
   - Because the two paths differ in Envoy request/response buffering, `HTTPRoute` rule predicates, and sequential multi-pod routing splits (`13/7` vs. `6/14`), the measured deltas (`+143.25 ms` p50 TTFT, `+131.84 ms` p50 E2E, `+74.13 ms` p95 E2E) represent an **observed path-to-path latency comparison**, not isolated Model Armor RPC latency alone. See [Benchmark Methodology](docs/benchmark-methodology.md).
2. **Active-Request LoRA Scoring vs. Internal CPU RAM Residency**:
   - `vllm:lora_requests_info` reports the adapters of **currently executing (`running_lora_adapters`) and queued (`waiting_lora_adapters`) in-flight requests**, reverting to `""` when a Pod is idle.
   - Live metrics and EPP `--v=4` logs prove **real `lora-affinity-scorer` calculations (`1.0`, `0.8`, `0.0`)**, whereas internal CPU RAM weight residency between idle requests is a configured property (`--max-cpu-loras=2` with static `--lora-modules`) rather than an independently exported Prometheus counter. See [LoRA-Aware Routing](docs/architecture/lora-aware-routing.md).
3. **CPU-Only Single-Node Sizing vs. GPU Production Capacity**:
   - Both vLLM replicas share a single `c3-standard-8` (`8 vCPU`) CPU node to keep estimated cost under `\$500/month`. Latency and concurrency metrics reflect shared-CPU thread contention, not GPU throughput.

---

## 5. Quickstart & Local Access Guide

### Access the Running Lab Locally (Non-Destructive)
Because `Gateway/giigl-inference-gateway` uses `gke-l7-rilb` (`10.10.0.5:80`) and all Kubernetes Services are `ClusterIP`, no unauthenticated public endpoint is exposed to the internet. Connect via `kubectl port-forward`:

```bash
# Forward the Go Observer API (http://127.0.0.1:18080)
kubectl -n gke-intelligent-inference-gateway-lab port-forward svc/giigl-observer-api 18080:8080 &

# Forward the React Educational UI (http://127.0.0.1:8080 or 15173:8080)
kubectl -n gke-intelligent-inference-gateway-lab port-forward svc/giigl-web 8080:8080 &
```

### Run Local Static & Unit Quality Gates (Offline)
```bash
make fmt        # Format Terraform and Go code
make validate   # Validate 47 K8s manifests, Terraform roots, Go vet, and TypeScript
make test       # Run Go unit/simulator tests (-race) and Vitest UI tests
```

> [!CAUTION]
> **Preserve the Running Lab Environment:** Do **not** run `terraform destroy` or delete cluster resources. For full provisioning and deployment details (for future rebuilds only), see the [Deployment & Operations Runbook](docs/deployment.md).

---

## 6. Cost & Security Guardrails

- **Estimated Monthly Cost**: **`\$330.52/month` net** (`\$403.52/month` gross before GKE zonal free tier credit), calculated from `us-west1` on-demand list prices (`730 hours/month`) in [Cost Model & Guardrail Verification](docs/cost-model.md). *(Note: This is an engineering cost estimate, not actual Cloud Billing invoice data.)*
- **Zero Accelerators**: `0` GPUs and `0` TPUs (`c3-standard-8` CPU-only).
- **Zero Public Inference Exposure**: Internal VPC Gateway (`10.10.0.5:80`), static allowlisted `--lora-modules`, and SHA-256 prompt hashing in saved logs (`prompt_hash` + `prompt_length` only).

---

## 7. Documentation Map & Live Evidence Bundles

Start with the [**Documentation Index (`docs/README.md`)**](docs/README.md) or follow the [**Progressive Learning Path (`docs/learning-path.md`)**](docs/learning-path.md):

| Category | Guides & References |
| :--- | :--- |
| **Learning Path & Glossary** | [Progressive Learning Path](docs/learning-path.md) • [Contextual Glossary](docs/glossary.md) |
| **Architecture Deep Dives** | [Architecture Summary](docs/architecture.md) • [System Overview & Topology](docs/architecture/system-overview.md) • [End-to-End Request Lifecycle](docs/architecture/request-lifecycle.md) • [Security & Model Armor](docs/architecture/security-and-model-armor.md) • [Gateway API & Body-Based Routing](docs/architecture/body-based-routing.md) • [LoRA-Aware EPP Routing & CPU vLLM](docs/architecture/lora-aware-routing.md) • [Observability & Provenance](docs/architecture/observability.md) |
| **Hands-On Tutorials** | [01: Explore Architecture](docs/tutorials/01-explore-the-architecture.md) • [02: Run Base Model Inference](docs/tutorials/02-run-base-model-inference.md) • [03: Run LoRA Inference](docs/tutorials/03-run-lora-inference.md) • [04: Explore Model Armor](docs/tutorials/04-explore-model-armor.md) • [05: Observe EPP & vLLM](docs/tutorials/05-observe-epp-and-vllm.md) • [06: Run & Interpret Benchmarks](docs/tutorials/06-run-and-interpret-benchmarks.md) |
| **Reference & Operations** | [Benchmark Methodology](docs/benchmark-methodology.md) • [Model Armor Reference](docs/model-armor.md) • [LoRA Inventory](docs/lora-routing.md) • [Compatibility Matrix](docs/compatibility-matrix.md) • [Feasibility Study](docs/feasibility.md) • [Cost Model](docs/cost-model.md) • [Deployment Runbook](docs/deployment.md) • [Troubleshooting Guide](docs/troubleshooting.md) |
| **Architecture Decisions** | [ADR-001: Region Selection (`us-west1`)](docs/decisions/001-region-selection.md) • [ADR-002: Internal Gateway (`gke-l7-rilb`)](docs/decisions/002-internal-gateway-security.md) • [ADR-003: CPU LoRA Affinity](docs/decisions/003-cpu-lora-affinity-configuration.md) • [ADR-004: Benchmark & Telemetry Boundaries](docs/decisions/004-benchmark-equivalence-and-telemetry-boundaries.md) |
| **Audited Live Evidence** | [Final Evidence Audit Report (`audit-20261027-200430`)](artifacts/test-results/audit-20261027-200430/FINAL_AUDIT_REPORT.md) • [Recalculated Benchmark Summary](artifacts/test-results/audit-20261027-200430/03-regenerated-benchmark-summary.md) • [Live Verification Bundle (`20261027-190600`)](artifacts/test-results/20261027-190600/summary.json) • [Raw Benchmark JSON/CSV (`bench-20261027-190600`)](artifacts/benchmarks/bench-20261027-190600/summary.md) |

---

## 8. License

Released under the [MIT License](./LICENSE).
