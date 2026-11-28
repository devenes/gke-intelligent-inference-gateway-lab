#!/usr/bin/env bash
set -euo pipefail

PROJECT_ID="${GCP_PROJECT_ID:-your-gcp-project-id}"
REGION="${GCP_REGION:-us-west1}"

echo "=== Preflight Check: Project=${PROJECT_ID}, Region=${REGION} ==="
PROJ_NUM="$(gcloud projects describe "${PROJECT_ID}" --format='value(projectNumber)')"
echo "  Verified Project Number: ${PROJ_NUM}"

BILLING_ENABLED="$(gcloud billing projects describe "${PROJECT_ID}" --format='value(billingEnabled)')"
if [[ "${BILLING_ENABLED}" != "True" && "${BILLING_ENABLED}" != "true" ]]; then
  echo "ERROR: Billing is not enabled on ${PROJECT_ID}" >&2
  exit 1
fi
echo "  Verified Billing Enabled: ${BILLING_ENABLED}"

TOKEN="$(gcloud auth print-access-token)"
HTTP_CODE="$(curl -sS -o /dev/null -w '%{http_code}' \
  -H "Authorization: Bearer ${TOKEN}" \
  -H "x-goog-user-project: ${PROJECT_ID}" \
  "https://modelarmor.${REGION}.rep.googleapis.com/v1/projects/${PROJECT_ID}/locations/${REGION}/templates")"

if [[ "${HTTP_CODE}" != "200" ]]; then
  echo "ERROR: Model Armor regional endpoint in ${REGION} returned HTTP ${HTTP_CODE}" >&2
  exit 1
fi
echo "  Verified Model Armor Regional API (modelarmor.${REGION}.rep.googleapis.com): HTTP ${HTTP_CODE}"
echo "Preflight check passed."
