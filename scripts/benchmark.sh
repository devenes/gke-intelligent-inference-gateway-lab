#!/usr/bin/env bash
set -euo pipefail

NAMESPACE="gke-intelligent-inference-gateway-lab"
RUN_ID="${RUN_ID:-bench-$(date -u +%Y%m%d-%H%M%S)}"
OUT_DIR="$(pwd)/artifacts/benchmarks/${RUN_ID}"
mkdir -p "${OUT_DIR}"

API_PORT="${BENCH_API_PORT:-18081}"
kubectl -n "${NAMESPACE}" port-forward svc/giigl-observer-api "${API_PORT}:8080" >/tmp/giigl-pf-bench.log 2>&1 &
PF_PID=$!
trap 'kill ${PF_PID} >/dev/null 2>&1 || true' EXIT
sleep 3

API_URL="http://127.0.0.1:${API_PORT}"

WARMUP_COUNT="${WARMUP_COUNT:-3}"
SERIAL_SAMPLES="${SERIAL_SAMPLES:-20}"
ARMOR_SAMPLES="${ARMOR_SAMPLES:-20}"
CONC_SAMPLES="${CONC_SAMPLES:-15}"

echo "=== Running Benchmark Suite Against ${API_URL} (Output: ${OUT_DIR}) ==="
cd apps/api
go run ./cmd/benchmark -api-url "${API_URL}" -out-dir "${OUT_DIR}" -type "adapter_comparison" -warmup "${WARMUP_COUNT}" -samples "${SERIAL_SAMPLES}" -concurrency 1 -max-tokens 48
go run ./cmd/benchmark -api-url "${API_URL}" -out-dir "${OUT_DIR}" -type "model_armor_overhead" -warmup "${WARMUP_COUNT}" -samples "${ARMOR_SAMPLES}" -concurrency 1 -max-tokens 48
go run ./cmd/benchmark -api-url "${API_URL}" -out-dir "${OUT_DIR}" -type "concurrent_lora_affinity" -warmup "${WARMUP_COUNT}" -samples "${CONC_SAMPLES}" -concurrency 2 -max-tokens 32
go run ./cmd/benchmark -api-url "${API_URL}" -out-dir "${OUT_DIR}" -type "security_matrix" -warmup 0 -samples 1 -concurrency 1 -max-tokens 32
cd ../..

python3 - "${OUT_DIR}" <<'PY'
import csv
import datetime
import json
import os
import sys

out_dir = sys.argv[1]
names = ["adapter_comparison", "model_armor_overhead", "concurrent_lora_affinity", "security_matrix"]
reports = []
for name in names:
    p = os.path.join(out_dir, f"{name}.json")
    if os.path.exists(p):
        with open(p, "r", encoding="utf-8") as f:
            reports.append(json.load(f))

summary_path = os.path.join(out_dir, "benchmark-suite-summary.json")
with open(summary_path, "w", encoding="utf-8") as f:
    json.dump({
        "generated_at": datetime.datetime.now(datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"),
        "reports": reports,
    }, f, indent=2)

csv_path = os.path.join(out_dir, "samples.csv")
with open(csv_path, "w", newline="", encoding="utf-8") as f:
    w = csv.writer(f)
    w.writerow([
        "experiment_type", "group_id", "request_id", "task_id", "model_id",
        "selected_pod", "security_mode", "armor_outcome", "backend_invoked",
        "http_status", "ttft_ms", "mean_itl_ms", "total_duration_ms", "output_tokens", "provenance"
    ])
    for rep in reports:
        for g in rep.get("groups", []):
            for s in g.get("samples", []):
                w.writerow([
                    rep.get("experiment_type"),
                    g.get("group_id"),
                    s.get("request_id"),
                    s.get("routing", {}).get("application_task_id"),
                    s.get("routing", {}).get("mapped_model_id"),
                    s.get("routing", {}).get("selected_pod"),
                    s.get("security", {}).get("security_mode"),
                    s.get("security", {}).get("overall_outcome"),
                    s.get("security", {}).get("backend_invoked"),
                    s.get("http_status"),
                    s.get("timings", {}).get("ttft_ms", {}).get("value"),
                    s.get("timings", {}).get("mean_itl_ms", {}).get("value"),
                    s.get("timings", {}).get("total_duration_ms", {}).get("value"),
                    s.get("timings", {}).get("output_tokens"),
                    s.get("provenance"),
                ])

md_path = os.path.join(out_dir, "summary.md")
total_errors = 0
armor_groups = {}
with open(md_path, "w", encoding="utf-8") as f:
    f.write(f"# Live Benchmark Report (`{os.path.basename(out_dir)}`)\n\n")
    f.write("| Experiment | Group | Model / Adapter | Warmup | n (Ok/Blk/Err) | TTFT min / p50 / p95 / max / mean (ms) | ITL p50 / p95 / mean (ms) | E2E min / p50 / p95 / max / mean (ms) | Mean Tok/s | Endpoint Distribution | Armor Verdict |\n")
    f.write("|---|---|---|---|---|---|---|---|---|---|---|\n")
    for rep in reports:
        exp = rep.get("experiment_type")
        for g in rep.get("groups", []):
            total_errors += int(g.get("error_count", 0))
            if exp == "model_armor_overhead":
                armor_groups[g.get("group_id")] = g
            ttft = g.get("ttft_ms", {})
            itl = g.get("itl_ms", {})
            e2e = g.get("e2e_latency_ms", {})
            f.write(
                f"| `{exp}` | {g.get('label')} | `{g.get('model_id')}` | {g.get('warmup_requests', 0)} | "
                f"{g.get('total_requests')} ({g.get('success_count')}/{g.get('blocked_count')}/{g.get('error_count')}) | "
                f"{ttft.get('min')} / {ttft.get('p50')} / {ttft.get('p95')} / {ttft.get('max')} / {ttft.get('mean')} | "
                f"{itl.get('p50')} / {itl.get('p95')} / {itl.get('mean')} | "
                f"{e2e.get('min')} / {e2e.get('p50')} / {e2e.get('p95')} / {e2e.get('max')} / {e2e.get('mean')} | "
                f"{g.get('mean_throughput_tok_sec')} | "
                f"`{json.dumps(g.get('endpoint_distribution', {}))}` | "
                f"`{json.dumps(g.get('armor_outcomes', {}))}` |\n"
            )
    if "protected_model_armor" in armor_groups and "uninspected_benchmark" in armor_groups:
        enf = armor_groups["protected_model_armor"]
        byp = armor_groups["uninspected_benchmark"]
        f.write("\n## Observed Path-to-Path Latency Comparison (`/v1/chat/completions` vs. `/benchmark-no-armor/v1/chat/completions`)\n\n")
        f.write("> **Interpretation Note:** Both paths enter `Gateway/giigl-inference-gateway` (`10.10.0.5:80`) and traverse `GCPRoutingExtension` (`bbr`). ")
        f.write("The protected path (`/v1/chat/completions`) matches `GCPTrafficExtension` (`request.path.startsWith(\"/v1/\")`) for synchronous Model Armor input/output inspection and `HTTPRoute` Rule 1 (`X-Gateway-Model-Name` header match + `/v1` prefix). ")
        f.write("The uninspected benchmark path (`/benchmark-no-armor/v1/chat/completions`) skips `GCPTrafficExtension` by path prefix and matches `HTTPRoute` Rule 2 (`URLRewrite` prefix replacement `/benchmark-no-armor/v1` -> `/v1`). ")
        f.write("Because the two paths traverse distinct `HTTPRoute` rules/backend services and sequential multi-pod scheduling across two vLLM pods sharing a single CPU node, these deltas represent an **observed path-to-path latency comparison** rather than isolated Model Armor RPC latency alone.\n\n")
        f.write("| Metric | Statistic | Protected (`/v1/chat/completions`) | Uninspected (`/benchmark-no-armor/v1`) | Delta (`Protected - Uninspected`) | Relative Delta |\n")
        f.write("|---|---|---:|---:|---:|---:|\n")
        for metric_label, key in [("TTFT (ms)", "ttft_ms"), ("E2E Latency (ms)", "e2e_latency_ms")]:
            for stat in ["min", "p50", "p95", "max", "mean"]:
                v_enf = enf.get(key, {}).get(stat)
                v_byp = byp.get(key, {}).get(stat)
                if v_enf is not None and v_byp is not None:
                    delta = round(v_enf - v_byp, 2)
                    pct = round((delta / v_byp) * 100.0, 2) if v_byp else 0.0
                    f.write(f"| {metric_label} | `{stat}` | {v_enf:.2f} | {v_byp:.2f} | {delta:+.2f} ms | {pct:+.2f}% |\n")
print(f"Generated {summary_path}, {csv_path}, and {md_path}")
if total_errors > 0:
    print(f"ERROR: benchmark suite recorded {total_errors} failed requests across groups", file=sys.stderr)
    sys.exit(1)
PY

echo "Benchmark artifacts saved in ${OUT_DIR}"
ls -lh "${OUT_DIR}"
