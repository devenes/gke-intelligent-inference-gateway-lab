# Documentation Index — GKE Intelligent Inference Gateway Lab

Welcome to the documentation for **`gke-intelligent-inference-gateway-lab`** — an educational reference implementation demonstrating how to build, secure, route, observe, and benchmark an OpenAI-compatible multi-LoRA inference platform on **Google Kubernetes Engine (GKE Standard, CPU-only)** using **GKE Inference Gateway (`gke-l7-rilb`)**, **Google Cloud Model Armor**, **GKE Body-Based Router (`bbr`)**, **`llm-d` Endpoint Picker (`epp`)**, and **vLLM (`v0.31.0`)**.

---

## 1. Suggested Reading Order by Experience Level

```mermaid
flowchart LR
    Start["Start Here:\nRoot README.md"] --> LP["Learning Path\ndocs/learning-path.md"]
    LP --> Beg["1. Beginner:\nSystem Overview &\nTutorials 01–02"]
    Beg --> Int["2. Intermediate:\nBody-Based & LoRA Routing,\nModel Armor, Tutorials 03–04"]
    Int --> Adv["3. Advanced:\nEPP Scoring, Observability,\nBenchmarks, Tutorials 05–06"]
    Adv --> Ops["4. Operations & Audit:\nDeployment, Troubleshooting,\nCost Model, ADRs & Audit Report"]
```

### Track A — Beginner: Understand the Big Picture & Run Your First Request
1. [Root README](../README.md) — High-level overview, quickstart commands, and technology stack.
2. [Progressive Learning Path](learning-path.md) — Structured curriculum from Kubernetes basics to LLM inference routing.
3. [Glossary of Terms](glossary.md) — Contextual definitions for Gateway API, BBR, `InferencePool`, EPP, LoRA, TTFT, ITL, and Model Armor.
4. [System Overview & Infrastructure Topology](architecture/system-overview.md) — Why each component exists, control plane vs. data plane, and regional GCP/GKE boundaries.
5. [Tutorial 01: Explore the Architecture](tutorials/01-explore-the-architecture.md) — Inspect the live Kubernetes and Gateway API resources safely.
6. [Tutorial 02: Run Base Model Inference](tutorials/02-run-base-model-inference.md) — Send an OpenAI-compatible request to `Qwen/Qwen2.5-0.5B-Instruct` and verify backend execution.

### Track B — Intermediate: Model Selection, LoRA Serving, and Edge Security
1. [End-to-End Request Lifecycle](architecture/request-lifecycle.md) — Step-by-step sequence diagram showing allowed requests, early input blocks, and post-generation response blocks.
2. [Gateway API & Body-Based Routing](architecture/body-based-routing.md) — Why L7 HTTP proxies need `GCPRoutingExtension` (`bbr`) to route OpenAI JSON `"model"` payloads.
3. [Tutorial 03: Run LoRA Inference](tutorials/03-run-lora-inference.md) — Test `xsum-lora` (`r=4`) and `receipt-extractor` (`r=16`), and verify how unapproved adapters are rejected at both the API and Gateway/vLLM layers.
4. [Security & Google Cloud Model Armor](architecture/security-and-model-armor.md) — Deep dive into `GCPTrafficExtension`, `RequestBody` vs. `ResponseBody` inspection, and per-request-ID backend non-invocation proof.
5. [Tutorial 04: Explore Model Armor](tutorials/04-explore-model-armor.md) — Execute deterministic synthetic security scenarios (Prompt Injection, SDP PII, Malicious URI input & output).

### Track C — Advanced: In-Pool Scheduling, Telemetry Provenance, and Benchmarking
1. [LoRA-Aware Routing & `llm-d` Endpoint Picker](architecture/lora-aware-routing.md) — How `InferencePool` delegates pod selection to EPP (`lora-affinity-scorer` tiers `1.0`, `0.8`, `0.6`, `0.0`) and what `vllm:lora_requests_info` does (and does not) prove about CPU RAM residency.
2. [Observability & Provenance Architecture](architecture/observability.md) — Prometheus scraping, OpenTelemetry/Jaeger distributed tracing, ASGI request auditing, and `ObservationKind` provenance labels.
3. [Tutorial 05: Observe EPP and vLLM](tutorials/05-observe-epp-and-vllm.md) — Correlate `x-giigl-request-id` and W3C `traceparent` across Prometheus, EPP `--v=4` logs, vLLM `/giigl/audit/requests`, and Jaeger.
4. [Benchmark Methodology & Interpretation](benchmark-methodology.md) — Statistical design, nearest-rank `p50`/`p95` math, path-to-path Model Armor comparison boundaries, and audited results from `bench-20261027-190600`.
5. [Tutorial 06: Run and Interpret Benchmarks](tutorials/06-run-and-interpret-benchmarks.md) — Reproduce or inspect the 4 benchmark experiments and calculate latency deltas from raw JSON.

---

## 2. Complete Documentation Catalog

### Architecture Deep Dives (`docs/architecture/`)
| Document | Primary Focus | Key Diagrams Included |
| :--- | :--- | :--- |
| [Architecture Summary (`docs/architecture.md`)](architecture.md) | 5-layer separation of responsibilities & `ObservationKind` model | End-to-End Request Topology |
| [System Overview (`docs/architecture/system-overview.md`)](architecture/system-overview.md) | Component roles, data plane vs. control plane, Terraform vs. K8s boundary | System Context Diagram, Regional GCP/GKE Infrastructure Diagram |
| [Request Lifecycle (`docs/architecture/request-lifecycle.md`)](architecture/request-lifecycle.md) | 11-step request journey, header mutations, early/late block branches | End-to-End Inference Sequence Diagram |
| [Security & Model Armor (`docs/architecture/security-and-model-armor.md`)](architecture/security-and-model-armor.md) | `GCPTrafficExtension`, regional REP endpoint, input vs. output inspection | Model Armor Request & Response Inspection Sequence Diagram |
| [Body-Based Routing (`docs/architecture/body-based-routing.md`)](architecture/body-based-routing.md) | `GatewayClass`, `Gateway`, `HTTPRoute` rules, `GCPRoutingExtension` (`bbr`) | Body-Based Header Extraction & Route Matching Flowchart |
| [LoRA-Aware Routing (`docs/architecture/lora-aware-routing.md`)](architecture/lora-aware-routing.md) | Gateway pool selection vs. EPP pod scheduling, `lora-affinity-scorer`, vLLM CPU | Model Selection vs. EPP Pod Scoring Decision Diagram |
| [Observability (`docs/architecture/observability.md`)](architecture/observability.md) | Metrics, logs, OTLP traces, request ID correlation, provenance model | Observability & Telemetry Correlation Diagram |

### Hands-On Tutorials (`docs/tutorials/`)
| Tutorial | Topic | Estimated Time | Destructive Changes? |
| :--- | :--- | :---: | :---: |
| [01 — Explore the Architecture](tutorials/01-explore-the-architecture.md) | Inspect GKE Gateway, CRDs, Extensions, Pods, and Terraform state | 15 min | None (Read-only) |
| [02 — Run Base Model Inference](tutorials/02-run-base-model-inference.md) | Execute chat completions against `Qwen/Qwen2.5-0.5B-Instruct` | 15 min | None |
| [03 — Run LoRA Inference](tutorials/03-run-lora-inference.md) | Compare `xsum-lora` & `receipt-extractor` and test allowlist rejections | 20 min | None |
| [04 — Explore Model Armor](tutorials/04-explore-model-armor.md) | Verify pre-inference input blocks vs. post-inference response blocks | 20 min | None |
| [05 — Observe EPP and vLLM](tutorials/05-observe-epp-and-vllm.md) | Inspect `vllm:lora_requests_info`, EPP candidate scores, and Jaeger traces | 25 min | None |
| [06 — Run and Interpret Benchmarks](tutorials/06-run-and-interpret-benchmarks.md) | Analyze TTFT, ITL, E2E `p50`/`p95`, and path-to-path latency deltas | 25 min | None |

### Technical Reference & Operations Guides (`docs/`)
- [Benchmark Methodology & Audited Results](benchmark-methodology.md)
- [Model Armor Reference & Policy Configuration](model-armor.md)
- [LoRA Adapter Inventory & vLLM CPU Configuration](lora-routing.md)
- [Component & Version Compatibility Matrix](compatibility-matrix.md)
- [Feasibility & Regional Verification Study](feasibility.md)
- [Steady-State Cost Model & Guardrails (`<= $500/mo`)](cost-model.md)
- [Deployment & Operations Runbook](deployment.md)
- [Troubleshooting Guide](troubleshooting.md)
- [Contextual Glossary](glossary.md)

### Architecture Decision Records (`docs/decisions/`)
- [ADR 001: Selection of `us-west1` Over `us-west4` for Model Armor & GKE Co-Location](decisions/001-region-selection.md)
- [ADR 002: Internal GKE Inference Gateway (`gke-l7-rilb`) for Zero-Exposure Security](decisions/002-internal-gateway-security.md)
- [ADR 003: CPU Multi-LoRA Serving & `lora-affinity-scorer` Configuration](decisions/003-cpu-lora-affinity-configuration.md)
- [ADR 004: Benchmark Route Equivalence & Adapter Residency Telemetry Boundaries](decisions/004-benchmark-equivalence-and-telemetry-boundaries.md)

### Live Verification & Audit Evidence (`artifacts/`)
- [Final Evidence Audit Report (`audit-20261027-200430/FINAL_AUDIT_REPORT.md`)](../artifacts/test-results/audit-20261027-200430/FINAL_AUDIT_REPORT.md)
- [Recalculated Benchmark Audit JSON (`03-benchmark-recalculation-audit.json`)](../artifacts/test-results/audit-20261027-200430/03-benchmark-recalculation-audit.json)
- [Regenerated Benchmark Summary Table (`03-regenerated-benchmark-summary.md`)](../artifacts/test-results/audit-20261027-200430/03-regenerated-benchmark-summary.md)
- [Security & Observability Evidence Audit (`04-security-and-evidence-audit.json`)](../artifacts/test-results/audit-20261027-200430/04-security-and-evidence-audit.json)
- [Live Verification Evidence Bundle (`artifacts/test-results/20261027-190600/`)](../artifacts/test-results/20261027-190600/summary.json)
- [Raw Benchmark Suite Artifacts (`artifacts/benchmarks/bench-20261027-190600/`)](../artifacts/benchmarks/bench-20261027-190600/summary.md)
