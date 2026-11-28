# Tutorial 03: Run LoRA Inference & Verify Allowlist Governance

## 1. Learning Objectives
By completing this tutorial, you will:
- Understand the difference between the shared base model (`Qwen/Qwen2.5-0.5B-Instruct`) and task-specific PEFT LoRA adapters (`xsum-lora` at rank $r=4$, `receipt-extractor` at rank $r=16$).
- Execute live inference requests against both static LoRA adapters.
- Verify how `bbr` maps adapter names to the base model via `ConfigMap/giigl-qwen-adapters`.
- Test both layers of **unapproved adapter rejection**:
  1. **Layer 1 (Application Allowlist):** Observer API rejects `"model": "unknown-lora-adapter"` with `HTTP 400`.
  2. **Layer 2 (Gateway / vLLM Static Registry):** When bypassing the API allowlist via `"allow_unapproved_for_gateway_test": true`, vLLM rejects `"model": "rogue-unapproved-lora"` with `HTTP 404 NotFoundError` because dynamic runtime adapter loading is disabled.

## 2. Required Background Knowledge
- Completion of [Tutorial 02: Run Base Model Inference](02-run-base-model-inference.md).
- Reading [LoRA-Aware Routing & vLLM CPU Serving](../architecture/lora-aware-routing.md).

## 3. Concepts Explained Before the Lab
- **Static vs. Dynamic LoRA Loading:**
  - In vLLM, adapters can be pre-registered at startup via `--lora-modules <name>=<path>` (static) or loaded on the fly via `/v1/load_lora_adapter` if `VLLM_ALLOW_RUNTIME_LORA_UPDATING=true` is set (dynamic).
  - Allowing arbitrary runtime adapter loading in production is a major supply-chain and memory-exhaustion risk. Therefore, this lab disables runtime LoRA updating and preloads only pinned commits of `xsum-lora` (`ad6fae3a05b54585de622291dda3eea45ed0c543`) and `receipt-extractor` (`804fa33114143abac0df50c9ec140ce5ce628318`).
  - Specifying `"model": "some-huggingface-repo/adapter"` in a request does **not** cause vLLM to download that adapter from Hugging Face.

## 4. Prerequisites
- Local port-forward to `svc/giigl-observer-api` running on `http://127.0.0.1:18080`:
  ```bash
  kubectl -n gke-intelligent-inference-gateway-lab port-forward svc/giigl-observer-api 18080:8080 >/tmp/giigl-pf-tutorial.log 2>&1 &
  PF_PID=$!
  sleep 2
  ```

---

## 5. Step-by-Step Hands-On Walkthrough

### Step 1: Inspect Static Model & LoRA Registration on Both vLLM Pods
Verify the BBR adapter-to-base-model ConfigMap and the `/v1/models` list reported through the Observer API telemetry endpoint:

```bash
kubectl -n gke-intelligent-inference-gateway-lab get configmap giigl-qwen-adapters -o yaml
curl -sS http://127.0.0.1:18080/api/telemetry | jq '.vllm_pods[] | {pod_name, endpoint, registered_models}'
```

**Expected Output:**
```json
{
  "pod_name": "giigl-vllm-a-6bcf4b4d89-vz88c",
  "endpoint": "10.20.0.16:8000",
  "registered_models": [
    "Qwen/Qwen2.5-0.5B-Instruct",
    "xsum-lora",
    "receipt-extractor"
  ]
}
{
  "pod_name": "giigl-vllm-b-6fd8776fc5-mpj25",
  "endpoint": "10.20.0.17:8000",
  "registered_models": [
    "Qwen/Qwen2.5-0.5B-Instruct",
    "xsum-lora",
    "receipt-extractor"
  ]
}
```

### Step 2: Run Inference with LoRA Adapter A (`xsum-lora`, Rank $r=4$)
Send a news summarization request (`task_id: "news_summarization"`, `model: "xsum-lora"`):

```bash
curl -sS -X POST http://127.0.0.1:18080/api/infer \
  -H "Content-Type: application/json" \
  -d '{
    "task_id": "news_summarization",
    "model": "xsum-lora",
    "prompt": "Summarize the following article in one sentence: The regional grid operator reported that wind and solar generation supplied 68% of electricity demand on Tuesday, reducing natural gas peaking plant usage across the Pacific Northwest while maintaining reserve margins.",
    "max_tokens": 48,
    "stream": true
  }' | jq '{
    request_id,
    status,
    http_status,
    completion_text,
    routing: {
      mapped_model_id: .routing.mapped_model_id,
      base_model_id: .routing.base_model_id,
      is_lora_adapter: .routing.is_lora_adapter,
      adapter_revision: .routing.adapter_revision,
      bbr_header_model: .routing.bbr_header_model,
      bbr_header_base_model: .routing.bbr_header_base_model,
      selected_pod: .routing.selected_pod
    },
    timings: {
      ttft_ms: .timings.ttft_ms.value,
      total_duration_ms: .timings.total_duration_ms.value
    }
  }'
```

**Example Output (from [`artifacts/test-results/20261027-190600/infer-xsum-lora.json`](../../artifacts/test-results/20261027-190600/infer-xsum-lora.json)):**
```json
{
  "request_id": "req-6956988f858cf1c9",
  "status": "completed",
  "http_status": 200,
  "completion_text": "Wind and solar generation supplied 68% of electricity demand in the Pacific Northwest on Tuesday, reducing natural gas peaking plant usage.",
  "routing": {
    "mapped_model_id": "xsum-lora",
    "base_model_id": "Qwen/Qwen2.5-0.5B-Instruct",
    "is_lora_adapter": true,
    "adapter_revision": "ad6fae3a05b54585de622291dda3eea45ed0c543",
    "bbr_header_model": "xsum-lora",
    "bbr_header_base_model": "Qwen/Qwen2.5-0.5B-Instruct",
    "selected_pod": "giigl-vllm-b-6fd8776fc5-mpj25"
  },
  "timings": {
    "ttft_ms": 375.159,
    "total_duration_ms": 2663.611
  }
}
```

### Step 3: Run Inference with LoRA Adapter B (`receipt-extractor`, Rank $r=16$)
Send a receipt extraction request (`task_id: "receipt_extraction"`, `model: "receipt-extractor"`):

```bash
curl -sS -X POST http://127.0.0.1:18080/api/infer \
  -H "Content-Type: application/json" \
  -d '{
    "task_id": "receipt_extraction",
    "model": "receipt-extractor",
    "prompt": "Extract the merchant, date, items, and total as JSON from this receipt: CASCADE COFFEE ROASTERS | 142 Pine St Portland OR | Date: 2026-10-24 | 1x Oat Cortado $4.75 | 1x Almond Croissant $5.25 | Subtotal $10.00 | Total $10.00",
    "max_tokens": 64,
    "stream": true
  }' | jq '{
    request_id,
    status,
    http_status,
    completion_text,
    routing: {
      mapped_model_id: .routing.mapped_model_id,
      adapter_revision: .routing.adapter_revision,
      selected_pod: .routing.selected_pod
    },
    timings: {
      ttft_ms: .timings.ttft_ms.value,
      total_duration_ms: .timings.total_duration_ms.value
    }
  }'
```

**Example Output (from [`artifacts/test-results/20261027-190600/infer-receipt-extractor.json`](../../artifacts/test-results/20261027-190600/infer-receipt-extractor.json)):**
```json
{
  "request_id": "req-5c6185825c502231",
  "status": "completed",
  "http_status": 200,
  "completion_text": "{\n  \"merchant\": \"CASCADE COFFEE ROASTERS\",\n  \"date\": \"2026-10-24\",\n  \"items\": [\n    {\"name\": \"Oat Cortado\", \"price\": \"$4.75\"},\n    {\"name\": \"Almond Croissant\", \"price\": \"$5.25\"}\n  ],\n  \"total\": \"$10.00\"\n}",
  "routing": {
    "mapped_model_id": "receipt-extractor",
    "adapter_revision": "804fa33114143abac0df50c9ec140ce5ce628318",
    "selected_pod": "giigl-vllm-a-6bcf4b4d89-vz88c"
  },
  "timings": {
    "ttft_ms": 567.555,
    "total_duration_ms": 5687.502
  }
}
```

### Step 4: Test Unapproved Adapter Rejection (Layer 1 — API Allowlist `HTTP 400`)
Attempt to request an unapproved adapter (`"model": "unknown-lora-adapter"`):

```bash
curl -sS -w "\nHTTP_STATUS: %{http_code}\n" -X POST http://127.0.0.1:18080/api/infer \
  -H "Content-Type: application/json" \
  -d '{
    "task_id": "news_summarization",
    "model": "unknown-lora-adapter",
    "prompt": "Test unapproved adapter.",
    "max_tokens": 32
  }'
```

**Expected Output (from [`infer-unapproved-adapter.json`](../../artifacts/test-results/20261027-190600/infer-unapproved-adapter.json)):**
```json
{
  "allowlist": [
    "Qwen/Qwen2.5-0.5B-Instruct",
    "xsum-lora",
    "receipt-extractor"
  ],
  "error": "requested model or LoRA adapter is not in the strict allowlist: \"unknown-lora-adapter\" (approved: Qwen/Qwen2.5-0.5B-Instruct, xsum-lora, receipt-extractor)",
  "provenance": "observed",
  "tasks": [
    "general_chat",
    "news_summarization",
    "receipt_extraction"
  ]
}
HTTP_STATUS: 400
```

### Step 5: Test Unapproved Adapter Rejection at the Gateway / vLLM Layer (`HTTP 404`)
Now pass `"allow_unapproved_for_gateway_test": true` so the Observer API forwards `"model": "rogue-unapproved-lora"` to `http://10.10.0.5:80/v1/chat/completions`:

```bash
curl -sS -X POST http://127.0.0.1:18080/api/infer \
  -H "Content-Type: application/json" \
  -d '{
    "task_id": "news_summarization",
    "model": "rogue-unapproved-lora",
    "prompt": "Test unapproved adapter at Gateway.",
    "max_tokens": 32,
    "allow_unapproved_for_gateway_test": true
  }' | jq '{request_id, status, http_status, error_message, selected_pod: .routing.selected_pod}'
```

**Expected Output (from [`infer-unapproved-gateway-404.json`](../../artifacts/test-results/20261027-190600/infer-unapproved-gateway-404.json)):**
```json
{
  "request_id": "req-11ebbd2df6680119",
  "status": "rejected_unknown_model",
  "http_status": 404,
  "error_message": "{\"error\":{\"message\":\"The model `rogue-unapproved-lora` does not exist.\",\"type\":\"NotFoundError\",\"param\":\"model\",\"code\":404}}",
  "selected_pod": "giigl-vllm-a-6bcf4b4d89-vz88c"
}
```

---

## 6. How to Interpret the Result
- **Why `receipt-extractor` ($r=16$, `7` target modules) has slightly higher TTFT/ITL than Base Model:** Applying rank-16 low-rank projections (`q/k/v/o/gate/up/down_proj`) via `PunicaWrapperCPU` adds extra matrix-vector operations on CPU compared to base-model-only inference (`~82 ms` ITL vs. `~60 ms` ITL).
- **Dual-Layer Allowlist Governance:** Unapproved adapters are stopped at the API boundary (`HTTP 400`), and even direct VPC callers to the Gateway cannot load arbitrary adapters on vLLM (`HTTP 404`).

## 7. Troubleshooting
- If an approved adapter (`xsum-lora` or `receipt-extractor`) returns `HTTP 404`, check the `model-and-adapter-bootstrap` initContainer logs on the vLLM Pod (`kubectl -n gke-intelligent-inference-gateway-lab logs deploy/giigl-vllm-a -c model-and-adapter-bootstrap`).

## 8. Cleanup & Safety Considerations
```bash
kill ${PF_PID} >/dev/null 2>&1 || true
```
- **Do not modify or delete any cluster resources.** Proceed to [Tutorial 04: Explore Model Armor](04-explore-model-armor.md).
