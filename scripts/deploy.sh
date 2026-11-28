#!/usr/bin/env bash
set -euo pipefail

NAMESPACE="gke-intelligent-inference-gateway-lab"

echo "=== 1. Installing Gateway API Inference Extension CRDs (v1.5.0) ==="
kubectl apply -f https://github.com/kubernetes-sigs/gateway-api-inference-extension/releases/download/v1.5.0/manifests.yaml

echo "=== 2. Applying Namespace & Observability Stack ==="
kubectl apply -f deploy/namespace/namespace.yaml
kubectl apply -f deploy/observability/prometheus.yaml
kubectl apply -f deploy/observability/otel-collector.yaml
kubectl apply -f deploy/observability/jaeger.yaml
kubectl apply -f deploy/observability/network-policies.yaml

echo "=== 3. Applying vLLM CPU Pods & Adapter ConfigMaps ==="
kubectl apply -f deploy/model-serving/bbr-adapters-configmap.yaml
kubectl apply -f deploy/model-serving/vllm-pod-a.yaml
kubectl apply -f deploy/model-serving/vllm-pod-b.yaml

echo "=== 4. Applying llm-d InferencePool, EPP, Body-Based Router, & InferenceObjectives ==="
kubectl apply -f deploy/llm-d/rbac-metrics-reader.yaml
kubectl apply -f deploy/llm-d/inferencepool-and-epp.yaml
kubectl apply -f deploy/llm-d/body-based-router.yaml
kubectl apply -f deploy/llm-d/inference-objectives.yaml

echo "=== 5. Applying GKE Inference Gateway, HTTPRoute, & Model Armor GCPTrafficExtension ==="
kubectl apply -f deploy/gateway/gateway.yaml
kubectl apply -f deploy/gateway/httproute.yaml
kubectl apply -f deploy/model-armor/gcp-traffic-extension.yaml

echo "=== 6. Applying Observer API & Web UI ==="
kubectl apply -f deploy/observer-api/observer-api.yaml
kubectl apply -f deploy/observer-api/web.yaml

echo "=== 7. Waiting for Core Deployments to Become Available ==="
kubectl -n "${NAMESPACE}" rollout status deployment/prometheus --timeout=180s
kubectl -n "${NAMESPACE}" rollout status deployment/otel-collector --timeout=180s
kubectl -n "${NAMESPACE}" rollout status deployment/jaeger --timeout=180s
kubectl -n "${NAMESPACE}" rollout status deployment/giigl-qwen-pool-epp --timeout=240s
kubectl -n "${NAMESPACE}" rollout status deployment/giigl-body-based-router --timeout=240s
kubectl -n "${NAMESPACE}" rollout status deployment/giigl-observer-api --timeout=240s
kubectl -n "${NAMESPACE}" rollout status deployment/giigl-web --timeout=240s
kubectl -n "${NAMESPACE}" rollout status deployment/giigl-vllm-a --timeout=600s
kubectl -n "${NAMESPACE}" rollout status deployment/giigl-vllm-b --timeout=600s

echo "=== Deployment Status ==="
kubectl -n "${NAMESPACE}" get pods,svc,gateway,httproute,inferencepool,gcptrafficextension,gcproutingextension -o wide
