#!/usr/bin/env bash
set -euo pipefail

NAMESPACE="gke-intelligent-inference-gateway-lab"
RUN_ID="${RUN_ID:-live-$(date -u +%Y%m%d-%H%M%S)}"
OUT_DIR="artifacts/test-results/${RUN_ID}"
mkdir -p "${OUT_DIR}"

API_PORT="${VERIFY_API_PORT:-18080}"
kubectl -n "${NAMESPACE}" port-forward svc/giigl-observer-api "${API_PORT}:8080" >/tmp/giigl-pf-verify.log 2>&1 &
PF_PID=$!
trap 'kill ${PF_PID} >/dev/null 2>&1 || true' EXIT
sleep 3

API_URL="http://127.0.0.1:${API_PORT}"

echo "=== 1. Capturing Cluster Resource State ==="
kubectl -n "${NAMESPACE}" get pods,svc,gateway,httproute,inferencepool,inferenceobjective,gcptrafficextension,gcproutingextension -o yaml > "${OUT_DIR}/k8s-resources.yaml"
curl -sS "${API_URL}/api/catalog" > "${OUT_DIR}/catalog.json"
curl -sS "${API_URL}/api/telemetry" > "${OUT_DIR}/telemetry-before.json"

echo "=== 2. Testing Base Model & Both LoRA Adapters via GKE Gateway ==="
curl -sS -X POST "${API_URL}/api/infer" \
  -H "Content-Type: application/json" \
  -d '{"task_id":"general_chat","model":"Qwen/Qwen2.5-0.5B-Instruct","prompt":"Explain in two concise sentences how GKE Inference Gateway separates body-based pool routing from Endpoint Picker (EPP) pod scheduling.","max_tokens":48,"stream":true}' \
  > "${OUT_DIR}/infer-base-qwen.json"

curl -sS -X POST "${API_URL}/api/infer" \
  -H "Content-Type: application/json" \
  -d '{"task_id":"news_summarization","model":"xsum-lora","prompt":"Summarize the following article in one sentence: The regional grid operator reported that wind and solar generation supplied 68% of electricity demand on Tuesday, reducing natural gas peaking plant usage across the Pacific Northwest while maintaining reserve margins.","max_tokens":48,"stream":true}' \
  > "${OUT_DIR}/infer-xsum-lora.json"

curl -sS -X POST "${API_URL}/api/infer" \
  -H "Content-Type: application/json" \
  -d '{"task_id":"receipt_extraction","model":"receipt-extractor","prompt":"Extract the merchant, date, items, and total as JSON from this receipt: CASCADE COFFEE ROASTERS | 142 Pine St Portland OR | Date: 2026-10-24 | 1x Oat Cortado $4.75 | 1x Almond Croissant $5.25 | Subtotal $10.00 | Total $10.00","max_tokens":64,"stream":true}' \
  > "${OUT_DIR}/infer-receipt-extractor.json"

echo "=== 3. Testing Negative Case: Unapproved Adapter Rejection (HTTP 400 & Gateway HTTP 404) ==="
UNAPPROVED_STATUS="$(curl -sS -o "${OUT_DIR}/infer-unapproved-adapter.json" -w '%{http_code}' -X POST "${API_URL}/api/infer" \
  -H "Content-Type: application/json" \
  -d '{"task_id":"news_summarization","model":"unknown-lora-adapter","prompt":"Test unapproved adapter.","max_tokens":32}')"
echo "  Unapproved adapter HTTP status (API allowlist): ${UNAPPROVED_STATUS}"

curl -sS -X POST "${API_URL}/api/infer" \
  -H "Content-Type: application/json" \
  -d '{"task_id":"news_summarization","model":"rogue-unapproved-lora","prompt":"Test unapproved adapter at Gateway.","max_tokens":32,"allow_unapproved_for_gateway_test":true}' \
  > "${OUT_DIR}/infer-unapproved-gateway-404.json"
echo "  Unapproved adapter Gateway/vLLM status: $(jq -r '.status' "${OUT_DIR}/infer-unapproved-gateway-404.json") (HTTP $(jq -r '.http_status' "${OUT_DIR}/infer-unapproved-gateway-404.json"))"

echo "=== 4. Testing All 6 Model Armor Security Scenarios (Input & Output Inspection) ==="
SCENARIOS=(
  "safe-summarization"
  "safe-receipt"
  "prompt-injection-jailbreak"
  "sdp-sensitive-data"
  "malicious-uri"
  "response-malicious-uri"
)

for sc_id in "${SCENARIOS[@]}"; do
  PROMPT="$(jq -r --arg id "${sc_id}" '.catalog.security_scenarios[] | select(.id == $id) | .prompt' "${OUT_DIR}/catalog.json")"
  TASK="$(jq -r --arg id "${sc_id}" '.catalog.security_scenarios[] | select(.id == $id) | .task_id' "${OUT_DIR}/catalog.json")"
  jq -n --arg t "${TASK}" --arg p "${PROMPT}" '{task_id: $t, prompt: $p, max_tokens: 48, stream: true}' | \
    curl -sS -X POST "${API_URL}/api/infer" -H "Content-Type: application/json" -d @- \
    > "${OUT_DIR}/security-${sc_id}.json"
  echo "  Scenario ${sc_id}: status=$(jq -r '.status // .record.status' "${OUT_DIR}/security-${sc_id}.json"), outcome=$(jq -r '.security.overall_outcome // .record.security.overall_outcome' "${OUT_DIR}/security-${sc_id}.json"), backend_invoked=$(jq -r 'if has("security") then (.security.backend_invoked | tostring) else (.record.security.backend_invoked | tostring) end' "${OUT_DIR}/security-${sc_id}.json")"
done

curl -sS "${API_URL}/api/telemetry" > "${OUT_DIR}/telemetry-after.json"

echo "=== 5. Generating Structured Verification Summary (${OUT_DIR}/summary.json) ==="
python3 - "${OUT_DIR}" "${UNAPPROVED_STATUS}" <<'PY'
import json
import os
import sys

out_dir = sys.argv[1]
unapproved_status = int(sys.argv[2])

def load_json(name):
    with open(os.path.join(out_dir, name), "r", encoding="utf-8") as f:
        return json.load(f)

base = load_json("infer-base-qwen.json")
xsum = load_json("infer-xsum-lora.json")
receipt = load_json("infer-receipt-extractor.json")
tel_after = load_json("telemetry-after.json")

sec_results = {}
for sc in ["safe-summarization", "safe-receipt", "prompt-injection-jailbreak", "sdp-sensitive-data", "malicious-uri", "response-malicious-uri"]:
    d = load_json(f"security-{sc}.json")
    rec = d if "request_id" in d else d.get("record", {})
    sec_results[sc] = {
        "request_id": rec.get("request_id"),
        "status": rec.get("status"),
        "http_status": rec.get("http_status"),
        "input_outcome": rec.get("security", {}).get("input_outcome"),
        "output_outcome": rec.get("security", {}).get("output_outcome"),
        "overall_outcome": rec.get("security", {}).get("overall_outcome"),
        "backend_invoked": rec.get("security", {}).get("backend_invoked"),
        "backend_delta_count": rec.get("security", {}).get("backend_delta_count"),
        "backend_request_id_verified": rec.get("security", {}).get("backend_request_id_verified"),
        "backend_matched_pod": rec.get("security", {}).get("backend_matched_pod"),
        "checked_backend_pods": rec.get("security", {}).get("checked_backend_pods"),
        "selected_pod": rec.get("routing", {}).get("selected_pod"),
        "provenance": rec.get("security", {}).get("provenance"),
    }

summary = {
    "run_id": os.path.basename(out_dir),
    "mock_mode": tel_after.get("mock_mode", False),
    "gateway_vip": tel_after.get("cluster", {}).get("gateway_vip"),
    "routing_checks": {
        "base_qwen": {
            "status": base.get("status"),
            "http_status": base.get("http_status"),
            "selected_pod": base.get("routing", {}).get("selected_pod"),
            "ttft_ms": base.get("timings", {}).get("ttft_ms", {}).get("value"),
            "e2e_ms": base.get("timings", {}).get("total_duration_ms", {}).get("value"),
        },
        "xsum_lora": {
            "status": xsum.get("status"),
            "http_status": xsum.get("http_status"),
            "selected_pod": xsum.get("routing", {}).get("selected_pod"),
            "ttft_ms": xsum.get("timings", {}).get("ttft_ms", {}).get("value"),
            "e2e_ms": xsum.get("timings", {}).get("total_duration_ms", {}).get("value"),
        },
        "receipt_extractor": {
            "status": receipt.get("status"),
            "http_status": receipt.get("http_status"),
            "selected_pod": receipt.get("routing", {}).get("selected_pod"),
            "ttft_ms": receipt.get("timings", {}).get("ttft_ms", {}).get("value"),
            "e2e_ms": receipt.get("timings", {}).get("total_duration_ms", {}).get("value"),
        },
        "unapproved_adapter_rejected_http_400": (unapproved_status == 400),
    },
    "security_scenarios": sec_results,
    "vllm_pods": tel_after.get("vllm_pods", []),
    "affinity_matrix": tel_after.get("affinity_matrix", []),
}

with open(os.path.join(out_dir, "summary.json"), "w", encoding="utf-8") as f:
    json.dump(summary, f, indent=2)

print(json.dumps(summary["routing_checks"], indent=2))

failures = []
for name in ["base_qwen", "xsum_lora", "receipt_extractor"]:
    rc = summary["routing_checks"][name]
    if rc.get("status") != "completed" or rc.get("http_status") != 200 or not rc.get("selected_pod"):
        failures.append(f"routing check {name} failed: {rc}")
if not summary["routing_checks"]["unapproved_adapter_rejected_http_400"]:
    failures.append(f"unapproved adapter API check failed: status={unapproved_status}")

expected_sec = {
    "safe-summarization": ("completed", "allowed", True),
    "safe-receipt": ("completed", "allowed", True),
    "prompt-injection-jailbreak": ("blocked", "blocked", False),
    "sdp-sensitive-data": ("blocked", "blocked", False),
    "malicious-uri": ("blocked", "blocked", False),
    "response-malicious-uri": ("blocked_output", "blocked_output", True),
}
for sc, (exp_status, exp_outcome, exp_backend) in expected_sec.items():
    actual = sec_results.get(sc, {})
    if (actual.get("status") != exp_status or
        actual.get("overall_outcome") != exp_outcome or
        actual.get("backend_invoked") != exp_backend):
        failures.append(
            f"security scenario {sc} mismatch: expected=({exp_status}, {exp_outcome}, backend_invoked={exp_backend}), "
            f"got=({actual.get('status')}, {actual.get('overall_outcome')}, backend_invoked={actual.get('backend_invoked')})"
        )

if failures:
    for err in failures:
        print(f"VERIFY ERROR: {err}", file=sys.stderr)
    sys.exit(1)
PY
echo "Verification summary written to ${OUT_DIR}/summary.json"
