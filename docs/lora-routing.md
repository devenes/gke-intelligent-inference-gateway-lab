# LoRA Adapter Inventory & Intelligent Routing — GKE Intelligent Inference Gateway Lab

## 1. Pinned Model & Adapter Lineage

No model weights are committed to Git. All weights are fetched at Pod startup from public Hugging Face repositories pinned to immutable commit SHAs:

| Role | Model / Adapter ID (`model` field) | Task Mapping | Hugging Face Repository | Pinned Commit SHA (`revision`) | PEFT / Architecture Config | Weight Size | License |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **Base Model** | `Qwen/Qwen2.5-0.5B-Instruct` | `general_chat` (General Instruction Assistant) | [`Qwen/Qwen2.5-0.5B-Instruct`](https://huggingface.co/Qwen/Qwen2.5-0.5B-Instruct) | `7ae557604adf67be50417f59c2c2f167def9a775` | `Qwen2ForCausalLM`, `hidden_size=896`, `layers=24`, `vocab_size=151936`, `bfloat16` | `942.3 MiB` | `apache-2.0` |
| **LoRA Adapter A** | `xsum-lora` | `news_summarization` (Concise Single-Sentence News Summary) | [`MarkFirst/qwen2.5-0.5b-instruct-xsum-lora-r4`](https://huggingface.co/MarkFirst/qwen2.5-0.5b-instruct-xsum-lora-r4) | `ad6fae3a05b54585de622291dda3eea45ed0c543` | `peft_type=LORA`, `task_type=CAUSAL_LM`, `r=4`, `lora_alpha=32`, `target_modules=[q_proj,k_proj,v_proj,o_proj]`, `use_dora=false` | `2.09 MiB` | Base `apache-2.0` |
| **LoRA Adapter B** | `receipt-extractor` | `receipt_extraction` (Structured Receipt Field Extraction) | [`avatar63/qwen-receipt-extractor`](https://huggingface.co/avatar63/qwen-receipt-extractor) | `804fa33114143abac0df50c9ec140ce5ce628318` | `peft_type=LORA`, `task_type=CAUSAL_LM`, `r=16`, `lora_alpha=32`, `target_modules=[q/k/v/o/gate/up/down_proj]`, `use_dora=false` | `33.6 MiB` | `apache-2.0` |

Verification evidence is archived in [`artifacts/test-results/stage1-compatibility/adapter-compatibility-report.json`](../artifacts/test-results/stage1-compatibility/adapter-compatibility-report.json).

---

## 2. Static Multi-LoRA Serving on CPU (`vllm-openai-cpu:v0.31.0`)

Both vLLM CPU Pods (`giigl-vllm-a` and `giigl-vllm-b`) run with static adapter registration and **no dynamic runtime load/unload API enabled**:

```bash
vllm serve /var/cache/huggingface/models/Qwen2.5-0.5B-Instruct \
  --served-model-name Qwen/Qwen2.5-0.5B-Instruct \
  --enable-lora \
  --max-loras=1 \
  --max-cpu-loras=2 \
  --max-lora-rank=16 \
  --lora-modules \
    xsum-lora=/var/cache/huggingface/adapters/xsum-lora \
    receipt-extractor=/var/cache/huggingface/adapters/receipt-extractor \
  --max-model-len=2048 \
  --block-size=64 \
  --enable-prefix-caching \
  --disable-hybrid-kv-cache-manager \
  --middleware pod_header_middleware.PodHeaderMiddleware
```

### Why `--max-loras=1` and `--max-cpu-loras=2`?
In `vllm/vllm-openai-cpu:v0.31.0`, `LRUCacheLoRAModelManager` (`vllm/lora/model_manager.py`) maintains two distinct adapter capacity tiers:
- **Registered Adapter CPU Cache (`--max-cpu-loras=2`, `self.capacity = 2`)**: Controls the capacity of `_registered_adapters` (`AdapterLRUCache(self.capacity, self.deactivate_adapter)`). Because `--max-cpu-loras=2` matches the `2` registered static adapters (`xsum-lora` and `receipt-extractor`), both parsed `LoRAModel` checkpoints fit within `_registered_adapters` without triggering disk-level cache eviction (`remove_oldest_adapter()` only fires when `len + 1 > capacity`).
- **Active Execution Batch Slot (`--max-loras=1`, `self.lora_slots = 1`)**: Controls the size of `_active_adapters` (`lora_index_to_id = [None] * 1`) and sets `max_lora="1"` on the `vllm:lora_requests_info` Prometheus Gauge. Only `1` distinct LoRA adapter can occupy active slot `0` in a forward-pass batch step on a single Pod (switching between `xsum-lora` and `receipt-extractor` on the same Pod requires `activate_adapter()` to evict the previous adapter from `_active_adapters` slot `0` and copy the other adapter's `lora_a`/`lora_b` tensors from `_registered_adapters` into slot `0`). When Pod A is actively executing an `xsum-lora` request (`running_lora_adapters="xsum-lora", max_lora="1"`), its active LoRA slot is full (`1/1`):
  - Another concurrent `xsum-lora` request shares active slot `0` and scores **`1.0`** on Pod A (active adapter match) vs **`0.8`** on idle Pod B.
  - A concurrent `receipt-extractor` request cannot share active slot `0` while `xsum-lora` is running and scores **`0.0`** on Pod A (active slot occupied by `xsum-lora`) vs **`0.8`** on idle Pod B, causing EPP's `lora-affinity-scorer` to route `receipt-extractor` to Pod B!

---

## 3. Four-Stage Routing Path

1. **Application Task-to-Adapter Mapping (`apps/api`)**:
   - Deterministic allowlist mapping:
     - `general_chat` → `Qwen/Qwen2.5-0.5B-Instruct`
     - `news_summarization` → `xsum-lora`
     - `receipt_extraction` → `receipt-extractor`
2. **Gateway Body-Based Routing (`deploy/llm-d/body-based-router.yaml`)**:
   - `GCPRoutingExtension` invokes `giigl-body-based-router:9004` (`bbr:v1.5.0`).
   - `body-field-to-header` extracts JSON `"model"` into `X-Gateway-Model-Name`.
   - `base-model-to-header` reads `ConfigMap/giigl-qwen-adapters` (`inference.networking.k8s.io/bbr-managed: "true"`) and sets `X-Gateway-Base-Model-Name: Qwen/Qwen2.5-0.5B-Instruct`.
3. **Gateway `HTTPRoute` Pool Selection (`deploy/gateway/httproute.yaml`)**:
   - Matches `X-Gateway-Model-Name` (`Qwen/Qwen2.5-0.5B-Instruct`, `xsum-lora`, `receipt-extractor`) and selects `InferencePool/giigl-qwen-pool`.
4. **`llm-d` Endpoint Picker Pod Selection (`deploy/llm-d/inferencepool-and-epp.yaml`)**:
   - Scrapes `/metrics` on `giigl-vllm-a:8000` and `giigl-vllm-b:8000` every `500ms` (`--metrics-staleness-threshold=15s`).
   - Evaluates `lora-affinity-scorer` (weight `4`), `queue-scorer` (weight `2`), `kv-cache-utilization-scorer` (weight `2`), and `prefix-cache-scorer` (weight `2`).
   - Emits per-endpoint candidate scores in structured JSON logs (`--v=4`, `--emit-endpoint-scores=true`) and routes to the highest-scoring Pod.

## 4. Scope of Telemetry Proof: Active-Request Scoring vs. In-Memory Weight Residency

- **Proven by live telemetry (`Observed`)**:
  1. Both vLLM Pods statically register and serve `Qwen/Qwen2.5-0.5B-Instruct`, `xsum-lora`, and `receipt-extractor` (`GET /v1/models`).
  2. Each vLLM Pod is configured with `--max-loras=1 --max-cpu-loras=2` and exposes `vllm:lora_requests_info{max_lora="1", running_lora_adapters="...", waiting_lora_adapters="..."}` on `/metrics`.
  3. EPP (`llm-d-router-endpoint-picker:v1.0.0`) scrapes `/metrics` every `500ms` and computes `lora-affinity-scorer` scores across all three score tiers (`1.0` when the target adapter is in `ActiveModels`, `0.8` when `len(ActiveModels ∪ WaitingModels) < MaxActiveModels`, and `0.0` when `MaxActiveModels=1` is occupied by a different running adapter), correlated by `x-request-id`.
- **Not independently proven by `vllm:lora_requests_info` (`Configured / Uninstrumented internal cache state`)**:
  - `vllm:lora_requests_info` reports the adapters of **currently executing (`running_lora_adapters`) and queued (`waiting_lora_adapters`) in-flight requests**, reverting to `""` when a Pod becomes idle.
  - `vllm/vllm-openai-cpu:v0.31.0` does not export a separate Prometheus gauge for internal Python/C++ `LRUCacheWorkerLoRAManager` CPU RAM residency or adapter page-in/page-out events. While `--max-cpu-loras=2` and static `--lora-modules` configure both adapters to remain in worker memory, `vllm:lora_requests_info` and EPP scorer logs prove **in-flight adapter state and EPP scorer decisions**, not internal memory-page residency between idle requests.
