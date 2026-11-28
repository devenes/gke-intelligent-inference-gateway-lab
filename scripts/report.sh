#!/usr/bin/env bash
set -euo pipefail

echo "=== Latest Test Result Summaries ==="
find artifacts/test-results -name "summary.json" -maxdepth 2 -print -exec head -n 45 {} \;

echo ""
echo "=== Latest Benchmark Summaries ==="
find artifacts/benchmarks -name "summary.md" -maxdepth 2 -print -exec cat {} \;
