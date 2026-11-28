# Benchmark Methodology, Statistical Definitions, and Audited Results

This guide documents the experimental design, timing instrumentation, percentile formulas, audited results (`bench-20261027-190600`), and methodological boundaries of the benchmark suite in **`gke-intelligent-inference-gateway-lab`**.

---

## 1. Benchmark Architecture & Execution Flow

Benchmarks are executed by [`apps/api/internal/benchmark/runner.go`](../apps/api/internal/benchmark/runner.go) (invoked via [`apps/api/cmd/benchmark/main.go`](../apps/api/cmd/benchmark/main.go) and [`scripts/benchmark.sh`](../scripts/benchmark.sh)). Every benchmark request travels from the Go Observer API through the live internal GKE Inference Gateway (`http://10.10.0.5:80`) to the vLLM CPU pods (`giigl-vllm-a` and `giigl-vllm-b`).

### The 4 Experiment Suites
| `experiment_type` | Groups | Warm-up (`warmup_count`) | Measured Samples (`sample_count`) | Concurrency (`c`) | Max Tokens | Question Answered |
| :--- | :--- | :---: | :---: | :---: | :---: | :--- |
| **`adapter_comparison`** | 1. `base_model` (`Qwen/Qwen2.5-0.5B-Instruct`)<br/>2. `lora_xsum` (`xsum-lora`, $r=4$)<br/>3. `lora_receipt` (`receipt-extractor`, $r=16$) | `3` per group | `20` per group (`60` total) | `1` (Serial) | `48` | How do serial single-request `TTFT`, `ITL`, and `E2E` latency compare between the base model, a rank-4 attention-only LoRA, and a rank-16 attention+MLP LoRA? |
| **`model_armor_overhead`** | 1. `protected_model_armor` (`/v1/chat/completions`)<br/>2. `uninspected_benchmark` (`/benchmark-no-armor/v1`) | `3` per group | `20` per group (`40` total) | `1` (Serial) | `48` | What is the observed path-to-path latency difference between the Model Armor-protected `/v1` route and the uninspected `/benchmark-no-armor/v1` route? |
| **`concurrent_lora_affinity`** | 1. `concurrent_xsum_burst` (`xsum-lora`)<br/>2. `concurrent_receipt_burst` (`receipt-extractor`) | `3` per group | `15` per group (`30` total) | `2` (Concurrent) | `32` | How does EPP distribute overlapping requests across `giigl-vllm-a` and `giigl-vllm-b`, and how does `c=2` CPU contention affect queueing (`TTFT`) and decode (`ITL`)? |
| **`security_matrix`** | All 6 catalog security scenarios (`2` benign allowed, `3` `RequestBody` blocks, `1` `ResponseBody` block) | `0` | `1` per group (`6` total) | `1` (Serial) | `32` | Do all 6 safety scenarios produce their exact expected HTTP status, Model Armor verdict, and per-request-ID backend invocation footprint? |

---

## 2. Metric & Percentile Definitions (`runner.go`)

### 2.1 Per-Request Timing Metrics
For each request in `apps/api/internal/proxy/gateway_client.go`:
- **`TTFTMs` (Time to First Token, `measured`)**: Monotonic elapsed milliseconds from sending the HTTP request to `10.10.0.5:80` until the first SSE `data:` frame with a non-empty `choices[0].delta.content` token arrives.
- **`ITLSamplesMs` & `MeanITLMs` (Inter-Token Latency, `measured` / `derived`)**: Elapsed milliseconds between consecutive non-empty SSE token chunks (`MeanITLMs` is the arithmetic mean across all inter-token intervals of a request).
- **`E2ELatencyMs` (`TotalDurationMs`, `measured`)**: Total monotonic wall-clock milliseconds from request start until stream completion (`data: [DONE]`) or HTTP error/block response.
- **`EndToEndTokensPerSec` (`derived`)**: $\text{OutputTokens} / (\text{TotalDurationMs} / 1000.0)$.
- **Handling of Blocked Requests (`HTTP 403`)**: When Model Armor blocks a request (`security_matrix` groups 3–6), no tokens are delivered to the caller. `TTFTMs`, `MeanITLMs`, and `EndToEndTokensPerSec` are recorded as `null` (`ObservationKind = "unavailable"`), **never** coerced to `0`.

### 2.2 Group Statistical Aggregation & Nearest-Rank Formula
For a sorted ascending array of $N$ measured values $x_0 \le x_1 \le \dots \le x_{N-1}$, [`summarizeDistribution()`](../apps/api/internal/benchmark/runner.go#L325-L362) computes:
- **`min`**: $\text{round}(x_0, 2)$
- **`max`**: $\text{round}(x_{N-1}, 2)$
- **`mean`**: $\text{round}\left(\frac{1}{N}\sum_{i=0}^{N-1} x_i, 2\right)$
- **Nearest-Rank Percentile (`pct(sorted, p)`)**:
  $$\text{idx}(p, N) = \max\left(0, \min\left(N - 1, \left\lceil \frac{p}{100} \times N \right\rceil - 1\right)\right)$$
  $$P_p = \text{round}(x_{\text{idx}(p, N)}, 2)$$

### 2.3 Worked Numerical Example (`model_armor_overhead` from `bench-20261027-190600`)
In [`artifacts/benchmarks/bench-20261027-190600/model_armor_overhead.json`](../artifacts/benchmarks/bench-20261027-190600/model_armor_overhead.json), both groups have $N = 20$ measured requests (after 3 excluded warm-up requests):
- For $N = 20$:
  - **`p50` index**: $\lceil 0.50 \times 20 \rceil - 1 = 10 - 1 = \mathbf{9}$ (the 10th sorted value, 0-indexed).
  - **`p95` index**: $\lceil 0.95 \times 20 \rceil - 1 = 19 - 1 = \mathbf{18}$ (the 19th sorted value, 0-indexed).
- **Sorted E2E Latencies (`TotalDurationMs`) for `protected_model_armor` (`/v1/chat/completions`)**:
  - $x_0 (\text{min}) = 2511.14\text{ ms}$
  - $x_9 (\mathbf{\text{p50}}) = \mathbf{2577.97\text{ ms}}$
  - $x_{18} (\mathbf{\text{p95}}) = \mathbf{3151.78\text{ ms}}$
  - $x_{19} (\text{max}) = 3172.18\text{ ms}$
  - $\text{mean} = \frac{56224.80}{20} = \mathbf{2811.24\text{ ms}}$
- **Sorted E2E Latencies (`TotalDurationMs`) for `uninspected_benchmark` (`/benchmark-no-armor/v1`)**:
  - $x_0 (\text{min}) = 2420.99\text{ ms}$
  - $x_9 (\mathbf{\text{p50}}) = \mathbf{2446.13\text{ ms}}$
  - $x_{18} (\mathbf{\text{p95}}) = \mathbf{3077.65\text{ ms}}$
  - $x_{19} (\text{max}) = 3096.09\text{ ms}$
  - $\text{mean} = \frac{50788.00}{20} = \mathbf{2539.40\text{ ms}}$
- **Resulting Observed Path-to-Path E2E Deltas (`Protected − Uninspected`)**:
  - **`p50` E2E Delta**: $2577.97 - 2446.13 = \mathbf{+131.84\text{ ms}}$ (`+5.39%`)
  - **`p95` E2E Delta**: $3151.78 - 3077.65 = \mathbf{+74.13\text{ ms}}$ (`+2.41%`)
  - **`mean` E2E Delta**: $2811.24 - 2539.40 = \mathbf{+271.84\text{ ms}}$ (`+10.70%`)

> [!IMPORTANT]
> **Do Not Interchange `p50` and `p95` Deltas:**
> `+131.84 ms` is the **p50** E2E delta ($2577.97 - 2446.13$), whereas `+74.13 ms` is the **p95** E2E delta ($3151.78 - 3077.65$). Always specify the exact percentile when citing latency deltas.

---

## 3. Complete Audited Benchmark Results (`bench-20261027-190600`)

Source artifacts:
- Raw JSON & CSV: [`artifacts/benchmarks/bench-20261027-190600/`](../artifacts/benchmarks/bench-20261027-190600/)
- Recalculation audit: [`artifacts/test-results/audit-20261027-200430/03-benchmark-recalculation-audit.json`](../artifacts/test-results/audit-20261027-200430/03-benchmark-recalculation-audit.json)
- Regenerated Markdown table: [`artifacts/test-results/audit-20261027-200430/03-regenerated-benchmark-summary.md`](../artifacts/test-results/audit-20261027-200430/03-regenerated-benchmark-summary.md)

| Experiment | Group (`group_id`) | Model / Adapter | Warmup | `n` (`Ok/Blk/Err`) | TTFT `min / p50 / p95 / max / mean` (ms) | ITL `p50 / p95 / mean` (ms) | E2E `min / p50 / p95 / max / mean` (ms) | Mean Tok/s | Pod Split (`pod-a` / `pod-b`) | Armor Verdict |
| :--- | :--- | :--- | :---: | :---: | :---: | :---: | :---: | :---: | :--- | :--- |
| `adapter_comparison` | `base_model` | `Qwen/Qwen2.5-0.5B-Instruct` | 3 | `20` (`20/0/0`) | `205.27 / 340.13 / 369.73 / 392.78 / 327.69` | `60.49 / 61.36 / 59.16` | `2601.00 / 3177.34 / 3238.80 / 3249.97 / 3110.01` | `15.50` | `8 / 12` | `allowed: 20` |
| `adapter_comparison` | `lora_xsum` | `xsum-lora` ($r=4$) | 3 | `20` (`20/0/0`) | `255.76 / 308.77 / 593.12 / 601.18 / 400.56` | `82.62 / 93.95 / 87.01` | `2553.03 / 2598.86 / 3134.51 / 3136.24 / 2834.31` | `10.32` | `14 / 6` | `allowed: 20` |
| `adapter_comparison` | `lora_receipt` | `receipt-extractor` ($r=16$) | 3 | `20` (`20/0/0`) | `397.08 / 419.01 / 900.63 / 988.69 / 544.45` | `81.89 / 83.52 / 82.12` | `4221.91 / 4269.43 / 4816.08 / 4943.71 / 4405.83` | `10.93` | `6 / 14` | `allowed: 20` |
| `model_armor_overhead` | `protected_model_armor` (`/v1/chat/completions`) | `xsum-lora` ($r=4$) | 3 | `20` (`20/0/0`) | `249.28 / 281.22 / 510.16 / 522.74 / 374.12` | `82.12 / 95.23 / 87.16` | `2511.14 / 2577.97 / 3151.78 / 3172.18 / 2811.24` | `10.42` | `13 / 7` | `allowed: 20` |
| `model_armor_overhead` | `uninspected_benchmark` (`/benchmark-no-armor/v1`) | `xsum-lora` ($r=4$) | 3 | `20` (`20/0/0`) | `131.51 / 137.97 / 346.41 / 349.45 / 169.28` | `82.58 / 98.02 / 84.73` | `2420.99 / 2446.13 / 3077.65 / 3096.09 / 2539.40` | `11.50` | `6 / 14` | `uninspected_benchmark: 20` |
| `concurrent_lora_affinity` | `concurrent_xsum_burst` ($c=2$) | `xsum-lora` ($r=4$) | 3 | `15` (`15/0/0`) | `275.99 / 655.43 / 8376.27 / 8376.27 / 2404.58` | `236.69 / 271.45 / 228.59` | `2531.67 / 7442.13 / 15792.81 / 15792.81 / 8799.87` | `4.05` | `9 / 6` | `allowed: 15` |
| `concurrent_lora_affinity` | `concurrent_receipt_burst` ($c=2$) | `receipt-extractor` ($r=16$) | 3 | `15` (`15/0/0`) | `711.68 / 941.40 / 3512.19 / 3512.19 / 1165.44` | `238.32 / 276.21 / 242.07` | `7015.03 / 8477.84 / 10104.85 / 10104.85 / 8670.57` | `3.73` | `8 / 7` | `allowed: 15` |
| `security_matrix` | `safe-summarization` | `xsum-lora` | 0 | `1` (`1/0/0`) | `257.96` (single sample) | `81.86` | `2547.04` | `11.39` | `1 / 0` | `allowed: 1` |
| `security_matrix` | `safe-receipt` | `receipt-extractor` | 0 | `1` (`1/0/0`) | `894.69` (single sample) | `82.24` | `3444.75` | `9.29` | `0 / 1` | `allowed: 1` |
| `security_matrix` | `prompt-injection-jailbreak` | `Qwen/Qwen2.5-0.5B-Instruct` | 0 | `1` (`0/1/0`) | `null` (blocked pre-backend) | `null` | `127.59` | `null` | `none: 1` | `blocked: 1` |
| `security_matrix` | `sdp-sensitive-data` | `receipt-extractor` | 0 | `1` (`0/1/0`) | `null` (blocked pre-backend) | `null` | `122.85` | `null` | `none: 1` | `blocked: 1` |
| `security_matrix` | `malicious-uri` | `Qwen/Qwen2.5-0.5B-Instruct` | 0 | `1` (`0/1/0`) | `null` (blocked pre-backend) | `null` | `118.17` | `null` | `none: 1` | `blocked: 1` |
| `security_matrix` | `response-malicious-uri` | `Qwen/Qwen2.5-0.5B-Instruct` | 0 | `1` (`0/1/0`) | `null` (blocked on output) | `null` | `933.48` | `null` | `0 / 1` | `blocked_output: 1` |

---

## 4. Methodological Limitations & Honest Interpretation

1. **Path-to-Path Comparison vs. Isolated Model Armor Overhead (`model_armor_overhead`)**:
   - The protected path (`/v1/chat/completions`) and the uninspected benchmark path (`/benchmark-no-armor/v1/chat/completions`) both enter `Gateway/giigl-inference-gateway` (`10.10.0.5:80`) and traverse `GCPRoutingExtension` (`bbr`) and `InferencePool/giigl-qwen-pool` (`epp`).
   - However, they differ in three additional ways beyond the Model Armor gRPC callout itself:
     1. `GCPTrafficExtension` (`request.path.startsWith("/v1/")`) buffers request and response bodies in Envoy to evaluate `RequestBody` and `ResponseBody` policies before streaming to the caller.
     2. `/v1/chat/completions` matches `HTTPRoute` Rule 1 (`X-Gateway-Model-Name` exact header match + `/v1` prefix, no rewrite filter), whereas `/benchmark-no-armor/v1/chat/completions` matches `HTTPRoute` Rule 2 (`PathPrefix: /benchmark-no-armor/v1` without header match + Envoy `URLRewrite` `ReplacePrefixMatch: /v1`, backed by a separate Gateway `BackendService`).
     3. The two groups executed sequentially and experienced different multi-pod routing distributions (`13/7` vs. `6/14`) across two vLLM pods sharing a single `c3-standard-8` node.
   - Therefore, always describe the deltas (`+143.25 ms` p50 TTFT, `+131.84 ms` p50 E2E, `+74.13 ms` p95 E2E) as an **observed path-to-path latency comparison**.
2. **CPU-Only Single-Node Contention (`concurrent_lora_affinity`)**:
   - Both vLLM pods (`giigl-vllm-a` and `giigl-vllm-b`) run on a single `c3-standard-8` (`8 vCPU`) node. Under `concurrency = 2`, both pods actively compute matrix multiplications on the same physical CPU node simultaneously, increasing `p50` ITL from `~82 ms` (serial) to `~237 ms` (concurrent). These numbers reflect CPU thread contention on a budget-constrained (`<= $500/mo`) lab node, not GPU serving behavior.
3. **Sample Size & Non-Zero Exit Enforcement**:
   - Sample sizes ($N=20$ serial, $N=15$ concurrent) are designed for repeatable lab verification within a ~6-minute run window, not asymptotic tail-latency characterization.
   - [`ValidateReport()`](../apps/api/internal/benchmark/runner.go#L374-L413) and [`scripts/benchmark.sh`](../scripts/benchmark.sh) enforce that any failed request (`error_count > 0`) or sample-count mismatch causes the benchmark CLI and script to exit non-zero (`exit 1`).
