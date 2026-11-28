# ADR 002: Internal GKE Inference Gateway (`gke-l7-rilb`) for Zero-Exposure Security

- **Status**: Accepted
- **Date**: 2026-10-27

## Context
Section 10 requires that we never expose an unauthenticated, unrestricted inference service, vLLM port, EPP port, or telemetry backend to the public internet, while still exercising the real GKE Inference Gateway (`Gateway`, `HTTPRoute`, `GCPRoutingExtension`, `GCPTrafficExtension`, `InferencePool`, and `llm-d` EPP).

## Findings
GKE Inference Gateway officially supports two `GatewayClass` resources:
1. `gke-l7-regional-external-managed` (Regional External Application Load Balancer)
2. `gke-l7-rilb` (Regional Internal Application Load Balancer)

Both classes are backed by Google Cloud's regional managed Envoy proxy fleet using the `REGIONAL_MANAGED_PROXY` subnet (`10.10.1.0/24`) and support `GCPRoutingExtension` (Body-Based Router), `GCPTrafficExtension` (Model Armor), and `InferencePool` (`ext_proc` to EPP).

## Decision
Use **`gke-l7-rilb`** for `Gateway/giigl-inference-gateway`. The Gateway receives a private VPC IP (`10.10.0.x`) unreachable from the public internet. The in-cluster Go Observer API and verification/benchmark runners send all traffic through this internal Gateway VIP, and developers access the Web UI and Observer API via authenticated `kubectl port-forward`.
