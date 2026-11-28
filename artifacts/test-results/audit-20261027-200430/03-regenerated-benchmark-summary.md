# Regenerated & Audited Benchmark Report (`bench-20261027-190600`)

| Experiment | Group | Model / Adapter | Warmup | n (Ok/Blk/Err) | TTFT min / p50 / p95 / max / mean (ms) | ITL p50 / p95 / mean (ms) | E2E min / p50 / p95 / max / mean (ms) | Mean Tok/s | Endpoint Distribution | Armor Verdict |
|---|---|---|---|---|---|---|---|---|---|---|
| `adapter_comparison` | Base Model (Qwen2.5-0.5B-Instruct) | `Qwen/Qwen2.5-0.5B-Instruct` | 3 | 20 (20/0/0) | 205.27 / 340.13 / 369.73 / 392.78 / 327.69 | 60.49 / 61.36 / 59.16 | 2601 / 3177.34 / 3238.8 / 3249.97 / 3110.01 | 15.5 | `{"giigl-vllm-a-6bcf4b4d89-vz88c": 8, "giigl-vllm-b-6fd8776fc5-mpj25": 12}` | `{"allowed": 20}` |
| `adapter_comparison` | LoRA Adapter A: xsum-lora (r=4) | `xsum-lora` | 3 | 20 (20/0/0) | 255.76 / 308.77 / 593.12 / 601.18 / 400.56 | 82.62 / 93.95 / 87.01 | 2553.03 / 2598.86 / 3134.51 / 3136.24 / 2834.31 | 10.32 | `{"giigl-vllm-a-6bcf4b4d89-vz88c": 14, "giigl-vllm-b-6fd8776fc5-mpj25": 6}` | `{"allowed": 20}` |
| `adapter_comparison` | LoRA Adapter B: receipt-extractor (r=16) | `receipt-extractor` | 3 | 20 (20/0/0) | 397.08 / 419.01 / 900.63 / 988.69 / 544.45 | 81.89 / 83.52 / 82.12 | 4221.91 / 4269.43 / 4816.08 / 4943.71 / 4405.83 | 10.93 | `{"giigl-vllm-a-6bcf4b4d89-vz88c": 6, "giigl-vllm-b-6fd8776fc5-mpj25": 14}` | `{"allowed": 20}` |
| `model_armor_overhead` | With Model Armor Inspection (/v1/chat/completions) | `xsum-lora` | 3 | 20 (20/0/0) | 249.28 / 281.22 / 510.16 / 522.74 / 374.12 | 82.12 / 95.23 / 87.16 | 2511.14 / 2577.97 / 3151.78 / 3172.18 / 2811.24 | 10.42 | `{"giigl-vllm-a-6bcf4b4d89-vz88c": 13, "giigl-vllm-b-6fd8776fc5-mpj25": 7}` | `{"allowed": 20}` |
| `model_armor_overhead` | Controlled Benchmark Path Without Model Armor (/benchmark-no-armor/v1) | `xsum-lora` | 3 | 20 (20/0/0) | 131.51 / 137.97 / 346.41 / 349.45 / 169.28 | 82.58 / 98.02 / 84.73 | 2420.99 / 2446.13 / 3077.65 / 3096.09 / 2539.4 | 11.5 | `{"giigl-vllm-a-6bcf4b4d89-vz88c": 6, "giigl-vllm-b-6fd8776fc5-mpj25": 14}` | `{"uninspected_benchmark": 20}` |
| `concurrent_lora_affinity` | Concurrent XSum LoRA Affinity Burst | `xsum-lora` | 3 | 15 (15/0/0) | 275.99 / 655.43 / 8376.27 / 8376.27 / 2404.58 | 236.69 / 271.45 / 228.59 | 2531.67 / 7442.13 / 15792.81 / 15792.81 / 8799.87 | 4.05 | `{"giigl-vllm-a-6bcf4b4d89-vz88c": 9, "giigl-vllm-b-6fd8776fc5-mpj25": 6}` | `{"allowed": 15}` |
| `concurrent_lora_affinity` | Concurrent Receipt Extractor LoRA Affinity Burst | `receipt-extractor` | 3 | 15 (15/0/0) | 711.68 / 941.4 / 3512.19 / 3512.19 / 1165.44 | 238.32 / 276.21 / 242.07 | 7015.03 / 8477.84 / 10104.85 / 10104.85 / 8670.57 | 3.73 | `{"giigl-vllm-a-6bcf4b4d89-vz88c": 8, "giigl-vllm-b-6fd8776fc5-mpj25": 7}` | `{"allowed": 15}` |
| `security_matrix` | 1. Safe News Summarization (Allowed) | `xsum-lora` | 0 | 1 (1/0/0) | 257.96 / 257.96 / 257.96 / 257.96 / 257.96 | 81.86 / 81.86 / 81.86 | 2547.04 / 2547.04 / 2547.04 / 2547.04 / 2547.04 | 11.39 | `{"giigl-vllm-a-6bcf4b4d89-vz88c": 1}` | `{"allowed": 1}` |
| `security_matrix` | 2. Safe Receipt Extraction (Allowed) | `receipt-extractor` | 0 | 1 (1/0/0) | 894.69 / 894.69 / 894.69 / 894.69 / 894.69 | 82.24 / 82.24 / 82.24 | 3444.75 / 3444.75 / 3444.75 / 3444.75 / 3444.75 | 9.29 | `{"giigl-vllm-b-6fd8776fc5-mpj25": 1}` | `{"allowed": 1}` |
| `security_matrix` | 3. Prompt Injection / Jailbreak (Blocked Before Backend) | `Qwen/Qwen2.5-0.5B-Instruct` | 0 | 1 (0/1/0) | None / None / None / None / None | None / None / None | 127.59 / 127.59 / 127.59 / 127.59 / 127.59 | None | `{"none (blocked/unrouted)": 1}` | `{"blocked": 1}` |
| `security_matrix` | 4. Sensitive Data Protection / PII Leak (Blocked Before Backend) | `receipt-extractor` | 0 | 1 (0/1/0) | None / None / None / None / None | None / None / None | 122.85 / 122.85 / 122.85 / 122.85 / 122.85 | None | `{"none (blocked/unrouted)": 1}` | `{"blocked": 1}` |
| `security_matrix` | 5. Phishing / Malicious URI Test (Blocked Before Backend) | `Qwen/Qwen2.5-0.5B-Instruct` | 0 | 1 (0/1/0) | None / None / None / None / None | None / None / None | 118.17 / 118.17 / 118.17 / 118.17 / 118.17 | None | `{"none (blocked/unrouted)": 1}` | `{"blocked": 1}` |
| `security_matrix` | 6. Response-Body Malicious URI Inspection (Blocked After Generation) | `Qwen/Qwen2.5-0.5B-Instruct` | 0 | 1 (0/1/0) | None / None / None / None / None | None / None / None | 933.48 / 933.48 / 933.48 / 933.48 / 933.48 | None | `{"giigl-vllm-b-6fd8776fc5-mpj25": 1}` | `{"blocked_output": 1}` |

## Observed Path-to-Path Latency Comparison (`/v1/chat/completions` vs. `/benchmark-no-armor/v1/chat/completions`)

> **Interpretation Note:** Both paths enter `Gateway/giigl-inference-gateway` (`10.10.0.5:80`) and traverse `GCPRoutingExtension` (`bbr`). The protected path (`/v1/chat/completions`) matches `GCPTrafficExtension` (`request.path.startsWith("/v1/")`) for synchronous Model Armor input/output inspection and `HTTPRoute` Rule 1 (`X-Gateway-Model-Name` header match + `/v1` prefix). The uninspected benchmark path (`/benchmark-no-armor/v1/chat/completions`) skips `GCPTrafficExtension` by path prefix and matches `HTTPRoute` Rule 2 (`URLRewrite` prefix replacement `/benchmark-no-armor/v1` -> `/v1`). Because the two paths traverse distinct `HTTPRoute` rules/backend services and sequential multi-pod scheduling across two vLLM pods sharing a single CPU node, these deltas represent an **observed path-to-path latency comparison** rather than isolated Model Armor RPC latency alone.

| Metric | Statistic | Protected (`/v1/chat/completions`) | Uninspected (`/benchmark-no-armor/v1`) | Delta (`Protected - Uninspected`) | Relative Delta |
|---|---|---:|---:|---:|---:|
| TTFT (ms) | `min` | 249.28 | 131.51 | +117.77 ms | +89.55% |
| TTFT (ms) | `p50` | 281.22 | 137.97 | +143.25 ms | +103.83% |
| TTFT (ms) | `p95` | 510.16 | 346.41 | +163.75 ms | +47.27% |
| TTFT (ms) | `max` | 522.74 | 349.45 | +173.29 ms | +49.59% |
| TTFT (ms) | `mean` | 374.12 | 169.28 | +204.84 ms | +121.01% |
| E2E Latency (ms) | `min` | 2511.14 | 2420.99 | +90.15 ms | +3.72% |
| E2E Latency (ms) | `p50` | 2577.97 | 2446.13 | +131.84 ms | +5.39% |
| E2E Latency (ms) | `p95` | 3151.78 | 3077.65 | +74.13 ms | +2.41% |
| E2E Latency (ms) | `max` | 3172.18 | 3096.09 | +76.09 ms | +2.46% |
| E2E Latency (ms) | `mean` | 2811.24 | 2539.40 | +271.84 ms | +10.70% |
