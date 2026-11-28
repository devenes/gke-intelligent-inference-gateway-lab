#!/usr/bin/env bash
set -euo pipefail

PROJECT_ID="${GCP_PROJECT_ID:-your-gcp-project-id}"
REGION="${GCP_REGION:-us-west1}"
REPO="giigl-repo"
TAG="${IMAGE_TAG:-v0.1.0}"
REGISTRY="${REGION}-docker.pkg.dev/${PROJECT_ID}/${REPO}"

echo "=== Configuring Docker Auth for ${REGION}-docker.pkg.dev ==="
gcloud auth configure-docker "${REGION}-docker.pkg.dev" --quiet

echo "=== Building and Pushing Observer API (${REGISTRY}/observer-api:${TAG}) ==="
docker buildx build \
  --platform linux/amd64 \
  -t "${REGISTRY}/observer-api:${TAG}" \
  --push \
  apps/api

echo "=== Building and Pushing Web UI (${REGISTRY}/web:${TAG}) ==="
docker buildx build \
  --platform linux/amd64 \
  -t "${REGISTRY}/web:${TAG}" \
  --push \
  apps/web

echo "Images built and pushed to ${REGISTRY}."
