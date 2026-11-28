# Model Selection vs. LoRA-Aware EPP Routing & CPU vLLM Serving

This guide explains the architectural boundary between **Gateway-level model/pool routing** and **in-pool Endpoint Picker (`epp`) scheduling**, how **Low-Rank Adaptation (LoRA)** works on **CPU-only vLLM (`v0.31.0`)**, how **`lora-affinity-scorer`** calculates candidate pod scores, and what live telemetry proves (and does not independently prove) about adapter memory residency.

---

## 1. Two-Stage Routing: Gateway Pool Selection vs. EPP Pod Selection

A frequent point of confusion in Kubernetes LLM infrastructure is conflating the **Body-Based Router (`bbr`)** with the **Endpoint Picker (`epp`)**. They operate at different layers and solve completely different problems:

```mermaid
flowchart LR
    subgraph Stage1["Stage 1: Gateway Pool Selection (Model Family Routing)"]
        Req["POST /v1/chat/completions\n{\"model\": \"xsum-lora\"}"]
        BBR["Body-Based Router (bbr:v1.5.0)\nSets X-Gateway-Model-Name: xsum-lora\nSets X-Gateway-Base-Model-Name:\nQwen/Qwen2.5-0.5B-Instruct"]
        Route["HTTPRoute: giigl-inference-route\nMatches X-Gateway-Model-Name\nSelects InferencePool: giigl-qwen-pool"]
        Req --> BBR --> Route
    end

    subgraph Stage2["Stage 2: In-Pool Endpoint Scheduling (Pod Replica Selection)"]
        EPP["llm-d Endpoint Picker (epp:v1.0.0)\nEvaluates EndpointPickerConfig (llm-d.ai/v1):\n• lora-affinity-scorer (weight 4)\n• queue-scorer (weight 2)\n• kv-cache-utilization-scorer (weight 2)\n• prefix-cache-scorer (weight 2)"]
        PodA["vLLM Pod A (10.20.0.16:8000)\nrunning_lora_adapters='receipt-extractor'\nmax_lora='1' -> lora-affinity score = 0.0"]
        PodB["vLLM Pod B (10.20.0.17:8000)\nrunning_lora_adapters='xsum-lora'\nmax_lora='1' -> lora-affinity score = 1.0"]
        Route -->|"ext_proc :9002"| EPP
        EPP -.->|"500ms /metrics scrape"| PodA
        EPP -.->|"500ms /metrics scrape"| PodB
        EPP ==>|"Winner: 10.20.0.17:8000\n(x-gateway-destination-endpoint)"| PodB
    end
```

**Figure 1 — Gateway Pool Selection vs. EPP Pod Selection.**
- **Stage 1 (`bbr` + `HTTPRoute`)** answers: *"Which `InferencePool` serves the base model family for `"model": "xsum-lora"`?"* Answer: `InferencePool/giigl-qwen-pool`.
- **Stage 2 (`InferencePool` + `epp`)** answers: *"Which specific Pod replica (`10.20.0.16:8000` or `10.20.0.17:8000`) inside `giigl-qwen-pool` should execute this request right now based on real-time active LoRA slots, queue depth, KV cache usage, and prefix cache hits?"*

---

## 2. LoRA Fundamentals & Why Multi-LoRA Serving Matters

### 2.1 Base Model vs. Low-Rank Adapters
Full fine-tuning of a language model modifies every weight matrix $W_0 \in \mathbb{R}^{d \times k}$, requiring a separate full copy of the model (`~942.3 MiB` in `bfloat16` for `Qwen/Qwen2.5-0.5B-Instruct`) for every downstream task.

**Low-Rank Adaptation (LoRA)** freezes the shared base model weights $W_0$ and injects trainable low-rank decomposition matrices $B \in \mathbb{R}^{d \times r}$ and $A \in \mathbb{R}^{r \times k}$ into target transformer projection layers (`q_proj`, `k_proj`, `v_proj`, `o_proj`, and optionally MLP `gate_proj`, `up_proj`, `down_proj`), where the **LoRA rank** $r \ll \min(d, k)$:

$$h = W_0 x + \frac{\alpha}{r} B A x$$

### 2.2 Pinned Base Model and LoRA Adapters in This Lab

| Identifier (`model`) | Task | Hugging Face Repo & Pinned Revision | Rank ($r$) & Alpha ($\alpha$) | Target Modules | Safetensors Size |
| :--- | :--- | :--- | :---: | :--- | :---: |
| `Qwen/Qwen2.5-0.5B-Instruct` | `general_chat` | `Qwen/Qwen2.5-0.5B-Instruct` @ `7ae557604adf67be50417f59c2c2f167def9a775` | Base (`bf16`) | All 24 layers (`Qwen2ForCausalLM`) | **`942.3 MiB`** |
| `xsum-lora` | `news_summarization` | `MarkFirst/qwen2.5-0.5b-instruct-xsum-lora-r4` @ `ad6fae3a05b54585de622291dda3eea45ed0c543` | $r=4$, $\alpha=32$ | `q_proj, k_proj, v_proj, o_proj` | **`2.09 MiB`** (`0.22%` of base) |
| `receipt-extractor` | `receipt_extraction` | `avatar63/qwen-receipt-extractor` @ `804fa33114143abac0df50c9ec140ce5ce628318` | $r=16$, $\alpha=32$ | `q/k/v/o/gate/up/down_proj` | **`33.6 MiB`** (`3.56%` of base) |

Notice the footprint savings: serving 1 base model + 2 specialized tasks requires `942.3 + 2.09 + 33.6 = 978.0 MiB` per Pod instead of `3 × 942.3 = 2,826.9 MiB` (`65%` weight memory reduction).

---

## 3. vLLM CPU Multi-LoRA Serving (`docker.io/vllm/vllm-openai-cpu:v0.31.0`)

Both `Deployment/giigl-vllm-a` and `Deployment/giigl-vllm-b` ([`deploy/model-serving/vllm-pod-a.yaml`](../../deploy/model-serving/vllm-pod-a.yaml)) run the official `linux/amd64` vLLM CPU image (`v0.31.0`, `sha256:8024248339dc6878daa5349344ed29d49c8a6732f6bdf7400fda32ce33e4b30b`) on a `c3-standard-8` node (Intel 4th Gen Xeon Sapphire Rapids with AMX `bfloat16` acceleration).

### Key Runtime Flags, Two-Level LoRA Capacity, and Security Controls
- **`--enable-lora --max-loras=1 --max-cpu-loras=2 --max-lora-rank=16`**:
  - Enables `PunicaWrapperCPU` (`vllm.lora.punica_wrapper.punica_cpu`) and `LRUCacheWorkerLoRAManager` (`vllm/lora/worker_manager.py`) backed by `LRUCacheLoRAModelManager` (`vllm/lora/model_manager.py`).
  - `--max-lora-rank=16` accommodates both `xsum-lora` ($r=4$) and `receipt-extractor` ($r=16$).
  - **Two-Level LoRA Slot & Cache Hierarchy (`--max-loras=1` vs. `--max-cpu-loras=2`)**:
    1. **Registered Adapter Cache (`_registered_adapters`, governed by `--max-cpu-loras=2` / `self.capacity = 2`)**: Holds parsed `LoRAModel` checkpoint tensors in worker CPU RAM (`AdapterLRUCache(self.capacity, self.deactivate_adapter)`). Because `--max-cpu-loras=2` matches the `2` registered static adapters (`xsum-lora` and `receipt-extractor`), `len(self._adapter_manager) <= self._adapter_manager.capacity` (`2 <= 2`) holds once both adapters are loaded from `/var/cache/huggingface/adapters/*`, preventing LRU eviction back to disk (`remove_oldest_adapter()` is only triggered when `len + 1 > capacity`, i.e., if more than 2 distinct adapters were loaded).
    2. **Active Execution Slot Buffer (`_active_adapters` & `lora_index_to_id`, governed by `--max-loras=1` / `self.lora_slots = 1`)**: Controls how many distinct LoRA adapters can be simultaneously active in a forward-pass batch (`self.lora_index_to_id = [None] * 1`) and publishes `max_lora="1"` on the `vllm:lora_requests_info` Prometheus Gauge:
       - **Same-Adapter Concurrency (`1.0` Affinity):** Multiple concurrent requests for the **same** adapter (`xsum-lora` + `xsum-lora`) share active slot `0` in the same forward batch without re-applying layer weights.
       - **Cross-Adapter Contention & Active-Slot Eviction (`0.0` vs. `0.8`):** Because `max_loras=1`, a single vLLM Pod cannot execute `xsum-lora` and `receipt-extractor` in the same scheduler batch step; a conflicting adapter routed to a busy Pod must wait in `waiting_lora_adapters` until the active request finishes or causes `LRUCacheLoRAModelManager.activate_adapter()` (`len(self._active_adapters) >= self.lora_slots`) to evict the previous adapter from active slot `0` (`self._active_adapters.remove_oldest()` $\rightarrow$ `module.reset_lora(0)`) and copy the new adapter's `lora_a`/`lora_b` tensors from `_registered_adapters` into slot `0` (`module.set_lora(0, lora_a, lora_b)`) across all 24 layers.
- **Static `--lora-modules` Registration & Disabled Dynamic Loading**:
  - Adapters are downloaded once during the `model-and-adapter-bootstrap` initContainer (protected by `fcntl.flock` on `/var/cache/huggingface/.download.lock`) and passed statically at startup via `--lora-modules xsum-lora=... receipt-extractor=...`.
  - `VLLM_ALLOW_RUNTIME_LORA_UPDATING` is **not** enabled. Submitting an unknown adapter name in `"model"` will **never** trigger a runtime download from Hugging Face; vLLM immediately returns `HTTP 404 NotFoundError`.
- **Why CPU-Only vLLM Should Not Be Treated as a GPU Throughput Benchmark**:
  - CPU inference executes matrix multiplications across shared vCPU cores (`requests: 2500m`, `limits: 4` per Pod on an `8 vCPU` node). Single-stream decode runs at `~10–15.5 tokens/sec` (`~60–87 ms` ITL), and concurrent bursts contend for physical CPU threads. The CPU-only profile exists to keep steady-state cloud cost under `\$331/month` (`0` GPUs/TPUs) while running 100% real model and LoRA forward passes.

---

## 4. How `llm-d` EPP Scores Candidate Pods (`EndpointPickerConfig`)

Configured in `ConfigMap/giigl-qwen-pool-epp` ([`deploy/llm-d/inferencepool-and-epp.yaml`](../../deploy/llm-d/inferencepool-and-epp.yaml)):

```yaml
apiVersion: llm-d.ai/v1
kind: EndpointPickerConfig
schedulingProfiles:
  - name: default
    plugins:
      - pluginRef: lora-affinity-scorer
        weight: 4
      - pluginRef: queue-scorer
        weight: 2
      - pluginRef: kv-cache-utilization-scorer
        weight: 2
      - pluginRef: prefix-cache-scorer
        weight: 2
```

### 4.1 `lora-affinity-scorer` Score Tiers (`pkg/epp/framework/plugins/scheduling/scorer/loraaffinity`)
Every `500ms` (`--refresh-metrics-interval=500ms`, `--metrics-staleness-threshold=15s`), EPP scrapes `/metrics` on `giigl-vllm-a:8000` and `giigl-vllm-b:8000` and selects the `vllm:lora_requests_info` Gauge series with the newest Unix timestamp:

| Condition on Candidate Pod (`MaxActiveModels = 1`) | `lora-affinity-scorer` Raw Score (`[0.0, 1.0]`) | Weighted Contribution (`× 4`) | Operational Meaning |
| :--- | :---: | :---: | :--- |
| Requested `TargetModel` is in `ActiveModels` (`running_lora_adapters`) | **`1.0`** | **`+4.0`** | **Active Adapter Affinity Match:** The Pod is already executing the requested LoRA adapter. |
| Requested `TargetModel` is not active, and `len(ActiveModels ∪ WaitingModels) < MaxActiveModels` (Pod is idle) | **`0.8`** | **`+3.2`** | **Available LoRA Slot:** The Pod has free active LoRA capacity to accept this adapter. |
| Requested `TargetModel` is in `WaitingModels` (`waiting_lora_adapters`) | **`0.6`** | **`+2.4`** | **Queued Adapter Match:** Another request for the same adapter is already queued on this Pod. |
| `len(ActiveModels ∪ WaitingModels) >= MaxActiveModels` with a **different** adapter | **`0.0`** | **`+0.0`** | **Active Slot Saturated by Another Adapter:** Avoid routing a conflicting adapter to this Pod when another Pod has an open slot (`0.8`). |

### 4.2 Verified Live Scoring Evidence (`12-epp-lora-affinity-scorer-logs.jsonl`)
In [`artifacts/test-results/20261027-190600/12-epp-lora-affinity-scorer-logs.jsonl`](../../artifacts/test-results/20261027-190600/12-epp-lora-affinity-scorer-logs.jsonl) and [`12-telemetry-active-lora-inflight.json`](../../artifacts/test-results/20261027-190600/12-telemetry-active-lora-inflight.json), EPP `--v=4` logs record all three active scoring regimes correlated by `x-request-id`:

1. **`req-89602b613c321236` (`TargetModel: "xsum-lora"`, both Pods idle)**:
   - `giigl-vllm-a` (`ActiveModels: []`): `lora-affinity-scorer = 0.8`
   - `giigl-vllm-b` (`ActiveModels: []`): `lora-affinity-scorer = 0.8`
   - Winner: `giigl-vllm-b` (`10.20.0.17:8000`, `weightedScore: 9.2`).
2. **`req-448136502a1deb90` (`TargetModel: "receipt-extractor"`, while `giigl-vllm-b` is executing `xsum-lora`)**:
   - `giigl-vllm-b` (`ActiveModels: [xsum-lora]`): `lora-affinity-scorer = 0.0` (slot full with `xsum-lora`)
   - `giigl-vllm-a` (`ActiveModels: []`): `lora-affinity-scorer = 0.8` (idle slot available)
   - Winner: `giigl-vllm-a` (`10.20.0.16:8000`, `weightedScore: 6.8` vs. `1.86`).
3. **`req-1ca867b42132432c` (`TargetModel: "xsum-lora"`, while `giigl-vllm-b` runs `xsum-lora` and `giigl-vllm-a` runs `receipt-extractor`)**:
   - `giigl-vllm-b` (`ActiveModels: [xsum-lora]`): `lora-affinity-scorer = 1.0` (exact active adapter match)
   - `giigl-vllm-a` (`ActiveModels: [receipt-extractor]`): `lora-affinity-scorer = 0.0` (occupied by `receipt-extractor`)
   - Winner: `giigl-vllm-b` (`10.20.0.17:8000`, `weightedScore: 5.91` vs. `1.91`).

---

## 5. Critical Distinction: Active-Request Scoring vs. In-Memory Weight Residency

> [!IMPORTANT]
> **What `vllm:lora_requests_info` Proves vs. What It Does Not Prove:**
> - **Proven (`Observed` Telemetry):** `vllm:lora_requests_info` reports the adapters of **currently executing (`running_lora_adapters`) and queued (`waiting_lora_adapters`) in-flight requests**, and EPP's `lora-affinity-scorer` consumes those labels every `500ms` to compute `1.0`, `0.8`, `0.6`, and `0.0` endpoint scores.
> - **Not Independently Proven by Telemetry (`Configured` Runtime State):** As soon as an in-flight request completes on a vLLM Pod, vLLM emits a new `vllm:lora_requests_info` series with `running_lora_adapters=""`. `vllm/vllm-openai-cpu:v0.31.0` does **not** export a separate Prometheus gauge for its internal Python/C++ `LRUCacheWorkerLoRAManager` CPU RAM weight table or adapter page-in/page-out counters. Therefore, while `--max-cpu-loras=2` and static `--lora-modules` configure both Pods to keep both adapters (`xsum-lora` and `receipt-extractor`) in worker memory, `vllm:lora_requests_info` proves **in-flight request state and EPP scorer behavior**, not internal CPU RAM weight residency between idle requests.

---

## Next Steps

- Explore how metrics, logs, and traces are collected in [Observability & Telemetry Provenance Architecture](observability.md).
- Inspect EPP scoring and vLLM metrics hands-on in [Tutorial 05: Observe EPP and vLLM](../tutorials/05-observe-epp-and-vllm.md).
