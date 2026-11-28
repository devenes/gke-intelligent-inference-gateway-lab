# Tutorial 05: Observe `llm-d` EPP Scoring, vLLM Metrics, and Jaeger Traces

## 1. Learning Objectives
By completing this tutorial, you will:
- Understand the role of the **`llm-d` Endpoint Picker (`epp:v1.0.0`)** and its four configured scorers (`lora-affinity-scorer` weight `4`, `queue-scorer` weight `2`, `kv-cache-utilization-scorer` weight `2`, `prefix-cache-scorer` weight `2`).
- Inspect Prometheus targets and query `vllm:lora_requests_info`.
- Examine EPP `--v=4` structured logs to see how `lora-affinity-scorer` produces `1.0`, `0.8`, and `0.0` candidate scores under concurrent load.
- Correlate `x-giigl-request-id` and W3C `traceparent` (`trace_id`) across the Observer API, EPP logs, vLLM `/giigl/audit/requests`, and Jaeger distributed traces.
- Understand why `vllm:lora_requests_info` proves **in-flight active-adapter scoring**, not internal CPU RAM weight residency between idle requests.

## 2. Required Background Knowledge
- Completion of [Tutorial 03](03-run-lora-inference.md) and [Tutorial 04](04-explore-model-armor.md).
- Reading [LoRA-Aware Routing](../architecture/lora-aware-routing.md) and [Observability Architecture](../architecture/observability.md).

## 3. Concepts Explained Before the Lab
- **Why `vllm:lora_requests_info` Is Empty (`running_lora_adapters=""`) When Idle:**
  - In vLLM (`v0.31.0`), `vllm:lora_requests_info` is a Prometheus Gauge whose value is set to the current Unix timestamp for the label tuple `(max_lora, running_lora_adapters, waiting_lora_adapters)` at each engine step.
  - When a Pod is actively executing an `xsum-lora` request, it emits `vllm:lora_requests_info{max_lora="1", running_lora_adapters="xsum-lora", waiting_lora_adapters=""} 1.79313e+09`.
  - As soon as that request completes, vLLM emits `vllm:lora_requests_info{max_lora="1", running_lora_adapters="", waiting_lora_adapters=""}` with a newer timestamp.
- **How `lora-affinity-scorer` Uses This Signal:**
  - When both Pods are idle (`running_lora_adapters=""`), both have `0 < max_lora (1)` active adapters and score **`0.8`**.
  - When Pod B is mid-generation on `xsum-lora` (`1 == max_lora`), a second concurrent `xsum-lora` request scores **`1.0`** on Pod B (active adapter match), whereas a concurrent `receipt-extractor` request scores **`0.0`** on Pod B (slot full with another adapter) and **`0.8`** on idle Pod A!

## 4. Prerequisites
- Access to the repository and `jq` (works both against the live cluster via `kubectl` and against the captured evidence bundle in `artifacts/test-results/20261027-190600/`).

---

## 5. Step-by-Step Hands-On Walkthrough

### Step 1: Verify All 4 Prometheus Scrape Targets Are `up`
Query Prometheus targets (either via `kubectl exec` on `deploy/prometheus` or from the captured evidence artifact):

```bash
jq '.activeTargets[] | {job, instance, health, lastError}' artifacts/test-results/20261027-190600/10-prometheus-targets.json
```

**Expected Output:**
```json
{"job": "llm-d-epp", "instance": "giigl-qwen-pool-epp.gke-intelligent-inference-gateway-lab.svc.cluster.local:9090", "health": "up", "lastError": ""}
{"job": "observer-api", "instance": "giigl-observer-api.gke-intelligent-inference-gateway-lab.svc.cluster.local:8080", "health": "up", "lastError": ""}
{"job": "vllm-pod-a", "instance": "giigl-vllm-a.gke-intelligent-inference-gateway-lab.svc.cluster.local:8000", "health": "up", "lastError": ""}
{"job": "vllm-pod-b", "instance": "giigl-vllm-b.gke-intelligent-inference-gateway-lab.svc.cluster.local:8000", "health": "up", "lastError": ""}
```

### Step 2: Inspect `vllm:lora_requests_info` Series in Prometheus
Examine the `vllm:lora_requests_info` series captured from Prometheus in [`10-prometheus-lora-requests-info.json`](../../artifacts/test-results/20261027-190600/10-prometheus-lora-requests-info.json):

```bash
jq '.data.result[] | {endpoint_id: .metric.endpoint_id, max_lora: .metric.max_lora, running_lora_adapters: .metric.running_lora_adapters, waiting_lora_adapters: .metric.waiting_lora_adapters, timestamp_gauge_val: .value[1]}' \
  artifacts/test-results/20261027-190600/10-prometheus-lora-requests-info.json
```

**Expected Output:**
```json
{"endpoint_id": "pod-a", "max_lora": "1", "running_lora_adapters": "", "waiting_lora_adapters": "", "timestamp_gauge_val": "1793129696.2654603"}
{"endpoint_id": "pod-a", "max_lora": "1", "running_lora_adapters": "receipt-extractor", "waiting_lora_adapters": "", "timestamp_gauge_val": "1793129600.880811"}
{"endpoint_id": "pod-a", "max_lora": "1", "running_lora_adapters": "xsum-lora", "waiting_lora_adapters": "", "timestamp_gauge_val": "1793129531.6939619"}
{"endpoint_id": "pod-b", "max_lora": "1", "running_lora_adapters": "", "waiting_lora_adapters": "", "timestamp_gauge_val": "1793129697.8104837"}
{"endpoint_id": "pod-b", "max_lora": "1", "running_lora_adapters": "xsum-lora", "waiting_lora_adapters": "", "timestamp_gauge_val": "1793129596.6524906"}
```

### Step 3: Inspect Live EPP `lora-affinity-scorer` Decisions (`0.8`, `0.0`, and `1.0`)
Inspect the correlated in-flight telemetry and EPP `--v=4` decision logs in [`12-telemetry-active-lora-inflight.json`](../../artifacts/test-results/20261027-190600/12-telemetry-active-lora-inflight.json):

```bash
jq '.epp_decision_logs[] | {
  x_request_id: ."x-request-id",
  msg,
  candidate_pods: [.pods[]? | {
    pod: .pod.podName,
    active_models: .metrics.activeModels,
    lora_affinity_score: .scores."lora-affinity-scorer",
    queue_score: .scores."queue-scorer",
    kv_cache_score: .scores."kv-cache-utilization-scorer",
    weighted_total: .weightedScore
  }]
}' artifacts/test-results/20261027-190600/12-telemetry-active-lora-inflight.json
```

**Expected Output (3 Consecutive Overlapping Requests):**
1. **`req-89602b613c321236` (`xsum-lora`, both Pods idle):**
   - `giigl-vllm-a`: `active_models: {}`, `lora_affinity_score: 0.8`
   - `giigl-vllm-b`: `active_models: {}`, `lora_affinity_score: 0.8` $\to$ Selected `giigl-vllm-b` (`weighted_total: 9.2`).
2. **`req-448136502a1deb90` (`receipt-extractor`, while `giigl-vllm-b` is executing `xsum-lora`):**
   - `giigl-vllm-b`: `active_models: {"xsum-lora": {}}`, **`lora_affinity_score: 0`** (active slot full with `xsum-lora`, `weighted_total: 1.86`)
   - `giigl-vllm-a`: `active_models: {}`, **`lora_affinity_score: 0.8`** (open slot, `weighted_total: 6.8`) $\to$ Selected `giigl-vllm-a`.
3. **`req-1ca867b42132432c` (`xsum-lora`, while `giigl-vllm-b` runs `xsum-lora` and `giigl-vllm-a` runs `receipt-extractor`):**
   - `giigl-vllm-b`: `active_models: {"xsum-lora": {}}`, **`lora_affinity_score: 1`** (exact active adapter match, `weighted_total: 5.91`)
   - `giigl-vllm-a`: `active_models: {"receipt-extractor": {}}`, **`lora_affinity_score: 0`** (occupied by `receipt-extractor`, `weighted_total: 1.91`) $\to$ Selected `giigl-vllm-b`.

### Step 4: Inspect Distributed Traces in Jaeger
Verify how the `trace_id` from our base and LoRA inference requests links spans across `giigl-observer-api` and `giigl-epp` in [`10-jaeger-traces.json`](../../artifacts/test-results/20261027-190600/10-jaeger-traces.json):

```bash
jq '{
  trace_count,
  first_three_traces: [.sample_traces[:3][] | {
    traceID,
    span_count: (.spans | length),
    operations: [.spans[] | .operationName]
  }]
}' artifacts/test-results/20261027-190600/10-jaeger-traces.json
```

**Expected Output:**
```json
{
  "trace_count": 10,
  "first_three_traces": [
    {
      "traceID": "27626aa56b2da1020ade88897ea3d6bd",
      "span_count": 2,
      "operations": ["request_orchestration", "POST /v1/chat/completions"]
    },
    {
      "traceID": "70b8b962d0f438abfdf3a42dd47ba506",
      "span_count": 2,
      "operations": ["request_orchestration", "POST /v1/chat/completions"]
    },
    {
      "traceID": "b3def2b3811e8ee2258e80377649c014",
      "span_count": 2,
      "operations": ["request_orchestration", "POST /v1/chat/completions"]
    }
  ]
}
```

---

## 6. How to Interpret the Result
- **Proven Scorer Behavior:** EPP's `lora-affinity-scorer` dynamically steers conflicting adapters away from busy pods (`0.0` vs. `0.8`) and attracts matching adapters (`1.0` vs. `0.0`).
- **Scope Qualification (Scoring State vs. CPU RAM Residency):** Remember that `active_models` in EPP comes from `vllm:lora_requests_info` (`running_lora_adapters`), which tracks **in-flight requests**. It does **not** independently measure whether an idle adapter's weights are sitting in Python/C++ CPU RAM (`--max-cpu-loras=2`).

## 7. Troubleshooting
- If EPP logs show `activeModels: {}` even during concurrent requests, check `--refresh-metrics-interval=500ms` and `--metrics-staleness-threshold=15s` on `Deployment/giigl-qwen-pool-epp` (see [Troubleshooting Guide](../troubleshooting.md#3-vllmlora_requests_info-marked-stale-during-heavy-cpu-generation)).

## 8. Cleanup & Safety Considerations
- All commands in this tutorial were read-only queries against cluster telemetry and saved artifacts. Proceed to [Tutorial 06: Run and Interpret Benchmarks](06-run-and-interpret-benchmarks.md).
