# Tutorial 02: Run Base Model Inference (`Qwen/Qwen2.5-0.5B-Instruct`)

## 1. Learning Objectives
By completing this tutorial, you will:
- Connect to the in-cluster Go Observer API (`giigl-observer-api`) using `kubectl port-forward`.
- Understand the request contract (`POST /api/infer` and OpenAI `POST /v1/chat/completions`) and the `"model"` field.
- Send a live base-model inference request (`"model": "Qwen/Qwen2.5-0.5B-Instruct"`) through the internal GKE Inference Gateway (`10.10.0.5:80`).
- Inspect the returned `RequestRecord` to verify HTTP status (`200`), selected vLLM Pod (`x-giigl-served-by-pod`), monotonic `TTFT` / `ITL` / `E2E` timings, and per-request-ID backend execution evidence.

## 2. Required Background Knowledge
- Completion of [Tutorial 01: Explore the Architecture](01-explore-the-architecture.md).
- Basic familiarity with `curl` and `jq`.

## 3. Concepts Explained Before the Lab
- **Why Access Goes Through `kubectl port-forward` to `giigl-observer-api`:**
  - `Gateway/giigl-inference-gateway` (`10.10.0.5:80`) is a Regional Internal Application Load Balancer (`gke-l7-rilb`). Its private RFC1918 IP is reachable only from inside `giigl-vpc` (`us-west1`).
  - `giigl-observer-api` runs inside the GKE cluster (`10.20.0.22:8080`). When you port-forward `18080:8080` to `svc/giigl-observer-api` and call `POST /api/infer`, the Observer API sends a real OpenAI `POST http://10.10.0.5:80/v1/chat/completions` request across the internal Gateway, measures streaming token arrival with a monotonic clock, and returns the completion together with full routing, security, and timing telemetry.
- **How `"model": "Qwen/Qwen2.5-0.5B-Instruct"` Is Routed:**
  1. Model Armor (`GCPTrafficExtension`) inspects the prompt (`RequestBody`).
  2. Body-Based Router (`GCPRoutingExtension`) extracts `"model"` into `X-Gateway-Model-Name: Qwen/Qwen2.5-0.5B-Instruct`.
  3. `HTTPRoute/giigl-inference-route` Rule 1 matches `X-Gateway-Model-Name: Qwen/Qwen2.5-0.5B-Instruct` and selects `InferencePool/giigl-qwen-pool`.
  4. `llm-d` EPP selects either `giigl-vllm-a` or `giigl-vllm-b`.

## 4. Prerequisites
- `kubectl`, `curl`, and `jq` installed locally.
- Cluster `giigl-cluster` running in `us-west1-a`.

---

## 5. Step-by-Step Hands-On Walkthrough

### Step 1: Start a Local Port-Forward to `svc/giigl-observer-api`
Open a terminal and forward local port `18080` to `svc/giigl-observer-api:8080`:

```bash
kubectl -n gke-intelligent-inference-gateway-lab port-forward svc/giigl-observer-api 18080:8080 >/tmp/giigl-pf-tutorial.log 2>&1 &
PF_PID=$!
sleep 2
```

Verify readiness and confirm that `mock_mode` is `false` and `gateway_url` resolves to `http://10.10.0.5`:

```bash
curl -sS http://127.0.0.1:18080/readyz | jq .
```

**Expected Output:**
```json
{
  "gateway_url": "http://10.10.0.5",
  "in_cluster": true,
  "mock_mode": false,
  "status": "ready"
}
```

### Step 2: Inspect the Approved Task & Model Catalog
Query `GET /api/catalog` to see how tasks map to models and adapters:

```bash
curl -sS http://127.0.0.1:18080/api/catalog | jq '{
  base_model: .catalog.base_model.id,
  base_revision: .catalog.base_model.revision,
  tasks: [.catalog.tasks[] | {task_id, mapped_model}]
}'
```

**Expected Output:**
```json
{
  "base_model": "Qwen/Qwen2.5-0.5B-Instruct",
  "base_revision": "7ae557604adf67be50417f59c2c2f167def9a775",
  "tasks": [
    {
      "task_id": "general_chat",
      "mapped_model": "Qwen/Qwen2.5-0.5B-Instruct"
    },
    {
      "task_id": "news_summarization",
      "mapped_model": "xsum-lora"
    },
    {
      "task_id": "receipt_extraction",
      "mapped_model": "receipt-extractor"
    }
  ]
}
```

### Step 3: Send a Live Base Model Inference Request
Submit a request for `task_id: "general_chat"` (`"model": "Qwen/Qwen2.5-0.5B-Instruct"`):

```bash
curl -sS -X POST http://127.0.0.1:18080/api/infer \
  -H "Content-Type: application/json" \
  -d '{
    "task_id": "general_chat",
    "model": "Qwen/Qwen2.5-0.5B-Instruct",
    "prompt": "Explain in two concise sentences how GKE Inference Gateway separates body-based pool routing from Endpoint Picker (EPP) pod scheduling.",
    "max_tokens": 48,
    "stream": true
  }' | tee /tmp/tutorial02-base-qwen.json | jq '{
    request_id,
    trace_id,
    status,
    http_status,
    completion_text,
    routing: {
      mapped_model_id: .routing.mapped_model_id,
      bbr_header_model: .routing.bbr_header_model,
      target_inference_pool: .routing.target_inference_pool,
      selected_pod: .routing.selected_pod,
      selected_endpoint: .routing.selected_endpoint,
      endpoint_provenance: .routing.endpoint_provenance
    },
    security: {
      overall_outcome: .security.overall_outcome,
      backend_invoked: .security.backend_invoked,
      backend_request_id_verified: .security.backend_request_id_verified,
      backend_matched_pod: .security.backend_matched_pod
    },
    timings: {
      ttft_ms: .timings.ttft_ms.value,
      mean_itl_ms: .timings.mean_itl_ms.value,
      total_duration_ms: .timings.total_duration_ms.value,
      output_tokens: .timings.output_tokens
    }
  }'
```

**Example Output (from audited artifact [`artifacts/test-results/20261027-190600/infer-base-qwen.json`](../../artifacts/test-results/20261027-190600/infer-base-qwen.json)):**
```json
{
  "request_id": "req-55e6ecad81b5dac2",
  "trace_id": "27626aa56b2da1020ade88897ea3d6bd",
  "status": "completed",
  "http_status": 200,
  "completion_text": "GKE Inference Gateway uses a separate pool routing algorithm for body-based requests, while EPP pods use endpoint picker scheduling to prioritize requests based on their location within the cluster. This approach allows for more efficient resource allocation and improved performance for specific",
  "routing": {
    "mapped_model_id": "Qwen/Qwen2.5-0.5B-Instruct",
    "bbr_header_model": "Qwen/Qwen2.5-0.5B-Instruct",
    "target_inference_pool": "giigl-qwen-pool",
    "selected_pod": "giigl-vllm-a-6bcf4b4d89-vz88c",
    "selected_endpoint": "10.20.0.16:8000",
    "endpoint_provenance": "observed"
  },
  "security": {
    "overall_outcome": "allowed",
    "backend_invoked": true,
    "backend_request_id_verified": true,
    "backend_matched_pod": "giigl-vllm-a-6bcf4b4d89-vz88c"
  },
  "timings": {
    "ttft_ms": 262.221,
    "mean_itl_ms": 51.6,
    "total_duration_ms": 2689.54,
    "output_tokens": 48
  }
}
```

---

## 6. How to Interpret the Result
- **`routing.endpoint_provenance: "observed"`**: The Pod name (`giigl-vllm-a-6bcf4b4d89-vz88c`) and IP (`10.20.0.16:8000`) were read directly from the `x-giigl-served-by-pod` and `x-giigl-served-by-endpoint` HTTP response headers injected by `PodHeaderMiddleware` on the vLLM Pod.
- **`security.backend_request_id_verified: true`**: The Observer API queried `GET /giigl/audit/requests?request_id=req-55e6ecad81b5dac2` on the vLLM Pods and confirmed that `giigl-vllm-a-6bcf4b4d89-vz88c` logged that exact request ID.
- **`timings.ttft_ms` (`262.22 ms`) and `total_duration_ms` (`2689.54 ms`)**: Generating `48` tokens on `c3-standard-8` CPU in `bfloat16` takes `~2.69s` (`~51.6 ms` per token).

## 7. Troubleshooting
- **`curl: (7) Failed to connect to 127.0.0.1 port 18080`**: Your `kubectl port-forward` background process exited. Re-run Step 1.
- **`HTTP 502 / 504` from Gateway**: Verify both vLLM pods are `1/1 Running` (`kubectl -n gke-intelligent-inference-gateway-lab get pods`).

## 8. Cleanup & Safety Considerations
Stop your local port-forward background process when finished (or leave it running for Tutorial 03):
```bash
kill ${PF_PID} >/dev/null 2>&1 || true
```
- **Do not modify or delete any cluster resources.** Proceed to [Tutorial 03: Run LoRA Inference](03-run-lora-inference.md).
