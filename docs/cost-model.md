# Cost Model & Guardrail Verification — GKE Intelligent Inference Gateway Lab

**Date Calculated:** 2026-10-27
**Target GCP Project:** `your-gcp-project-id` (`123456789012`)
**Region / Zone:** `us-west1` / `us-west1-a`
**Hard Budget Guardrail:** **USD 500.00 / month** (steady-state)
**Accelerator Policy:** **0 GPUs, 0 TPUs** (strictly CPU-only)

---

## 1. Resource Sizing Calculation

To run **two real vLLM CPU model-serving Pods** (`Qwen/Qwen2.5-0.5B-Instruct` + 2 static PEFT LoRA adapters `xsum-lora` and `receipt-extractor`), the **`llm-d` Endpoint Picker (`epp`)**, the **GKE Body-Based Router (`bbr`)**, the **Go Observer API**, the **React Web UI**, and the **in-cluster observability stack (Prometheus, OpenTelemetry Collector, Jaeger)** on a single CPU node pool:

- **Per vLLM CPU Pod (`giigl-vllm-a`, `giigl-vllm-b`)**:
  - Base model (`Qwen/Qwen2.5-0.5B-Instruct` in `bfloat16`): `~0.95 GiB`
  - Static LoRA adapters (`xsum-lora` `2.1 MiB` + `receipt-extractor` `33.6 MiB`): `~0.04 GiB`
  - CPU KV cache (`VLLM_CPU_KVCACHE_SPACE=2`): `2.00 GiB`
  - PyTorch / Python / OpenMP runtime overhead: `~1.50 GiB`
  - **Measured/Expected Working Set per Pod**: `~4.5 GiB` RAM (`requests: 2500m CPU, 6Gi memory`; `limits: 4000m CPU, 10Gi memory`)
- **Total for 2 vLLM Pods**: `5.0 vCPU` requested, `12 GiB` memory requested.
- **Control & Observability Pods (`epp`, `bbr`, `observer-api`, `web`, `prometheus`, `otel-collector`, `jaeger`) + `kube-system`**:
  - Total requested: `~1.45 vCPU`, `~3.0 GiB` memory.
- **Selected Node Machine Type**: **`1x c3-standard-8`** (`8 vCPU`, `32 GiB` RAM, Intel 4th Gen Xeon Sapphire Rapids with AMX BF16 hardware acceleration) in `us-west1-a`.
  - Allocatable capacity on `c3-standard-8`: `~7,890m` vCPU (`82%` requested utilization) and `~28.5 GiB` RAM (`53%` requested utilization).

---

## 2. Monthly Steady-State Cost Breakdown (`us-west1`, 730 hours/month)

Pricing is based on official Google Cloud on-demand list prices for `us-west1` (Oregon) without sustained-use discounts, committed-use discounts, or promotional credits.

| Component | Resource Specification | Unit Price (`us-west1` On-Demand) | Monthly Estimate (730h) | Notes |
| :--- | :--- | :--- | :--- | :--- |
| **GKE Zonal Control Plane** | 1 Zonal Standard Cluster (`us-west1-a`) | `$0.10 / hr` (First zonal cluster free per billing account) | **$0.00** (`$73.00` gross before free tier) | Even if the free tier credit is consumed by another cluster, gross cost is included below. |
| **Compute Node Pool** | `1x c3-standard-8` (`8 vCPU`, `32 GiB` RAM) | `$0.3688 / hr` | **$269.22** | Intel Sapphire Rapids AMX BF16 CPU node running 2 vLLM replicas + router + API/UI. |
| **Node Boot Disk** | `100 GiB pd-balanced` | `$0.10 / GiB-month` | **$10.00** | Holds container images and `/var/cache/huggingface` model/LoRA weights. |
| **GKE Inference Gateway (`gke-l7-rilb`)** | Regional Internal Application Load Balancer (forwarding rule + proxy capacity) | `~$0.025 / hr` base + minimal data processing | **$18.25** | Uses regional managed proxy-only subnet (`10.10.1.0/24`). |
| **Cloud Router & Cloud NAT** | 1 Regional NAT Gateway (`us-west1`) + 1 NAT IP | `$0.045 / hr` (`$0.044` gateway + IP/egress) | **$32.85** | Used by private GKE nodes to pull container images and Hugging Face weights. |
| **Artifact Registry** | Docker repository (`< 2 GiB` stored for Go API & Web UI images) | `$0.10 / GiB-month` (first 0.5 GiB free) | **$0.20** | Upstream `vllm`, `epp`, and `bbr` images are pulled directly by digest. |
| **Model Armor** | `giigl-llm-safety` template + request/response inspection (`< 50k` tokens in lab/benchmarks) | First `2M` tokens/month free (`$1.50 / 1M` tokens thereafter) | **$0.00** | Well within free tier for interactive and benchmark runs (~`$0.10` buffer if exceeded). |
| **Cloud Logging & Monitoring** | GKE system + workload logs & Prometheus metrics | First `50 GiB/month` logs free | **$0.00** | Bounded log volume (`--disable-access-log-for-endpoints=/health,/metrics`). |
| **Total (Net with GKE Zonal Free Tier)** | | | **$330.52 / month** | **33.9% below the $500.00/mo guardrail** |
| **Total (Gross without Zonal Free Tier)** | | | **$403.52 / month** | **19.3% below the $500.00/mo guardrail** |

---

## 3. Guardrail Compliance Check

| Guardrail Requirement | Target / Limit | Actual Design | Status |
| :--- | :--- | :--- | :--- |
| Monthly steady-state spend | `<= $500.00 / month` | `$330.52 / month` net (`$403.52 / month` gross) | **PASS** |
| Accelerators (GPUs / TPUs) | `0` | `0` | **PASS** |
| Node count & sizing | Single small CPU node pool (`8 vCPU / 32 GiB`) | `1x c3-standard-8` (`8 vCPU / 32 GiB`) | **PASS** |
| Public unrestricted inference exposure | Forbidden | Internal Gateway (`gke-l7-rilb`) + `ClusterIP` services | **PASS** |
