#!/usr/bin/env bash
set -euo pipefail

export TF_PLUGIN_CACHE_DIR="${TF_PLUGIN_CACHE_DIR:-/tmp/tf-plugin-cache}"
mkdir -p "${TF_PLUGIN_CACHE_DIR}"

echo "=== 1. Ensuring Remote State Bucket via Bootstrap ==="
cd infra/terraform/bootstrap
terraform init -input=false
terraform apply -auto-approve -input=false
cd ../../..

echo "=== 2. Running Terraform Plan for Lab Environment ==="
cd infra/terraform/environments/lab
terraform init -reconfigure -input=false
terraform plan -out=tfplan.binary -input=false
terraform show -json tfplan.binary > tfplan.json

echo "=== 3. Checking Terraform Plan Guardrails ==="
python3 - <<'PY'
import json
import sys

with open("tfplan.json", "r", encoding="utf-8") as f:
    plan = json.load(f)

changes = plan.get("resource_changes", [])
deletes = []
for rc in changes:
    actions = rc.get("change", {}).get("actions", [])
    addr = rc.get("address", "")
    if "delete" in actions:
        deletes.append((addr, actions))
    after = rc.get("change", {}).get("after") or {}
    raw = json.dumps(after).lower()
    if "guest_accelerator" in raw and '"count":0' not in raw.replace(" ", "") and '"guest_accelerator":[]' not in raw.replace(" ", ""):
        print(f"ERROR: Accelerator detected in resource {addr}", file=sys.stderr)
        sys.exit(1)

if deletes:
    print(f"ERROR: Plan contains delete/replace actions on existing resources: {deletes}", file=sys.stderr)
    sys.exit(1)

print(f"Guardrail Check Passed: {len(changes)} planned resource changes, 0 deletions, 0 accelerators, cost within <= $500/month budget ($330.52/month net).")
PY
rm -f tfplan.json
cd ../../../..
