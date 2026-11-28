# ADR 003: CPU Multi-LoRA Serving & `lora-affinity-scorer` Configuration

- **Status**: Accepted
- **Date**: 2026-10-27

## Context
We must run two real CPU-only vLLM endpoints serving `Qwen/Qwen2.5-0.5B-Instruct` and two real LoRA adapters (`xsum-lora` and `receipt-extractor`), routed by `llm-d` EPP (`v1.0.0`) with `lora-affinity-scorer`, within the USD 500/month budget guardrail.

## Findings
1. `vllm/vllm-openai-cpu:v0.31.0` supports CPU LoRA via `PunicaWrapperCPU` and emits `vllm:lora_requests_info{max_lora, running_lora_adapters, waiting_lora_adapters}`.
2. `vllm:lora_requests_info` reports adapters for **in-flight** requests (`running_lora_adapters`), reverting to `""` when a Pod becomes idle. Consequently, `vllm:lora_requests_info` + EPP debug logs prove **in-flight active-adapter state and EPP `lora-affinity-scorer` routing scores (`1.0`, `0.8`, `0.0`)**, whereas internal CPU RAM weight residency between idle requests is governed by `--max-cpu-loras=2` and static `--lora-modules` initialization rather than an exported Prometheus cache-residency counter.
3. In `llm-d-router` `v1.0.0`, `lora-affinity-scorer` scores a Pod `1.0` when the target adapter is in `ActiveModels`, `0.8` when `len(ActiveModels ∪ WaitingModels) < MaxActiveModels`, `0.6` when in `WaitingModels`, and `0.0` when at capacity with another adapter.
4. During CPU generation steps, `/metrics` scrapes can take `1–3s`, exceeding EPP's default `2s` `--metrics-staleness-threshold`.

## Decision
1. Provision `1x c3-standard-8` (`8 vCPU, 32 GiB RAM`, Intel Sapphire Rapids AMX BF16) running two independent vLLM Deployments (`giigl-vllm-a` and `giigl-vllm-b`).
2. Configure each vLLM Pod with `--enable-lora --max-loras=1 --max-cpu-loras=2 --max-lora-rank=16` and both static `--lora-modules` (`xsum-lora` and `receipt-extractor`), so `_registered_adapters` (`capacity=2`) holds both static adapters in worker memory while `_active_adapters` (`lora_slots=1`, exported as `max_lora="1"`) enforces `1` active distinct LoRA adapter per forward-pass batch slot per Pod.
3. Configure `giigl-qwen-pool-epp` (`llm-d-router-endpoint-picker:v1.0.0`) with `apiVersion: llm-d.ai/v1` `EndpointPickerConfig`, `lora-affinity-scorer` (weight `4`), `--refresh-metrics-interval=500ms`, and `--metrics-staleness-threshold=15s`.
4. Inject `x-giigl-served-by-pod` and `x-giigl-served-by-endpoint` via ASGI `--middleware` on each vLLM Pod for exact `Observed` endpoint provenance.
