# ADR 004: Benchmark Route Equivalence & Adapter Residency Telemetry Boundaries

- **Status**: Accepted
- **Date**: 2026-10-27

## Context
During the final evidence audit of `gke-intelligent-inference-gateway-lab` (`audit-20261027-200430`), we evaluated two critical methodological questions:
1. Does comparing `/v1/chat/completions` against `/benchmark-no-armor/v1/chat/completions` in the `model_armor_overhead` experiment isolate pure Google Cloud Model Armor RPC latency, or do additional path differences exist?
2. Does `vllm:lora_requests_info` in Prometheus independently prove that an idle LoRA adapter's weights reside in CPU RAM, or does it measure active/queued in-flight requests?

## Findings
1. **Route & Scheduling Differences in `model_armor_overhead`**:
   - Both `/v1/chat/completions` (`protected_model_armor`) and `/benchmark-no-armor/v1/chat/completions` (`uninspected_benchmark`) enter `Gateway/giigl-inference-gateway` (`10.10.0.5:80`), traverse `GCPRoutingExtension/giigl-body-based-router` (`bbr`), and route to `InferencePool/giigl-qwen-pool` (`epp`).
   - However, `/v1/chat/completions` matches `GCPTrafficExtension` (`request.path.startsWith("/v1/")`, which buffers request and response bodies in Envoy and calls `modelarmor.us-west1.rep.googleapis.com`) and matches `HTTPRoute` **Rule 1** (`X-Gateway-Model-Name` exact header match + `/v1` prefix, backed by Gateway `BackendService` `...-gw-serv-80-0p28maz4un1u`).
   - `/benchmark-no-armor/v1/chat/completions` skips `GCPTrafficExtension` by initial path prefix and matches `HTTPRoute` **Rule 2** (`PathPrefix: /benchmark-no-armor/v1` without header match + Envoy `URLRewrite` `ReplacePrefixMatch: /v1`, backed by a separate Gateway `BackendService` `...-gw-serv-80-wn4frwdv1j8n`), and experienced a different multi-pod routing split (`13/7` vs. `6/14`) across the two vLLM CPU pods.
   - In `bench-20261027-190600` ($N=20$ per group), the measured deltas (`Protected − Uninspected`) are:
     - **TTFT**: `p50` `+143.25 ms` (`281.22` vs. `137.97 ms`), `p95` `+163.75 ms` (`510.16` vs. `346.41 ms`), `mean` `+204.84 ms` (`374.12` vs. `169.28 ms`).
     - **E2E Latency**: `p50` `+131.84 ms` (`2577.97` vs. `2446.13 ms`), `p95` `+74.13 ms` (`3151.78` vs. `3077.65 ms`), `mean` `+271.84 ms` (`2811.24` vs. `2539.40 ms`).
2. **Scope of `vllm:lora_requests_info` vs. Internal CPU RAM Residency**:
   - In `vllm/vllm-openai-cpu:v0.31.0`, `vllm:lora_requests_info{max_lora, running_lora_adapters, waiting_lora_adapters}` reports the adapters of **currently executing and queued in-flight requests**, reverting `running_lora_adapters` to `""` as soon as a Pod becomes idle.
   - vLLM `v0.31.0` does not export a Prometheus gauge for internal Python/C++ `LRUCacheWorkerLoRAManager` CPU RAM residency or adapter page-in/page-out counters.

## Decision
1. Document the `model_armor_overhead` comparison across all guides and generated reports (`scripts/benchmark.sh`, `docs/benchmark-methodology.md`, `docs/model-armor.md`) as an **observed path-to-path latency comparison**, explicitly distinguishing the `p50` E2E delta (`+131.84 ms`) from the `p95` E2E delta (`+74.13 ms`) and noting the `HTTPRoute` Rule 1 vs. Rule 2 (`URLRewrite`) and pod-distribution differences.
2. Document across `docs/lora-routing.md` and `docs/architecture/lora-aware-routing.md` that `vllm:lora_requests_info` and EPP `--v=4` logs prove **in-flight adapter state and real EPP `lora-affinity-scorer` decisions (`1.0`, `0.8`, `0.0`)**, while CPU RAM residency between idle requests is a configured runtime property (`--max-cpu-loras=2` with static `--lora-modules`).
3. Enforce non-zero exit codes (`ValidateReport()` in `apps/api/internal/benchmark/runner.go`, `scripts/benchmark.sh`, and `scripts/verify.sh`) whenever any benchmark or verification check records request errors or unexpected outcomes.
