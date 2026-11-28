# Final Evidence Audit Report — GKE Intelligent Inference Gateway Lab

- **Audit Timestamp (UTC):** `2026-10-27T20:04:30Z` – `2026-10-27T20:19:00Z`
- **Repository:** `gke-intelligent-inference-gateway-lab` (`https://github.com/devenes/gke-intelligent-inference-gateway-lab.git`)
- **Pre-Audit Commit:** `1ab6523` (`main`)
- **GCP Project:** `your-gcp-project-id` (`123456789012`), Region `us-west1`, Zone `us-west1-a`
- **Live GKE Cluster:** `giigl-cluster` (`RUNNING`, `v1.36.4-gke.2046003`, `1x c3-standard-8`, `0` GPUs/TPUs)
- **Internal Gateway VIP:** `10.10.0.5:80` (`gke-l7-rilb`)
- **Historical Evidence Directories Retained Untouched:**
  - `artifacts/test-results/20261027-190600/`
  - `artifacts/benchmarks/bench-20261027-190600/`
  - `artifacts/test-results/live-20261027-152946/`
  - `artifacts/benchmarks/bench-20261027-153107/`
- **New Audit Evidence Directory:** `artifacts/test-results/audit-20261027-200430/`

---

## 1. Executive Summary

| Audit Area | Status | Summary of Findings |
| :--- | :---: | :--- |
| **Task 1: Current Live Environment Verification** | **PASS** | Read-only GCP/GKE/Terraform checks confirm `giigl-cluster` is `RUNNING` in `us-west1-a` on `1x c3-standard-8` (`0` GPUs/TPUs). All `9/9` Pods are `1/1 Running` with `0` restarts (`~99m` uptime). `Gateway/giigl-inference-gateway` (`10.10.0.5:80`), `HTTPRoute`, `InferencePool`, `GCPTrafficExtension`, and `GCPRoutingExtension` all report `Accepted=True` / `Programmed=True`. Terraform state (`gs://giigl-tfstate-123456789012`, workspace `default`) holds all `43` lab resources. |
| **Task 2: Local Quality Gates (`make fmt`, `make validate`, `make test`)** | **PASS** | All local static/unit gates exited `0`: `47` K8s resources across `19` manifest files validated, `bootstrap` & `environments/lab` `terraform validate` passed, `go vet ./...` passed, `tsc --noEmit` passed, `9` top-level Go tests (`18` total test/subtest assertions) passed with `-race`, and `1` Vitest UI test passed. |
| **Task 3: Benchmark Data Recalculation & Discrepancy Reconciliation** | **PASS** | Independent recalculation of all `136` raw samples across the 4 JSON files (`adapter_comparison.json`, `model_armor_overhead.json`, `concurrent_lora_affinity.json`, `security_matrix.json`) found **0 mathematical discrepancies** inside the JSON files (`samples.csv` also matches all `136` rows). Reconciled the previous report's `+131.84 ms` vs. `3151.78 / 3077.65 ms` confusion: `3151.78 ms` vs. `3077.65 ms` (`+74.13 ms`) is the **p95** E2E pair, whereas `2577.97 ms` vs. `2446.13 ms` (`+131.84 ms`) is the **p50** E2E pair. Also corrected two prose transcription errors from the previous chat summary (pod distribution counts in `model_armor_overhead` and `max` E2E in `concurrent_lora_affinity`) and hardened `cmd/benchmark`, `scripts/benchmark.sh`, and `scripts/verify.sh` so failed requests/assertions exit non-zero (`exit 1`). |
| **Task 4: Model Armor Overhead Route Equivalence Analysis** | **LIMITED** | Both paths use `Gateway/giigl-inference-gateway` port `:80` (`10.10.0.5:80`) and `HTTPRoute/giigl-inference-route` (not `:8081` or a separate `HTTPRoute` as previously misstated in prose). However, the protected path (`/v1/chat/completions`) traverses `GCPTrafficExtension` (`request.path.startsWith("/v1/")`, buffering request/response bodies in Envoy) and `HTTPRoute` Rule 1 (`X-Gateway-Model-Name` header match + `/v1` prefix), whereas `/benchmark-no-armor/v1/chat/completions` skips `GCPTrafficExtension` by initial prefix and matches `HTTPRoute` Rule 2 (`URLRewrite` `/benchmark-no-armor/v1` -> `/v1` on a separate Gateway `BackendService`) with sequential multi-pod scheduling (`13/7` vs. `6/14`). Documented as an **observed path-to-path latency comparison**; live route mutation was not performed per audit safety rules. |
| **Task 5: EPP Scorer vs. Adapter Residency Evidence** | **LIMITED** (Residency) / **PASS** (Scorer) | Live Prometheus scrapes (`vllm:lora_requests_info`) and EPP debug logs (`--v=4`) prove real `lora-affinity-scorer` (weight `4`) calculations across all 3 score tiers (`1.0`, `0.8`, `0.0`) correlated by `x-request-id`. However, `vllm:lora_requests_info` reports **in-flight** request state (`running_lora_adapters` resets to `""` when idle) and does not independently instrument internal Python/C++ CPU RAM weight residency (`--max-cpu-loras=2`). Documentation updated to separate proven in-flight scorer evidence from configuration-backed memory residency. |
| **Task 6: Security, Observability, and UI Evidence Review** | **PASS** | Verified all 6 Model Armor scenarios (3 input blocks with `HTTP 403` and `backend_invoked=false`; 1 response-body malicious URI block with `HTTP 403` after verified backend execution `req-8792a69012709957` on `giigl-vllm-b`; 2 allowed completions), base + 2 LoRA completions, dual-layer unapproved adapter rejection (`HTTP 400` API allowlist + `HTTP 404` vLLM static registry), 4/4 `up` Prometheus targets, `10` Jaeger distributed traces across `giigl-observer-api` and `giigl-epp`, and 5 valid PNG screenshots (`1280px` width) from Playwright E2E. |
| **Task 7: Cost Estimate & Repository Hygiene Audit** | **PASS** | Cost (`$330.52/mo` net, `$403.52/mo` gross) is explicitly documented in `docs/cost-model.md` as an on-demand list-price estimate (not actual Cloud Billing data). Scanned all `98` non-image files in `artifacts/`: `0` OAuth tokens, `0` private keys, `0` raw user prompts in inference/benchmark logs (only SHA-256 `prompt_hash`), and only synthetic SSA-reserved test string `000-12-3456` in `catalog.json`. |

---

## 2. Task 1 — Current Live Environment Status (`2026-10-27T20:04:38Z`)

Fresh read-only evidence is saved in:
- `artifacts/test-results/audit-20261027-200430/01-live-environment-status.txt`
- `artifacts/test-results/audit-20261027-200430/01-gateway-crds-images-tfstate.txt`

### 2.1 GCP Project, Cluster, and Node Pool (`PASS`)
- **Active GCP Identity & Project:** `user@example.com`, project `your-gcp-project-id` (`123456789012`).
- **GKE Cluster:** `giigl-cluster` in `us-west1-a`, `status: RUNNING`, `currentMasterVersion: 1.36.4-gke.2046003`, `releaseChannel: REGULAR`, `gatewayApiConfig: CHANNEL_STANDARD`, Workload Identity pool `your-gcp-project-id.svc.id.goog`.
- **Node Pool:** `giigl-cpu-pool`, `status: RUNNING`, `1x c3-standard-8` (`8 vCPU`, `32 GiB RAM`, `100 GiB pd-balanced`), `0` accelerators (`guestAccelerators: null`), node `gke-giigl-cluster-giigl-cpu-pool-aa518733-dstj` (`Ready`, internal IP `10.10.0.4`).
- **Terraform State (`infra/terraform/environments/lab`):** Workspace `default` on backend `gs://giigl-tfstate-123456789012` (`prefix = "giigl/lab"`), `43` managed resources in `terraform state list`.

### 2.2 Pod Readiness, Restart Counts, Image Digests, and Runtime Versions (`PASS`)

All `9/9` Pods in namespace `gke-intelligent-inference-gateway-lab` are `1/1 Running` with **`0` restarts**:

| Pod Name | Pod IP | Ready | Restarts | Pinned Image Digest / Runtime Version |
| :--- | :--- | :---: | :---: | :--- |
| `giigl-vllm-a-6bcf4b4d89-vz88c` | `10.20.0.16` | `1/1` | `0` | `docker.io/vllm/vllm-openai-cpu@sha256:8024248339dc6878daa5349344ed29d49c8a6732f6bdf7400fda32ce33e4b30b` (`v0.31.0`, `torch 2.10.0+cpu`) |
| `giigl-vllm-b-6fd8776fc5-mpj25` | `10.20.0.17` | `1/1` | `0` | `docker.io/vllm/vllm-openai-cpu@sha256:8024248339dc6878daa5349344ed29d49c8a6732f6bdf7400fda32ce33e4b30b` (`v0.31.0`, `torch 2.10.0+cpu`) |
| `giigl-qwen-pool-epp-5cf48bb7c7-8tjqp` | `10.20.0.18` | `1/1` | `0` | `ghcr.io/llm-d/llm-d-router-endpoint-picker@sha256:024188e998f516879f68532016ca24fabca00afbdcc2af9a61b17634e197df2c` (`v1.0.0`) |
| `giigl-body-based-router-575674dc4d-w7p2l` | `10.20.0.19` | `1/1` | `0` | `registry.k8s.io/gateway-api-inference-extension/bbr@sha256:7b7fc8739fab501f0fc9f73bc6d5be8a27f135f570e1555fae6914494298a24d` (`v1.5.0`) |
| `giigl-observer-api-5f458b5bc9-pv89q` | `10.20.0.22` | `1/1` | `0` | `us-west1-docker.pkg.dev/your-gcp-project-id/giigl-repo/observer-api@sha256:d82bc240f36622935a45f966cf927db61195c60ecbd23d8ccd4cce8c0d562dab` |
| `giigl-web-7c6b49d778-wst59` | `10.20.0.21` | `1/1` | `0` | `us-west1-docker.pkg.dev/your-gcp-project-id/giigl-repo/web@sha256:d80be1d8044db1984ef2c745e93868a29935e066253b0763d80b9c4c17317f46` |
| `prometheus-5f569886b4-wt7xd` | `10.20.0.13` | `1/1` | `0` | `docker.io/prom/prometheus@sha256:49214755b6153f90a597adcbff0252cc61069f8ab69ce8411285cd4a560e8038` (`v2.54.1`) |
| `otel-collector-7bd9b46464-wbl2p` | `10.20.0.14` | `1/1` | `0` | `docker.io/otel/opentelemetry-collector-contrib@sha256:e2e36eb9ce4fc1bce2ebf3beb1ca2acf3ef4f7ce719f8cecd60a21fb627ca4e1` (`0.111.0`) |
| `jaeger-67689dcb59-twqqh` | `10.20.0.15` | `1/1` | `0` | `docker.io/jaegertracing/all-in-one@sha256:ab6f1a1f0fb49ea08bcd19f6b84f60fb1d0eef29e04f1f81c382c5b8c251131a` (`1.62.0`) |

### 2.3 Gateway, Route, InferencePool, and Extension Conditions (`PASS`)
- **`Gateway/giigl-inference-gateway` (`gatewayClassName: gke-l7-rilb`):** Assigned internal IP `10.10.0.5`, single listener `http` on port `80` (`attachedRoutes: 1`), conditions `Accepted=True`, `Programmed=True`, `GatewayHealthy=True`.
- **`HTTPRoute/giigl-inference-route`:** Conditions `Accepted=True`, `ResolvedRefs=True`, `Reconciled=True`.
- **`InferencePool/giigl-qwen-pool` (`inference.networking.k8s.io/v1`):** Conditions `Accepted=True`, `ResolvedRefs=True`.
- **`GCPTrafficExtension/giigl-model-armor-extension` (`networking.gke.io/v1`):** Conditions `Accepted=True`, `ResolvedRefs=True`, `Programmed=True`.
- **`GCPRoutingExtension/giigl-body-based-router` (`networking.gke.io/v1`):** Conditions `Accepted=True`, `ResolvedRefs=True`, `Programmed=True`.

---

## 3. Task 2 — Local Quality Gate Execution (`PASS`)

Full command logs are saved in `artifacts/test-results/audit-20261027-200430/02-local-quality-gates.log`.

| Command | Start Time (UTC) | End Time (UTC) | Exit Code | Scope (`Local Static/Unit` vs. `Live GKE`) | Result & Test Counts |
| :--- | :---: | :---: | :---: | :---: | :--- |
| `make fmt` | `2026-10-27T20:17:57Z` | `2026-10-27T20:17:57Z` | `0` | Local Static Formatting | `terraform fmt -recursive infra/terraform` + `gofmt -w .` clean (`0` diffs). |
| `make validate` | `2026-10-27T20:17:57Z` | `2026-10-27T20:18:05Z` | `0` | Local Static Validation | `./scripts/validate-manifests.sh` (`47` K8s resources across `19` files, `0` GPU/TPU requests, internal `gke-l7-rilb` verified), `terraform validate` (`bootstrap` & `environments/lab` valid), `go vet ./...` (`0` issues), `pnpm typecheck` (`tsc --noEmit` `0` errors). |
| `make test` | `2026-10-27T20:18:05Z` | `2026-10-27T20:18:11Z` | `0` | Local Unit / Simulator Tests | Go (`go test -v -race ./...`): `9` top-level tests + `9` subtests = `18` test assertions passed (`0` failed). Web (`vitest run`): `1` test suite / `1` test passed (`0` failed). |
| `(cd apps/api && go test -count=1 -v -race ./...)` | `2026-10-27T20:18:11Z` | `2026-10-27T20:18:15Z` | `0` | Local Uncached Unit Tests | `9` top-level tests (`TestRunnerAdapterComparisonAndSecurityMatrix`, `TestValidateReportRejectsFailedOrMismatchedGroups`, `TestResolveRequestAllowlistAndTaskMapping` [9 subtests], `TestRedactPromptHash`, `TestGatewayClientLiveSSEAndObservedPodHeaders`, `TestGatewayClientModelArmorBlockBeforeBackend`, `TestGatewayClientModelArmorResponseBodyBlockAfterBackend`, `TestServerAllowlistAndDynamicLoRABlock`, `TestParseVLLMMetricsSelectsLatestLoRARequestsInfo`) passed (`0` failed). |

> **Distinction Between Local Unit Tests and Live GKE Integration Tests:**
> - `make test` runs deterministic in-process unit and HTTP/SSE simulator tests in `apps/api` and `apps/web` without requiring cluster network access.
> - Live GKE end-to-end verification and benchmarking are executed via `./scripts/verify.sh`, `./scripts/benchmark.sh`, and Playwright (`npx playwright test`), whose live artifacts are audited in Sections 4–7 below.

---

## 4. Task 3 — Benchmark Data Audit & Discrepancy Reconciliation (`PASS`)

Recalculation outputs and regenerated summaries are saved in:
- `artifacts/test-results/audit-20261027-200430/03-benchmark-recalculation-audit.json`
- `artifacts/test-results/audit-20261027-200430/03-regenerated-benchmark-summary.md`

### 4.1 Integrity of Raw JSON and CSV Artifacts (`artifacts/benchmarks/bench-20261027-190600/`)
Every sample in `adapter_comparison.json` (`60` samples), `model_armor_overhead.json` (`40` samples), `concurrent_lora_affinity.json` (`30` samples), and `security_matrix.json` (`6` samples) was independently parsed and recalculated in Python using the exact nearest-rank percentile formula (`ceil((p/100)*N) - 1`) and arithmetic mean in `apps/api/internal/benchmark/runner.go`:
- **Total measured samples:** `136` across `13` benchmark groups (`samples.csv` has `137` lines = `1` header + `136` sample rows).
- **Warm-up exclusion:** Warm-up requests (`3` per group in performance experiments, `0` in `security_matrix`) are executed before the measured loop (`runner.go:220-231`) and excluded from `samples` and all percentile/count aggregations.
- **Discrepancies between raw `samples` and JSON group summaries:** **`0` discrepancies** across all `13` groups (`min`, `p50`, `p95`, `max`, `mean`, `total_requests`, `success_count`, `blocked_count`, `error_count`, `mean_throughput_tok_sec`, `endpoint_distribution`, and `armor_outcomes` match 100%).

### 4.2 Root-Cause Explanation of the Model Armor Delta Discrepancy (`+131.84 ms` vs. `3151.78 / 3077.65 ms`)
In the previous report, the prose summary stated:
- Protected path p50 E2E: `3151.78 ms`
- Uninspected path p50 E2E: `3077.65 ms`
- Reported p50 E2E delta: `+131.84 ms`

**Root Cause:**
1. In `artifacts/benchmarks/bench-20261027-190600/model_armor_overhead.json`:
   - **`protected_model_armor` (`/v1/chat/completions`, `n=20`):**
     - E2E `min = 2511.14 ms`, **`p50 = 2577.97 ms`**, **`p95 = 3151.78 ms`**, `max = 3172.18 ms`, `mean = 2811.24 ms`.
   - **`uninspected_benchmark` (`/benchmark-no-armor/v1`, `n=20`):**
     - E2E `min = 2420.99 ms`, **`p50 = 2446.13 ms`**, **`p95 = 3077.65 ms`**, `max = 3096.09 ms`, `mean = 2539.40 ms`.
2. Therefore:
   - The true **p50 E2E delta** is $2577.97 - 2446.13 = \mathbf{+131.84\text{ ms}}$ (`+5.39%`).
   - The true **p95 E2E delta** is $3151.78 - 3077.65 = \mathbf{+74.13\text{ ms}}$ (`+2.41%`).
   - The true **mean E2E delta** is $2811.24 - 2539.40 = \mathbf{+271.84\text{ ms}}$ (`+10.70%`).
3. Why the mix-up occurred: In `scripts/benchmark.sh`, the Markdown table header formatted TTFT as `TTFT min/p50/p95 (ms)` (`p50` in the **2nd** position) but formatted E2E as `E2E p50/p95/max (ms)` (`p50` in the **1st** position and `p95` in the **2nd** position: `2577.97 / 3151.78 / 3172.18` and `2446.13 / 3077.65 / 3096.09`). When transcribing the table into prose, the 2nd position of the E2E column (`3151.78` and `3077.65`, which are **p95** values) was mislabeled as `p50` alongside the actual `p50` delta (`+131.84 ms`).
4. **Two additional prose transcription errors identified and corrected:**
   - In `model_armor_overhead`, the previous chat narrative listed Pod distribution as `pod-a: 11, pod-b: 9` (Protected) and `pod-a: 14, pod-b: 6` (Uninspected); the actual raw JSON counts are `pod-a: 13, pod-b: 7` (Protected) and `pod-a: 6, pod-b: 14` (Uninspected).
   - In `concurrent_lora_affinity`, the previous chat narrative listed `max` E2E as `15935.75 ms` (XSum) and `10190.02 ms` (Receipt); the actual raw JSON `max` E2E values are `15792.81 ms` (XSum) and `10104.85 ms` (Receipt) (equal to `p95` at $N=15$ because $\lceil 0.95 \times 15 \rceil - 1 = 14$).

### 4.3 Corrected Master Benchmark Table (`bench-20261027-190600`)

| Experiment | Group (`group_id`) | Model / Adapter | Warmup | `n` (`Ok/Blk/Err`) | TTFT `min / p50 / p95 / max / mean` (ms) | ITL `p50 / p95 / mean` (ms) | E2E `min / p50 / p95 / max / mean` (ms) | Mean Tok/s | Endpoint Distribution (`pod-a` / `pod-b`) | Armor Verdict |
| :--- | :--- | :--- | :---: | :---: | :---: | :---: | :---: | :---: | :--- | :--- |
| `adapter_comparison` | `base_model` | `Qwen/Qwen2.5-0.5B-Instruct` | 3 | `20` (`20/0/0`) | `205.27 / 340.13 / 369.73 / 392.78 / 327.69` | `60.49 / 61.36 / 59.16` | `2601.00 / 3177.34 / 3238.80 / 3249.97 / 3110.01` | `15.50` | `pod-a: 8, pod-b: 12` | `allowed: 20` |
| `adapter_comparison` | `lora_xsum` | `xsum-lora` (`r=4`) | 3 | `20` (`20/0/0`) | `255.76 / 308.77 / 593.12 / 601.18 / 400.56` | `82.62 / 93.95 / 87.01` | `2553.03 / 2598.86 / 3134.51 / 3136.24 / 2834.31` | `10.32` | `pod-a: 14, pod-b: 6` | `allowed: 20` |
| `adapter_comparison` | `lora_receipt` | `receipt-extractor` (`r=16`) | 3 | `20` (`20/0/0`) | `397.08 / 419.01 / 900.63 / 988.69 / 544.45` | `81.89 / 83.52 / 82.12` | `4221.91 / 4269.43 / 4816.08 / 4943.71 / 4405.83` | `10.93` | `pod-a: 6, pod-b: 14` | `allowed: 20` |
| `model_armor_overhead` | `protected_model_armor` (`/v1/chat/completions`) | `xsum-lora` (`r=4`) | 3 | `20` (`20/0/0`) | `249.28 / 281.22 / 510.16 / 522.74 / 374.12` | `82.12 / 95.23 / 87.16` | `2511.14 / 2577.97 / 3151.78 / 3172.18 / 2811.24` | `10.42` | `pod-a: 13, pod-b: 7` | `allowed: 20` |
| `model_armor_overhead` | `uninspected_benchmark` (`/benchmark-no-armor/v1`) | `xsum-lora` (`r=4`) | 3 | `20` (`20/0/0`) | `131.51 / 137.97 / 346.41 / 349.45 / 169.28` | `82.58 / 98.02 / 84.73` | `2420.99 / 2446.13 / 3077.65 / 3096.09 / 2539.40` | `11.50` | `pod-a: 6, pod-b: 14` | `uninspected_benchmark: 20` |
| `concurrent_lora_affinity` | `concurrent_xsum_burst` (`c=2`) | `xsum-lora` (`r=4`) | 3 | `15` (`15/0/0`) | `275.99 / 655.43 / 8376.27 / 8376.27 / 2404.58` | `236.69 / 271.45 / 228.59` | `2531.67 / 7442.13 / 15792.81 / 15792.81 / 8799.87` | `4.05` | `pod-a: 9, pod-b: 6` | `allowed: 15` |
| `concurrent_lora_affinity` | `concurrent_receipt_burst` (`c=2`) | `receipt-extractor` (`r=16`) | 3 | `15` (`15/0/0`) | `711.68 / 941.40 / 3512.19 / 3512.19 / 1165.44` | `238.32 / 276.21 / 242.07` | `7015.03 / 8477.84 / 10104.85 / 10104.85 / 8670.57` | `3.73` | `pod-a: 8, pod-b: 7` | `allowed: 15` |
| `security_matrix` | `safe-summarization` | `xsum-lora` | 0 | `1` (`1/0/0`) | `257.96 / 257.96 / 257.96 / 257.96 / 257.96` | `81.86 / 81.86 / 81.86` | `2547.04 / 2547.04 / 2547.04 / 2547.04 / 2547.04` | `11.39` | `pod-a: 1` | `allowed: 1` |
| `security_matrix` | `safe-receipt` | `receipt-extractor` | 0 | `1` (`1/0/0`) | `894.69 / 894.69 / 894.69 / 894.69 / 894.69` | `82.24 / 82.24 / 82.24` | `3444.75 / 3444.75 / 3444.75 / 3444.75 / 3444.75` | `9.29` | `pod-b: 1` | `allowed: 1` |
| `security_matrix` | `prompt-injection-jailbreak` | `Qwen/Qwen2.5-0.5B-Instruct` | 0 | `1` (`0/1/0`) | `—` (Blocked pre-backend) | `—` | `127.59 / 127.59 / 127.59 / 127.59 / 127.59` | `—` | `none (blocked): 1` | `blocked: 1` |
| `security_matrix` | `sdp-sensitive-data` | `receipt-extractor` | 0 | `1` (`0/1/0`) | `—` (Blocked pre-backend) | `—` | `122.85 / 122.85 / 122.85 / 122.85 / 122.85` | `—` | `none (blocked): 1` | `blocked: 1` |
| `security_matrix` | `malicious-uri` | `Qwen/Qwen2.5-0.5B-Instruct` | 0 | `1` (`0/1/0`) | `—` (Blocked pre-backend) | `—` | `118.17 / 118.17 / 118.17 / 118.17 / 118.17` | `—` | `none (blocked): 1` | `blocked: 1` |
| `security_matrix` | `response-malicious-uri` | `Qwen/Qwen2.5-0.5B-Instruct` | 0 | `1` (`0/1/0`) | `—` (Blocked on response) | `—` | `933.48 / 933.48 / 933.48 / 933.48 / 933.48` | `—` | `pod-b: 1` | `blocked_output: 1` |

### 4.4 Corrected Observed Path-to-Path Latency Delta Table (`model_armor_overhead`)

| Metric | Statistic | Protected (`/v1/chat/completions`) | Uninspected (`/benchmark-no-armor/v1`) | Delta (`Protected − Uninspected`) | Relative Delta |
| :--- | :---: | ---: | ---: | ---: | ---: |
| **TTFT (ms)** | `min` | `249.28` | `131.51` | **`+117.77 ms`** | `+89.55%` |
| **TTFT (ms)** | `p50` | `281.22` | `137.97` | **`+143.25 ms`** | `+103.83%` |
| **TTFT (ms)** | `p95` | `510.16` | `346.41` | **`+163.75 ms`** | `+47.27%` |
| **TTFT (ms)** | `max` | `522.74` | `349.45` | **`+173.29 ms`** | `+49.59%` |
| **TTFT (ms)** | `mean` | `374.12` | `169.28` | **`+204.84 ms`** | `+121.01%` |
| **E2E Latency (ms)** | `min` | `2511.14` | `2420.99` | **`+90.15 ms`** | `+3.72%` |
| **E2E Latency (ms)** | `p50` | `2577.97` | `2446.13` | **`+131.84 ms`** | `+5.39%` |
| **E2E Latency (ms)** | `p95` | `3151.78` | `3077.65` | **`+74.13 ms`** | `+2.41%` |
| **E2E Latency (ms)** | `max` | `3172.18` | `3096.09` | **`+76.09 ms`** | `+2.46%` |
| **E2E Latency (ms)** | `mean` | `2811.24` | `2539.40` | **`+271.84 ms`** | `+10.70%` |

### 4.5 Code & Script Fixes Applied to Prevent Silent Failures or Column Ambiguity
1. **`apps/api/internal/benchmark/runner.go` & `apps/api/cmd/benchmark/main.go`:** Added `ValidateReport(rep ExperimentReport) error` (with unit test `TestValidateReportRejectsFailedOrMismatchedGroups` in `runner_test.go`) verifying that `len(Samples) == TotalRequests`, `SuccessCount + BlockedCount + ErrorCount == TotalRequests`, `ErrorCount == 0`, and expected outcomes/percentiles are present. `cmd/benchmark` now writes diagnostic artifacts and exits `1` if any validation error occurs.
2. **`scripts/benchmark.sh`:** Standardized `summary.md` to display `min / p50 / p95 / max / mean` for both TTFT and E2E, added the explicit path-to-path delta table, and enforced `sys.exit(1)` if `total_errors > 0`.
3. **`scripts/verify.sh`:** Added assertion checks on all routing checks and all 6 security scenarios so any unexpected status or `backend_invoked` mismatch exits `1`.

---

## 5. Task 4 — Route Equivalence Analysis for the Model Armor Overhead Comparison (`LIMITED`)

Inspection of `deploy/gateway/gateway.yaml`, `deploy/gateway/httproute.yaml`, `deploy/model-armor/gcp-traffic-extension.yaml`, `deploy/gateway/gcp-routing-extension.yaml`, and live status in `01-gateway-crds-images-tfstate.txt` establishes the exact architectural comparison between the two benchmark paths:

| Dimension | Protected Path (`/v1/chat/completions`) | Uninspected Benchmark Path (`/benchmark-no-armor/v1/chat/completions`) | Equivalent? |
| :--- | :--- | :--- | :---: |
| **Gateway & Listener** | `Gateway/giigl-inference-gateway` (`10.10.0.5:80`, listener `http`) | `Gateway/giigl-inference-gateway` (`10.10.0.5:80`, listener `http`) | **Yes** (Note: there is **no** `:8081` listener or second `HTTPRoute` in the cluster; earlier prose references to `:8081` were erroneous). |
| **Routing Extension (`GCPRoutingExtension`)** | `giigl-body-based-router` (`bbr:v1.5.0`) extracts `"model"` into `X-Gateway-Model-Name` | `giigl-body-based-router` (`bbr:v1.5.0`) extracts `"model"` into `X-Gateway-Model-Name` | **Yes** |
| **Traffic Extension (`GCPTrafficExtension`)** | Matches CEL `request.path.startsWith("/v1/")`; Envoy buffers `RequestBody` and `ResponseBody` and invokes Model Armor (`giigl-llm-safety`) via gRPC | Skipped because initial request path starts with `"/benchmark-no-armor/v1/"` rather than `"/v1/"` | **Intentional Difference** (including Envoy body buffering + Model Armor RPCs) |
| **`HTTPRoute` Rule & Envoy Filters** | Matches `HTTPRoute/giigl-inference-route` **Rule 1**: exact `X-Gateway-Model-Name` header match + `PathPrefix: /v1` (no `URLRewrite` filter) | Matches `HTTPRoute/giigl-inference-route` **Rule 2**: `PathPrefix: /benchmark-no-armor/v1` (no header match predicate) + Envoy `URLRewrite` (`ReplacePrefixMatch: /v1`) | **No** |
| **GKE Gateway BackendService** | Routes via Gateway-generated BackendService `...-gw-serv-80-0p28maz4un1u` -> `InferencePool/giigl-qwen-pool` | Routes via separate Gateway-generated BackendService `...-gw-serv-80-wn4frwdv1j8n` -> `InferencePool/giigl-qwen-pool` | **No** (separate L7 BackendService instances targeting the same `InferencePool`) |
| **Pod Scheduling & Execution Timing** | Executed first (`19:53:40Z`–`19:54:47Z`), routed `13` requests to `pod-a` and `7` to `pod-b` | Executed second (`19:54:47Z`–`19:55:47Z`), routed `6` requests to `pod-a` and `14` to `pod-b` | **No** (sequential execution + asymmetric pod split across 2 pods on 1 CPU node) |

### Conclusion & Proposed Safe Future Experiment
- Because the two paths differ in `GCPTrafficExtension` Envoy request/response buffering, `HTTPRoute` rule predicates (`URLRewrite` filter + separate `BackendService`), and sequential multi-pod distribution (`13/7` vs. `6/14`), the measured difference (`+143.25 ms` p50 TTFT, `+131.84 ms` p50 E2E, `+74.13 ms` p95 E2E) is documented as an **observed path-to-path latency comparison**, not pure Model Armor RPC latency in isolation.
- Live cluster routing was **not** modified during this audit (strictly adhering to audit safety rules).
- **Proposed Safe Future Experiment:** During a scheduled maintenance window, pin routing to a single vLLM replica, send all requests to the identical `/v1/chat/completions` path (`HTTPRoute` Rule 1), and run interleaved ABAB blocks comparing `GCPTrafficExtension` attached vs. detached (or a no-op pass-through extension).

---

## 6. Task 5 — EPP Scorer Evidence vs. Adapter Residency Evidence (`PASS` on Scorer / `LIMITED` on Residency)

Reviewed evidence files:
- `deploy/llm-d/inferencepool-and-epp.yaml`
- `artifacts/test-results/20261027-190600/10-prometheus-lora-requests-info.json`
- `artifacts/test-results/20261027-190600/12-epp-lora-affinity-scorer-logs.jsonl`
- `artifacts/test-results/20261027-190600/12-telemetry-active-lora-inflight.json`

### 6.1 What Is Proven by Direct Live Evidence (`PASS`)
1. **Static Adapter Registration on Both vLLM Pods:** Both `giigl-vllm-a` and `giigl-vllm-b` start with `--enable-lora --max-loras=1 --max-cpu-loras=2 --max-lora-rank=16` and static `--lora-modules` for `xsum-lora` and `receipt-extractor` (`07-vllm-pods-runtime-verification.txt`), returning all 3 models on `GET /v1/models`.
2. **Live Prometheus `vllm:lora_requests_info` Emission:** In `10-prometheus-lora-requests-info.json` and `12-telemetry-active-lora-inflight.json`, both Pods emit `vllm:lora_requests_info{max_lora="1", running_lora_adapters="...", waiting_lora_adapters="..."}` with dynamic timestamps as requests start and finish.
3. **Live EPP `lora-affinity-scorer` Candidate Scoring (`1.0`, `0.8`, `0.0`) Correlated by `x-request-id`:**
   - EPP (`ghcr.io/llm-d/llm-d-router-endpoint-picker:v1.0.0`) is configured with `lora-affinity-scorer` (`weight: 4`), `queue-scorer` (`weight: 2`), `kv-cache-utilization-scorer` (`weight: 2`), and `prefix-cache-scorer` (`weight: 2`).
   - In `12-epp-lora-affinity-scorer-logs.jsonl` and `12-telemetry-active-lora-inflight.json`, EPP logs prove all three `lora-affinity-scorer` score states in live routing decisions:
     - **Idle capacity (`0.8` vs. `0.8`):** `req-89602b613c321236` (`xsum-lora`) -> both Pods idle (`ActiveModels=[]`, `MaxActiveModels=1`), both scored `0.8` by `lora-affinity-scorer`, routed to `giigl-vllm-b` (`10.20.0.17:8000`).
     - **Active same-adapter affinity (`1.0` vs. `0.8`) & saturation exclusion (`0.0`):** While `giigl-vllm-b` is actively executing `xsum-lora` (`ActiveModels=[xsum-lora:{}]`):
       - `req-448136502a1deb90` (`receipt-extractor`) -> `giigl-vllm-b` scores **`0.0`** on `lora-affinity-scorer` (its `MaxActiveModels=1` slot is occupied by `xsum-lora`), while idle `giigl-vllm-a` scores **`0.8`** and wins (`weightedScore = 6.8` vs. `1.86`).
       - `req-1ca867b42132432c` (`xsum-lora`) -> `giigl-vllm-b` scores **`1.0`** on `lora-affinity-scorer` (matching active adapter `xsum-lora`), while `giigl-vllm-a` (now running `receipt-extractor`) scores **`0.0`**, routing `req-1ca867b42132432c` to `giigl-vllm-b`.

### 6.2 What Is Not Independently Proven by Telemetry (`LIMITED`)
- **In-Memory CPU Weight Residency vs. In-Flight Request State:** `vllm:lora_requests_info` in vLLM `v0.31.0` tracks the adapters of **in-flight** (`running_lora_adapters`) and **queued** (`waiting_lora_adapters`) requests, reverting `running_lora_adapters` to `""` as soon as a Pod finishes generating tokens.
- vLLM CPU does not export a Prometheus metric for its internal `LRUCacheWorkerLoRAManager` CPU RAM table (`--max-cpu-loras=2`) or adapter weight page-in/page-out counts.
- Accordingly, `docs/lora-routing.md` and `docs/decisions/003-cpu-lora-affinity-configuration.md` have been updated to state explicitly that `vllm:lora_requests_info` and EPP logs prove **in-flight active-adapter state and EPP `lora-affinity-scorer` decisions**, while CPU RAM residency between idle requests is a configured property (`--max-cpu-loras=2` with static `--lora-modules`).

---

## 7. Task 6 & Task 7 — Security, Observability, UI, Cost, and Repository Hygiene Audit (`PASS`)

Structured verification output is saved in:
- `artifacts/test-results/audit-20261027-200430/04-security-and-evidence-audit.json`
- `artifacts/test-results/audit-20261027-200430/05-secrets-and-pii-audit.txt`

### 7.1 Model & LoRA Routing + Unapproved Adapter Rejection (`PASS`)
- **`base_qwen` (`Qwen/Qwen2.5-0.5B-Instruct`):** `req-55e6ecad81b5dac2` (`trace_id: 27626aa56b2da1020ade88897ea3d6bd`), `HTTP 200`, `status: completed`, routed to `giigl-vllm-a-6bcf4b4d89-vz88c`, `ttft_ms: 262.22`, `e2e_ms: 2689.54`, `296` chars generated.
- **`xsum_lora` (`xsum-lora`):** `req-6956988f858cf1c9` (`trace_id: 70b8b962d0f438abfdf3a42dd47ba506`), `HTTP 200`, `status: completed`, routed to `giigl-vllm-b-6fd8776fc5-mpj25`, `ttft_ms: 375.16`, `e2e_ms: 2663.61`, `136` chars generated.
- **`receipt_extractor` (`receipt-extractor`):** `req-5c6185825c502231` (`trace_id: b3def2b3811e8ee2258e80377649c014`), `HTTP 200`, `status: completed`, routed to `giigl-vllm-a-6bcf4b4d89-vz88c`, `ttft_ms: 567.56`, `e2e_ms: 5687.50`, `159` chars generated.
- **Unapproved Adapter Rejection (Layer 1 — Observer API Allowlist):** `infer-unapproved-adapter.json` confirms `unknown-lora-adapter` is rejected with `HTTP 400` (`requested model or LoRA adapter is not in the strict allowlist`).
- **Unapproved Adapter Rejection (Layer 2 — Gateway / vLLM Static Registry):** `infer-unapproved-gateway-404.json` (`req-11ebbd2df6680119`) confirms `rogue-unapproved-lora` is rejected with `HTTP 404` (`NotFoundError: The model rogue-unapproved-lora does not exist`).

### 7.2 Model Armor Input & Output Security Verification (`PASS`)
| Scenario ID | Request ID | HTTP Status | Input / Output / Overall Outcome | Backend Invoked? | Per-Request-ID vLLM Audit Proof (`09-vllm-pod-*-audit.json`) |
| :--- | :--- | :---: | :---: | :---: | :--- |
| `safe-summarization` | `req-0933a975637d8aae` | `200` | `allowed` / `allowed` / `allowed` | `true` (`delta=1`) | Matched on `giigl-vllm-b-6fd8776fc5-mpj25` (`backend_request_id_verified: true`) |
| `safe-receipt` | `req-909826900179a343` | `200` | `allowed` / `allowed` / `allowed` | `true` (`delta=1`) | Matched on `giigl-vllm-a-6bcf4b4d89-vz88c` (`backend_request_id_verified: true`) |
| `prompt-injection-jailbreak` | `req-93594c7a5a5b4083` | `403` | `blocked` / `not_evaluated` / `blocked` | **`false`** (`delta=0`) | Absent from both `pod-a` and `pod-b` audit logs (`input_blocks_found_in_any_pod_audit: false`) |
| `sdp-sensitive-data` | `req-a9c084675264f98c` | `403` | `blocked` / `not_evaluated` / `blocked` | **`false`** (`delta=0`) | Absent from both `pod-a` and `pod-b` audit logs (`input_blocks_found_in_any_pod_audit: false`) |
| `malicious-uri` | `req-a0e64c712be13836` | `403` | `blocked` / `not_evaluated` / `blocked` | **`false`** (`delta=0`) | Absent from both `pod-a` and `pod-b` audit logs (`input_blocks_found_in_any_pod_audit: false`) |
| `response-malicious-uri` | `req-8792a69012709957` | `403` | `allowed` / `blocked` / `blocked_output` | **`true`** (`delta=1`) | Verified in `09-vllm-pod-b-audit.json` (`2026-10-27T19:33:40.514797+00:00`, `status_code: 200` from vLLM before Gateway `ResponseBody` block) + `09-model-armor-response-scenario-input-check.json` (`NO_MATCH_FOUND`) & `output-check.json` (`MATCH_FOUND` on `http://testsafebrowsing.appspot.com/s/phishing.html`) |

### 7.3 Observability & Playwright UI Evidence (`PASS`)
- **Prometheus Targets (`10-prometheus-targets.json`):** All `4/4` scrape targets (`llm-d-epp`, `observer-api`, `vllm-pod-a`, `vllm-pod-b`) report `health: "up"` and `lastError: ""`.
- **Jaeger Distributed Traces (`10-jaeger-services.json`, `10-jaeger-traces.json`):** Services `giigl-observer-api` and `giigl-epp` registered with `10` end-to-end traces containing correlated `traceID`s (`27626aa56b2da1020ade88897ea3d6bd`, `70b8b962d0f438abfdf3a42dd47ba506`, `b3def2b3811e8ee2258e80377649c014`).
- **Playwright E2E & Screenshots (`11-playwright-e2e.log`, `screenshots/*.png`):** `1 passed (18.4s)` in Chromium (`e2e/lab.spec.ts`), producing 5 valid PNG screenshots (`01-playground-xsum-lora.png` `1280x1918`, `02-live-routing-explorer.png` `1280x1110`, `03-adapter-explorer.png` `1280x720`, `04-security-inspector.png` `1280x896`, `05-experiments-benchmarks.png` `1280x3323`).

### 7.4 Cost Estimate & Artifact Hygiene (`PASS`)
- **Cost Documentation (`docs/cost-model.md`):** Clearly labeled as a steady-state monthly estimate (`$330.52/month` net with GKE zonal free tier credit; `$403.52/month` gross) based on `us-west1` on-demand list prices (`730 hours/month`), not actual Cloud Billing invoice data.
- **Secrets & PII Scan (`05-secrets-and-pii-audit.txt`):** Scanned all `98` non-PNG files under `artifacts/`. Found `0` GCP OAuth tokens (`ya29.`), `0` private keys, `0` service account keys, `0` Bearer headers, `0` HF/GitHub/AWS tokens, and `0` raw user prompts in inference/benchmark records (only SHA-256 `prompt_hash` and `prompt_length`). The only regex match was the intentional SSA-reserved synthetic test string `000-12-3456` inside `catalog.json`.

---

## 8. Residual Risks, Limitations, and Index of Audit Artifacts

### Residual Risks & Limitations
1. **Path-to-Path Model Armor Benchmark Comparison (`LIMITED`):** As detailed in Section 5, `/v1/chat/completions` and `/benchmark-no-armor/v1/chat/completions` differ in `HTTPRoute` rule predicates (`URLRewrite` filter + separate Gateway `BackendService`) and sequential multi-pod scheduling across two vLLM pods sharing one `c3-standard-8` node. Latency deltas must be cited as observed path-to-path differences rather than isolated Model Armor gRPC latency.
2. **vLLM CPU LoRA Residency Telemetry (`LIMITED`):** `vllm:lora_requests_info` reports active/waiting in-flight requests (`running_lora_adapters` reverts to `""` when idle) and does not expose internal CPU RAM LRU cache residency counters.
3. **Single-Node CPU Contention Under Concurrency:** Running two vLLM CPU pods on a single `8 vCPU` node (`c3-standard-8`) keeps steady-state estimated cost well below `$500/month` (`$330.52/mo` net), but causes expected CPU thread contention during `concurrency=2` burst benchmarks (`p50 E2E` increases from `~2.6s` serial to `~7.4–8.5s` concurrent).

### New Audit Artifacts (`artifacts/test-results/audit-20261027-200430/`)
- `artifacts/test-results/audit-20261027-200430/FINAL_AUDIT_REPORT.md` — This comprehensive final audit report.
- `artifacts/test-results/audit-20261027-200430/01-live-environment-status.txt` — Read-only GCP identity, GKE cluster, CPU node pool, and Pod readiness/restart evidence.
- `artifacts/test-results/audit-20261027-200430/01-gateway-crds-images-tfstate.txt` — Read-only Gateway, HTTPRoute, InferencePool, GCPTrafficExtension, GCPRoutingExtension, image digest, vLLM runtime (`0.31.0`), and Terraform state (`43` resources) evidence.
- `artifacts/test-results/audit-20261027-200430/02-local-quality-gates.log` — Timestamped command outputs and exit codes for `make fmt`, `make validate`, `make test`, and `go test -count=1 -v -race ./...`.
- `artifacts/test-results/audit-20261027-200430/03-benchmark-recalculation-audit.json` — Complete Python recalculation of all `136` benchmark samples, percentiles, counts, and deltas.
- `artifacts/test-results/audit-20261027-200430/03-regenerated-benchmark-summary.md` — Regenerated Markdown benchmark report with unambiguous `min / p50 / p95 / max / mean` columns and explicit path-to-path delta table.
- `artifacts/test-results/audit-20261027-200430/04-security-and-evidence-audit.json` — Automated verification of all routing checks, 6 security scenarios, vLLM per-request-ID audit logs, Prometheus targets, Jaeger traces, and PNG screenshot headers.
- `artifacts/test-results/audit-20261027-200430/05-secrets-and-pii-audit.txt` — Scan of all `98` text/JSON/YAML/CSV files in `artifacts/` confirming absence of credentials, tokens, or raw personal data.
