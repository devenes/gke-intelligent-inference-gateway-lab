# Feasibility Analysis — GKE Intelligent Inference Gateway Lab

**Retrieval & Verification Date:** 2026-10-27
**Target GCP Project:** `your-gcp-project-id` (Project Number `123456789012`)
**Selected Region / Zone:** `us-west1` / `us-west1-a`

---

## 1. Executive Summary

This document records the preflight feasibility study, upstream documentation verification, and technical boundary analysis for `gke-intelligent-inference-gateway-lab`. Every component of the target request flow—**Task-to-Adapter Mapping → Model Armor Inspection (`GCPTrafficExtension`) → GKE Inference Gateway (`gke-l7-rilb`) + Body-Based Routing (`GCPRoutingExtension`) → `InferencePool` + `llm-d` Endpoint Picker (`lora-affinity-scorer`) → CPU-only vLLM Multi-LoRA Serving**—has been verified against current upstream specifications and live GCP regional quotas.

---

## 2. Regional Feasibility & Model Armor Verification

### 2.1 Why `us-west1` Was Selected Over `us-west4`

1. **Model Armor Regional Availability**:
   - Per [Google Cloud Model Armor Locations](https://docs.cloud.google.com/model-armor/locations) and [Model Armor Feature Availability by Region](https://docs.cloud.google.com/model-armor/feature-availability-by-region), `us-west4` is **not** a supported Model Armor region.
   - Both `us-west1` (Oregon) and `us-central1` (Iowa) are **full-support regions** with data residency enforcement (at rest, in use, and in transit) and full support for:
     - Prompt Injection & Jailbreak detection (`pi_and_jailbreak_filter_settings`)
     - Responsible AI (RAI) filters (`HATE_SPEECH`, `DANGEROUS`, `HARASSMENT`, `SEXUALLY_EXPLICIT`)
     - Sensitive Data Protection (SDP) basic & advanced inspection (`sdp_settings`)
     - Malicious URI detection (`malicious_uri_filter_settings`)
2. **GKE Co-location Requirement**:
   - Per [Customize GKE Inference Gateway Configurations](https://docs.cloud.google.com/kubernetes-engine/docs/how-to/customize-gke-inference-gateway-configurations), the GKE cluster location **must** match the Model Armor regional endpoint (`modelarmor.us-west1.rep.googleapis.com`).
3. **Live Preflight Verification**:
   - Preflight query against `https://modelarmor.us-west1.rep.googleapis.com/v1/projects/your-gcp-project-id/locations/us-west1/templates` returned `HTTP 200 OK` (`{}`).
   - Note: Calling the global endpoint `https://modelarmor.googleapis.com/v1/...` for a regional resource returns `403 PERMISSION_DENIED` by design; all API and `GCPTrafficExtension` callouts must use the regional endpoint `modelarmor.us-west1.rep.googleapis.com`.
4. **Compute & C3 CPU Quota in `us-west1`**:
   - Verified in `your-gcp-project-id` for `us-west1`:
     - `C3_CPUS`: `0 / 24` used
     - `E2_CPUS`: `0 / 24` used
     - `N2_CPUS`: `0 / 100` used
     - `CPUS`: `0 / 100` used
     - `DISKS_TOTAL_GB`: `0 / 4096` used
     - `SSD_TOTAL_GB`: `0 / 500` used
     - `IN_USE_ADDRESSES`: `0 / 8` used
   - Verified machine type `c3-standard-8` (`8 vCPU`, `32,768 MiB` RAM, Intel 4th Gen Xeon Sapphire Rapids with AMX BF16) is available in `us-west1-a`.

---

## 3. Base Model & Public LoRA Adapter Feasibility

### 3.1 Base Model: `Qwen/Qwen2.5-0.5B-Instruct`
- **Source**: [https://huggingface.co/Qwen/Qwen2.5-0.5B-Instruct](https://huggingface.co/Qwen/Qwen2.5-0.5B-Instruct)
- **Pinned Revision**: `7ae557604adf67be50417f59c2c2f167def9a775`
- **Architecture**: `Qwen2ForCausalLM` (`hidden_size: 896`, `num_hidden_layers: 24`, `vocab_size: 151936`, `bfloat16`)
- **Weight Footprint**: `model.safetensors` is `988,097,824` bytes (`~942.3 MiB`).
- **License**: `apache-2.0`

### 3.2 Approved LoRA Adapter 1 (`xsum-lora` — News Summarization)
- **Source**: [https://huggingface.co/MarkFirst/qwen2.5-0.5b-instruct-xsum-lora-r4](https://huggingface.co/MarkFirst/qwen2.5-0.5b-instruct-xsum-lora-r4)
- **Pinned Revision**: `ad6fae3a05b54585de622291dda3eea45ed0c543`
- **PEFT Parameters**: `peft_type: "LORA"`, `task_type: "CAUSAL_LM"`, `r: 4`, `lora_alpha: 32`, `target_modules: ["o_proj", "q_proj", "k_proj", "v_proj"]`, `use_dora: false`
- **Base Model Reference**: `"Qwen/Qwen2.5-0.5B-Instruct"`
- **Weight Footprint**: `adapter_model.safetensors` is `2,187,608` bytes (`~2.09 MiB`).

### 3.3 Approved LoRA Adapter 2 (`receipt-extractor` — Structured Receipt Extraction)
- **Source**: [https://huggingface.co/avatar63/qwen-receipt-extractor](https://huggingface.co/avatar63/qwen-receipt-extractor)
- **Pinned Revision**: `804fa33114143abac0df50c9ec140ce5ce628318`
- **License**: `apache-2.0`
- **PEFT Parameters**: `peft_type: "LORA"`, `task_type: "CAUSAL_LM"`, `r: 16`, `lora_alpha: 32`, `target_modules: ["gate_proj", "k_proj", "v_proj", "o_proj", "q_proj", "down_proj", "up_proj"]`, `use_dora: false`
- **Base Model Reference**: `"Qwen/Qwen2.5-0.5B-Instruct"`
- **Weight Footprint**: `adapter_model.safetensors` is `35,237,104` bytes (`~33.6 MiB`).

---

## 4. vLLM CPU Multi-LoRA & `llm-d` EPP `lora-affinity-scorer` Feasibility

### 4.1 vLLM CPU LoRA Support (`docker.io/vllm/vllm-openai-cpu:v0.31.0`)
- `vllm/platforms/cpu.py` natively supports multi-LoRA via `PunicaWrapperCPU` (`vllm.lora.punica_wrapper.punica_cpu`).
- `PrometheusStatLogger` (`vllm/v1/metrics/loggers.py`) is backend-agnostic and registers the `vllm:lora_requests_info` Prometheus Gauge with labels `["max_lora", "waiting_lora_adapters", "running_lora_adapters"]` whenever `--enable-lora` is enabled.

### 4.2 Exact Behavioral Semantics of `vllm:lora_requests_info` and `lora-affinity-scorer`
Inspection of `vllm/v1/metrics/stats.py` (`LoRARequestStates`) and `llm-d-router` `pkg/epp/framework/plugins/scheduling/scorer/loraaffinity/lora_affinity.go` reveals an important operational subtlety that is documented and handled transparently in this lab:

1. **Timestamp-encoded Gauge Series**:
   - In vLLM, `vllm:lora_requests_info` sets the Gauge value to the current Unix timestamp (`set_to_current_time()`) for the label combination `(max_lora, running_lora_adapters, waiting_lora_adapters)` observed at each scheduler step.
   - EPP's `core-metrics-extractor` (`LoRASpec.getLatestMetric()`) selects the series with the highest timestamp and populates `endpoint.Metrics.ActiveModels` from `running_lora_adapters`, `WaitingModels` from `waiting_lora_adapters`, and `MaxActiveModels` from `max_lora`.
2. **In-Flight Active vs. Static Pre-Registration**:
   - Static `--lora-modules` registration makes adapters available in `/v1/models`, but `vllm:lora_requests_info` only lists adapters in `running_lora_adapters` while requests for those adapters are **actively executing** (in-flight) on that Pod.
   - Once all requests on a Pod complete, the next vLLM stats tick emits `running_lora_adapters=""` with a newer timestamp.
3. **Scoring Behavior in `lora-affinity-scorer`**:
   - **`1.0`**: The requested `TargetModel` is currently in `ActiveModels` (`running_lora_adapters`) on the Pod.
   - **`0.8`**: The requested `TargetModel` is not currently active, but `len(ActiveModels ∪ WaitingModels) < MaxActiveModels` (the Pod has an available LoRA slot).
   - **`0.6`**: The requested `TargetModel` is in `WaitingModels`.
   - **`0.0`**: The Pod is at capacity (`len(ActiveModels ∪ WaitingModels) >= MaxActiveModels`) with a different adapter.
4. **How This Lab Proves Both In-Pool EPP Affinity and Deterministic Adapter Routing**:
   - Each of our two vLLM CPU Pods (`giigl-vllm-a` and `giigl-vllm-b`) is configured with `--enable-lora --max-loras 1 --max-cpu-loras 2 --max-lora-rank 16` and both static `--lora-modules` (`xsum-lora` and `receipt-extractor`).
   - Because `max_lora=1`, while `giigl-vllm-a` is actively processing an `xsum-lora` request (`running_lora_adapters="xsum-lora", max_lora="1"`):
     - A concurrent `xsum-lora` request scores **`1.0`** on `giigl-vllm-a` vs **`0.8`** on idle `giigl-vllm-b` (demonstrating positive LoRA affinity).
     - A concurrent `receipt-extractor` request scores **`0.0`** on `giigl-vllm-a` (since its `max_lora=1` active slot is occupied by `xsum-lora`) vs **`0.8`** on idle `giigl-vllm-b` (demonstrating active LoRA slot contention avoidance).
   - When both Pods are completely idle (`running_lora_adapters=""`), both score `0.8` on `lora-affinity-scorer`, and EPP selects between them using load/prefix-cache scorers (`queue-scorer`, `kv-cache-utilization-scorer`, `prefix-cache-scorer`).

---

## 5. Official Reference Links

- [GKE Inference Gateway Concepts](https://docs.cloud.google.com/kubernetes-engine/docs/concepts/about-gke-inference-gateway)
- [Serve with GKE Inference Gateway](https://docs.cloud.google.com/kubernetes-engine/docs/how-to/serve-with-gke-inference-gateway)
- [Customize GKE Inference Gateway Configurations (Model Armor)](https://docs.cloud.google.com/kubernetes-engine/docs/how-to/customize-gke-inference-gateway-configurations)
- [Configure Body-Based Routing on GKE](https://docs.cloud.google.com/kubernetes-engine/docs/how-to/configure-body-based-routing)
- [Model Armor Locations](https://docs.cloud.google.com/model-armor/locations)
- [Model Armor Feature Availability by Region](https://docs.cloud.google.com/model-armor/feature-availability-by-region)
- [Google Cloud Service Extensions Overview](https://docs.cloud.google.com/service-extensions/docs/overview)
- [llm-d Router Releases (`v1.0.0`)](https://github.com/llm-d/llm-d-router/releases)
- [Gateway API Inference Extension (`v1.5.0` / `v1.6.2`)](https://github.com/kubernetes-sigs/gateway-api-inference-extension)
- [vLLM LoRA Serving Documentation](https://docs.vllm.ai/en/latest/features/lora/)
- [vLLM CPU Installation & Runtime Guide](https://docs.vllm.ai/en/stable/getting_started/installation/cpu/)
- [Terraform `google_model_armor_template` Resource](https://registry.terraform.io/providers/hashicorp/google/latest/docs/resources/model_armor_template)
