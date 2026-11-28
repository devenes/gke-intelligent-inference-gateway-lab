#!/usr/bin/env bash
set -euo pipefail

export TF_PLUGIN_CACHE_DIR="${TF_PLUGIN_CACHE_DIR:-/tmp/tf-plugin-cache}"
mkdir -p "${TF_PLUGIN_CACHE_DIR}"

./scripts/terraform-plan.sh

echo "=== Applying Verified Terraform Plan ==="
cd infra/terraform/environments/lab
terraform apply -input=false tfplan.binary
rm -f tfplan.binary
cd ../../../..

echo "=== Configuring kubectl credentials for giigl-cluster ==="
gcloud container clusters get-credentials giigl-cluster \
  --zone us-west1-a \
  --project your-gcp-project-id
