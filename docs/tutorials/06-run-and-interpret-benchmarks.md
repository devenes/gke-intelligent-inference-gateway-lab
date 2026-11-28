# Tutorial 06: Run and Interpret LLM Gateway Benchmarks

## 1. Learning Objectives
By completing this tutorial, you will:
- Understand the 4 benchmark experiments implemented in `apps/api/internal/benchmark/runner.go` (`adapter_comparison`, `model_armor_overhead`, `concurrent_lora_affinity`, `security_matrix`).
- Understand warm-up exclusion, sample size ($N$), concurrency ($c$), `TTFT`, `ITL`, `E2E` latency, throughput (`tokens/sec`), and nearest-rank `p50` / `p95` percentiles.
- Calculate `p50`, `p95`, and `mean` latency deltas directly from the raw JSON benchmark artifacts in `artifacts/benchmarks/bench-20261027-190600/`.
- Understand why comparing `/v1/chat/completions` against `/benchmark-no-armor/v1/chat/completions` is an **observed path-to-path comparison** (`+131.84 ms` p50 E2E, `+74.13 ms` p95 E2E) rather than isolated Model Armor RPC latency alone.

## 2. Required Background Knowledge
- Completion of Tutorials [01](01-explore-the-architecture.md)–[05](05-observe-epp-and-vllm.md).
- Reading [Benchmark Methodology & Interpretation](../benchmark-methodology.md).

## 3. Concepts Explained Before the Lab
- **Why Warm-Up Requests Are Excluded:** The first few requests in a group can experience cold connection setup, Envoy route cache warming, or initial prefix-cache population. In `bench-20261027-190600`, each performance group executes `warmup_count = 3` unrecorded warm-up requests before recording `sample_count = 20` (serial) or `15` (concurrent) measured requests.
- **Why Sequential (`c=1`) and Concurrent (`c=2`) Benchmarks Answer Different Questions:**
  - **Sequential (`c=1`)** measures single-request latency (`TTFT`, `ITL`, `E2E`) when a request does not contend with other in-flight requests.
  - **Concurrent (`c=2`)** forces overlapping in-flight requests so EPP's `lora-affinity-scorer` evaluates non-empty `running_lora_adapters`, while also exposing CPU thread contention across the two vLLM pods sharing a single `8 vCPU` node (`c3-standard-8`).
- **Why `p50` and `p95` Deltas Differ in `model_armor_overhead`:**
  - Nearest-rank percentile index for $N=20$ sorted samples (0-indexed):
    - $\text{idx}_{50} = \lceil 0.50 \times 20 \rceil - 1 = 9$ (10th sample)
    - $\text{idx}_{95} = \lceil 0.95 \times 20 \rceil - 1 = 18$ (19th sample)
  - In `model_armor_overhead.json`:
    - **p50 E2E delta:** $2577.97\text{ ms} - 2446.13\text{ ms} = \mathbf{+131.84\text{ ms}}$ (`+5.39%`)
    - **p95 E2E delta:** $3151.78\text{ ms} - 3077.65\text{ ms} = \mathbf{+74.13\text{ ms}}$ (`+2.41%`)
    - **mean E2E delta:** $2811.24\text{ ms} - 2539.40\text{ ms} = \mathbf{+271.84\text{ ms}}$ (`+10.70%`)

## 4. Prerequisites
- Python 3 and `jq` installed locally.
- Raw benchmark artifacts in `artifacts/benchmarks/bench-20261027-190600/`.

---

## 5. Step-by-Step Hands-On Walkthrough

### Step 1: Inspect the Audited Benchmark Summary Table
View the regenerated Markdown table in [`artifacts/test-results/audit-20261027-200430/03-regenerated-benchmark-summary.md`](../../artifacts/test-results/audit-20261027-200430/03-regenerated-benchmark-summary.md):

```bash
cat artifacts/test-results/audit-20261027-200430/03-regenerated-benchmark-summary.md
```

### Step 2: Recalculate Percentiles & Deltas Directly from Raw `samples` in Python
Run this self-contained Python one-liner to recompute `min`, `p50`, `p95`, `max`, `mean`, and the exact path-to-path deltas from `artifacts/benchmarks/bench-20261027-190600/model_armor_overhead.json`:

```bash
python3 - <<'PY'
import json, math

with open("artifacts/benchmarks/bench-20261027-190600/model_armor_overhead.json") as f:
    rep = json.load(f)

def stats(vals):
    s = sorted(vals)
    n = len(s)
    pct = lambda p: round(s[max(0, min(n - 1, math.ceil((p / 100.0) * n) - 1))], 2)
    return {
        "n": n,
        "min": round(s[0], 2),
        "p50": pct(50),
        "p95": pct(95),
        "max": round(s[-1], 2),
        "mean": round(sum(s) / n, 2),
    }

groups = {}
for g in rep["groups"]:
    ttfts = [x["timings"]["ttft_ms"]["value"] for x in g["samples"]]
    e2es = [x["timings"]["total_duration_ms"]["value"] for x in g["samples"]]
    groups[g["group_id"]] = {"ttft": stats(ttfts), "e2e": stats(e2es), "pods": g["endpoint_distribution"]}
    print(f"Group: {g['group_id']} ({g['label']})")
    print(f"  Pods: {g['endpoint_distribution']}")
    print(f"  TTFT (ms): {groups[g['group_id']]['ttft']}")
    print(f"  E2E  (ms): {groups[g['group_id']]['e2e']}\n")

for metric in ["ttft", "e2e"]:
    print(f"=== {metric.upper()} Path-to-Path Deltas (Protected - Uninspected) ===")
    for k in ["min", "p50", "p95", "max", "mean"]:
        v_p = groups["protected_model_armor"][metric][k]
        v_u = groups["uninspected_benchmark"][metric][k]
        d = round(v_p - v_u, 2)
        print(f"  {k:4s}: {v_p:7.2f} - {v_u:7.2f} = {d:+7.2f} ms ({(d/v_u)*100:+.2f}%)")
PY
```

**Expected Output:**
```text
Group: protected_model_armor (With Model Armor Inspection (/v1/chat/completions))
  Pods: {'giigl-vllm-a-6bcf4b4d89-vz88c': 13, 'giigl-vllm-b-6fd8776fc5-mpj25': 7}
  TTFT (ms): {'n': 20, 'min': 249.28, 'p50': 281.22, 'p95': 510.16, 'max': 522.74, 'mean': 374.12}
  E2E  (ms): {'n': 20, 'min': 2511.14, 'p50': 2577.97, 'p95': 3151.78, 'max': 3172.18, 'mean': 2811.24}

Group: uninspected_benchmark (Controlled Benchmark Path Without Model Armor (/benchmark-no-armor/v1))
  Pods: {'giigl-vllm-a-6bcf4b4d89-vz88c': 6, 'giigl-vllm-b-6fd8776fc5-mpj25': 14}
  TTFT (ms): {'n': 20, 'min': 131.51, 'p50': 137.97, 'p95': 346.41, 'max': 349.45, 'mean': 169.28}
  E2E  (ms): {'n': 20, 'min': 2420.99, 'p50': 2446.13, 'p95': 3077.65, 'max': 3096.09, 'mean': 2539.4}

=== TTFT Path-to-Path Deltas (Protected - Uninspected) ===
  min :  249.28 -  131.51 = +117.77 ms (+89.55%)
  p50 :  281.22 -  137.97 = +143.25 ms (+103.83%)
  p95 :  510.16 -  346.41 = +163.75 ms (+47.27%)
  max :  522.74 -  349.45 = +173.29 ms (+49.59%)
  mean:  374.12 -  169.28 = +204.84 ms (+121.01%)
=== E2E Path-to-Path Deltas (Protected - Uninspected) ===
  min : 2511.14 - 2420.99 =  +90.15 ms (+3.72%)
  p50 : 2577.97 - 2446.13 = +131.84 ms (+5.39%)
  p95 : 3151.78 - 3077.65 =  +74.13 ms (+2.41%)
  max : 3172.18 - 3096.09 =  +76.09 ms (+2.46%)
  mean: 2811.24 - 2539.40 = +271.84 ms (+10.70%)
```

### Step 3: Run the Quick Offline Simulator Test or Reproduce Against the Live Cluster
- To test the benchmark runner and report validator offline (in-process simulator, takes `~2s`):
  ```bash
  cd apps/api && go test -v -run TestRunner ./internal/benchmark && cd ../..
  ```
- To run a fresh live benchmark suite against GKE into a new timestamped directory `artifacts/benchmarks/bench-<timestamp>/` (takes `~6 minutes` on CPU):
  ```bash
  # Optional — only run when you want to generate a new benchmark run:
  # make benchmark
  ```

---

## 6. How to Interpret the Result
1. **Why the Model Armor Comparison Is a Path-to-Path Comparison (`LIMITED` Equivalence):**
   - Both paths use `Gateway/giigl-inference-gateway` (`10.10.0.5:80`), `GCPRoutingExtension` (`bbr`), and `InferencePool/giigl-qwen-pool` (`epp`).
   - However, `/v1/chat/completions` matches `GCPTrafficExtension` (`request.path.startsWith("/v1/")`) and `HTTPRoute` Rule 1 (`X-Gateway-Model-Name` exact match + `/v1`), whereas `/benchmark-no-armor/v1/chat/completions` skips `GCPTrafficExtension` and matches `HTTPRoute` Rule 2 (`URLRewrite` prefix replacement `/benchmark-no-armor/v1` $\to$ `/v1` on a separate Gateway `BackendService`), and the two sequential runs routed `13/7` vs. `6/14` across the two vLLM pods.
   - Therefore, cite `+143.25 ms` (p50 TTFT), `+131.84 ms` (p50 E2E), and `+74.13 ms` (p95 E2E) as **observed path-to-path latency deltas**, not isolated Model Armor gRPC latency alone.
2. **Sample Size & Hardware Context:**
   - Sample sizes of $N=20$ (serial) and $N=15$ (concurrent) on a single `c3-standard-8` CPU node (`8 vCPU`) verify functional behavior and relative path overhead, **not** production GPU capacity or asymptotic tail latency.

## 7. Troubleshooting
- If `cmd/benchmark` exits with code `1` and prints `[benchmark] VALIDATION ERROR`, inspect the generated JSON in `artifacts/benchmarks/<run_id>/` to see which group recorded `error_count > 0` or unexpected block outcomes.

## 8. Cleanup & Safety Considerations
- **Never delete historical benchmark directories** (`artifacts/benchmarks/bench-20261027-190600/` or `bench-20261027-153107/`). Every new run writes to its own timestamped directory.
