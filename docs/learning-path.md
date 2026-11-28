# Progressive Learning Path — From Kubernetes Networking to LoRA-Aware LLM Inference Routing

## Target Audience & Prerequisites

This curriculum is designed for **platform engineers, SREs, and cloud architects** who already understand core Kubernetes primitives (`Deployment`, `Service`, `ConfigMap`, `RBAC`, and `kubectl`) and want a rigorous, hands-on understanding of **how modern LLM inference gateways work under the hood**.

You do **not** need prior experience with GPU kernels, PyTorch internals, or training Large Language Models. Every concept is introduced from an infrastructure and request-routing perspective and grounded in the real code, manifests, and audited telemetry in this repository.

---

## Why Traditional Kubernetes L7 Routing Is Not Enough for LLM Inference

When you serve standard stateless microservices behind a Kubernetes `Ingress` or `Gateway`, HTTP path and header matching plus round-robin load balancing work well because:
1. Routing keys (URL path, hostname, headers) are immediately visible in the HTTP request headers.
2. Any replica can handle any request with roughly equal latency and memory cost.
3. Request durations are short (milliseconds) and uniform.

**LLM inference violates all three assumptions:**

| Challenge in LLM Serving | Why Standard L7 Routing Struggles | How This Lab Solves It |
| :--- | :--- | :--- |
| **1. Model Identity Lives Inside the JSON Body** | Clients use the OpenAI `/v1/chat/completions` contract where the target model or LoRA adapter (`"model": "xsum-lora"`) is inside the HTTP POST body, not the URL path or headers. | **GKE Body-Based Router (`bbr`)** via `GCPRoutingExtension` parses the JSON body over gRPC `ext_proc` and injects `X-Gateway-Model-Name` and `X-Gateway-Base-Model-Name` headers before `HTTPRoute` evaluation. |
| **2. Prompt & Response Safety Must Be Enforced at the Edge** | Allowing prompt injections, PII leaks, or phishing links to reach model servers wastes compute and risks data exfiltration; relying on application code alone creates inconsistent enforcement. | **Google Cloud Model Armor** via `GCPTrafficExtension` inspects both `RequestBody` (blocking unsafe prompts *before* vLLM execution) and `ResponseBody` (blocking unsafe model completions *before* caller delivery). |
| **3. Replicas Have Stateful KV Cache & Active LoRA Slots** | Round-robin routing ignores which vLLM pod is currently mid-generation, which pod has a free active LoRA slot (`max_lora`), or which pod holds relevant KV prefix cache blocks. | **`InferencePool` + `llm-d` Endpoint Picker (`epp`)** scrapes vLLM `/metrics` every `500ms` and scores candidate pods using `lora-affinity-scorer` (weight `4`), `queue-scorer` (weight `2`), `kv-cache-utilization-scorer` (weight `2`), and `prefix-cache-scorer` (weight `2`). |
| **4. Multi-Task Specialization Without Duplicating Base Weights** | Deploying a separate full model deployment per task wastes memory and compute. | **Static PEFT LoRA Serving on vLLM CPU** loads `Qwen/Qwen2.5-0.5B-Instruct` (`942.3 MiB`) once per pod alongside lightweight task adapters (`xsum-lora` `2.09 MiB`, `receipt-extractor` `33.6 MiB`) with dynamic runtime adapter loading disabled. |

---

## Curriculum Modules

```mermaid
flowchart TD
    M1["Module 1: System Architecture & Control/Data Planes\n• System Overview & Infrastructure Topology\n• Request Lifecycle\n• Tutorial 01: Explore the Architecture"]
    M2["Module 2: OpenAI-Compatible Serving & Body-Based Routing\n• Gateway API & Body-Based Routing\n• Tutorial 02: Run Base Model Inference"]
    M3["Module 3: Multi-LoRA Serving & Allowlist Governance\n• LoRA Fundamentals & Static vLLM Serving\n• Tutorial 03: Run LoRA Inference"]
    M4["Module 4: Edge AI Safety with Google Cloud Model Armor\n• Security & Model Armor Architecture\n• Tutorial 04: Explore Model Armor"]
    M5["Module 5: In-Pool Scheduling & Full-Stack Observability\n• LoRA-Aware EPP Routing & Observability Guides\n• Tutorial 05: Observe EPP and vLLM"]
    M6["Module 6: Performance Benchmarking & Evidence Auditing\n• Benchmark Methodology & Final Audit Report\n• Tutorial 06: Run and Interpret Benchmarks"]

    M1 --> M2 --> M3 --> M4 --> M5 --> M6
```

### Module 1: System Architecture & Control/Data Plane Boundaries
- **Goal:** Understand which components are in the synchronous inference data path vs. the out-of-band observability and control planes, and how Terraform and Kubernetes split infrastructure ownership.
- **Reading:**
  - [System Overview & Infrastructure Topology](architecture/system-overview.md)
  - [End-to-End Request Lifecycle](architecture/request-lifecycle.md)
- **Hands-On Lab:**
  - [Tutorial 01: Explore the Architecture](tutorials/01-explore-the-architecture.md)

### Module 2: OpenAI-Compatible Serving & Gateway Body-Based Routing
- **Goal:** Trace how a `POST /v1/chat/completions` payload enters `Gateway/giigl-inference-gateway` (`10.10.0.5:80`), how `GCPRoutingExtension` invokes `bbr` to promote `"model"` to `X-Gateway-Model-Name`, and how `HTTPRoute` selects `InferencePool/giigl-qwen-pool`.
- **Reading:**
  - [Gateway API & Body-Based Routing](architecture/body-based-routing.md)
- **Hands-On Lab:**
  - [Tutorial 02: Run Base Model Inference](tutorials/02-run-base-model-inference.md)

### Module 3: Multi-LoRA Serving & Allowlist Governance
- **Goal:** Understand Low-Rank Adaptation (LoRA), rank (`r=4` vs. `r=16`), static `--lora-modules` registration in vLLM CPU (`v0.31.0`), and why unapproved adapters are rejected both by the Observer API allowlist (`HTTP 400`) and by the Gateway/vLLM backend (`HTTP 404`).
- **Reading:**
  - [LoRA-Aware Routing & vLLM CPU Serving](architecture/lora-aware-routing.md)
  - [LoRA Adapter Inventory](lora-routing.md)
- **Hands-On Lab:**
  - [Tutorial 03: Run LoRA Inference](tutorials/03-run-lora-inference.md)

### Module 4: Edge AI Safety with Google Cloud Model Armor
- **Goal:** Distinguish `RequestBody` inspection (which blocks prompt injections, PII, and malicious URLs *before* vLLM runs) from `ResponseBody` inspection (which blocks unsafe generated content *after* vLLM runs), and verify backend non-invocation using per-request-ID audit logs rather than aggregate counters alone.
- **Reading:**
  - [Security & Model Armor Architecture](architecture/security-and-model-armor.md)
  - [Model Armor Policy Reference](model-armor.md)
- **Hands-On Lab:**
  - [Tutorial 04: Explore Model Armor](tutorials/04-explore-model-armor.md)

### Module 5: In-Pool Scheduling (`llm-d` EPP) & Provenance-Labeled Observability
- **Goal:** Understand how `llm-d` EPP scrapes `vllm:lora_requests_info` every `500ms`, how `lora-affinity-scorer` computes `1.0`, `0.8`, `0.6`, and `0.0` scores, how W3C `traceparent` and `x-giigl-request-id` link traces and logs, and what `vllm:lora_requests_info` does *not* prove about internal CPU RAM residency.
- **Reading:**
  - [Observability & Telemetry Provenance Architecture](architecture/observability.md)
  - [ADR 003: CPU Multi-LoRA Serving & `lora-affinity-scorer` Configuration](decisions/003-cpu-lora-affinity-configuration.md)
- **Hands-On Lab:**
  - [Tutorial 05: Observe EPP and vLLM](tutorials/05-observe-epp-and-vllm.md)

### Module 6: Benchmarking, Statistical Interpretation, and Evidence Auditing
- **Goal:** Learn how LLM latency metrics (`TTFT`, `ITL`, `E2E`, `p50`, `p95`) are measured on SSE streams, why sequential vs. concurrent benchmarks test different system properties, and why comparing `/v1/chat/completions` against `/benchmark-no-armor/v1/chat/completions` measures an **observed path-to-path latency difference** (`+131.84 ms` p50 E2E, `+74.13 ms` p95 E2E) rather than isolated Model Armor RPC latency alone.
- **Reading:**
  - [Benchmark Methodology & Interpretation](benchmark-methodology.md)
  - [ADR 004: Benchmark Route Equivalence & Adapter Residency Telemetry Boundaries](decisions/004-benchmark-equivalence-and-telemetry-boundaries.md)
  - [Final Evidence Audit Report](../artifacts/test-results/audit-20261027-200430/FINAL_AUDIT_REPORT.md)
- **Hands-On Lab:**
  - [Tutorial 06: Run and Interpret Benchmarks](tutorials/06-run-and-interpret-benchmarks.md)

---

## Safety Rules for All Hands-On Modules

> [!IMPORTANT]
> - **Do not run `terraform destroy` or delete cluster resources.** The live GKE environment (`giigl-cluster` in `us-west1-a`) is shared and intentionally kept running.
> - **All tutorials are non-destructive.** They use read-only `kubectl` inspection, `kubectl port-forward`, safe synthetic test prompts from `catalog.json`, and existing or read-only API endpoints.
> - **Never submit real personal data (PII), real payment card numbers, or credentials** in prompts. Always use the synthetic test payloads provided in the tutorials.
