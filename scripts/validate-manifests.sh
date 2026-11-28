#!/usr/bin/env bash
set -euo pipefail

echo "=== Validating Kubernetes Manifests & Security Guardrails ==="
python3 - <<'PY'
import glob
import sys
import yaml

files = sorted(glob.glob("deploy/**/*.yaml", recursive=True))
if not files:
    print("ERROR: No manifests found in deploy/", file=sys.stderr)
    sys.exit(1)

doc_count = 0
for path in files:
    with open(path, "r", encoding="utf-8") as f:
        docs = list(yaml.safe_load_all(f))
    for d in docs:
        if d is None:
            continue
        if path.endswith("-values.yaml"):
            continue
        doc_count += 1
        api = d.get("apiVersion")
        kind = d.get("kind")
        meta = d.get("metadata", {})
        name = meta.get("name")
        if not api or not kind or not name:
            print(f"ERROR: Invalid manifest in {path}: missing apiVersion/kind/metadata.name", file=sys.stderr)
            sys.exit(1)
        text = yaml.dump(d)
        if "nvidia.com/gpu" in text or "google.com/tpu" in text:
            print(f"ERROR: Forbidden accelerator request found in {path}", file=sys.stderr)
            sys.exit(1)
        if kind == "Gateway":
            gw_class = d.get("spec", {}).get("gatewayClassName", "")
            if gw_class != "gke-l7-rilb":
                print(f"ERROR: Gateway {name} in {path} uses {gw_class}; must use internal gke-l7-rilb", file=sys.stderr)
                sys.exit(1)

print(f"Validated {doc_count} Kubernetes resources across {len(files)} manifest files (0 GPU/TPU requests, internal gke-l7-rilb verified).")
PY
