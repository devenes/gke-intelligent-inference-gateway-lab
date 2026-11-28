#!/usr/bin/env bash
set -euo pipefail

echo "=== GKE Intelligent Inference Gateway Lab: Doctor ==="
REQUIRED_TOOLS=(git go node pnpm python3 gcloud kubectl helm terraform docker jq curl)
for tool in "${REQUIRED_TOOLS[@]}"; do
  if ! command -v "${tool}" >/dev/null 2>&1; then
    echo "ERROR: Missing required tool: ${tool}" >&2
    exit 1
  fi
  printf "  [OK] %-12s -> %s\n" "${tool}" "$(command -v "${tool}")"
done

echo ""
echo "=== Disk Space Check ==="
df -h .
echo "Doctor check passed."
