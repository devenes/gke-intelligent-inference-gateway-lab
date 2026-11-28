# Troubleshooting Guide — GKE Intelligent Inference Gateway Lab

## 1. Model Armor `403 PERMISSION_DENIED` on Global Endpoint
- **Symptom**: Calling `https://modelarmor.googleapis.com/v1/projects/your-gcp-project-id/locations/us-west1/templates` returns `403 Read access to project 'your-gcp-project-id' was denied`.
- **Root Cause**: Model Armor uses Regional Endpoints (REP). Requests must target the regional endpoint `https://modelarmor.us-west1.rep.googleapis.com/v1/...`.
- **Resolution**: Always use `modelarmor.us-west1.rep.googleapis.com` in `GCPTrafficExtension.spec.extensionChains[].extensions[].googleAPIServiceName` and REST calls.

## 2. `GCPTrafficExtension` Not Reaching `Programmed=True`
- **Symptom**: `kubectl describe gcptrafficextension giigl-model-armor-extension -n gke-intelligent-inference-gateway-lab` shows `Programmed=False` or permission error.
- **Root Cause**: The Google-managed Service Extensions service agent (`service-123456789012@gcp-sa-dep.iam.gserviceaccount.com`) is missing `roles/modelarmor.calloutUser`, `roles/modelarmor.user`, `roles/serviceusage.serviceUsageConsumer`, or `roles/container.admin`, or the template region does not match the cluster region.
- **Resolution**: Verify IAM bindings via `infra/terraform/modules/iam/main.tf` and confirm `google_model_armor_template.llm_safety` exists in `us-west1`.

## 3. `vllm:lora_requests_info` Marked Stale During Heavy CPU Generation
- **Symptom**: EPP logs show endpoint metrics discarded as stale during multi-second CPU prefill/decode passes.
- **Root Cause**: `llm-d-router-endpoint-picker:v1.0.0` defaults `--metrics-staleness-threshold` to `2s`. On CPU inference, scraping `/metrics` during a long generation step can take `1–3s`.
- **Resolution**: Set `--metrics-staleness-threshold=15s` and `--refresh-metrics-interval=500ms` on `Deployment/giigl-qwen-pool-epp` (configured in `deploy/llm-d/inferencepool-and-epp.yaml`).

## 4. `vllm:lora_requests_info` Shows Empty `running_lora_adapters=""` When Idle
- **Symptom**: Scraping `/metrics` when no request is in flight shows `vllm:lora_requests_info{max_lora="1",running_lora_adapters="",waiting_lora_adapters=""}`.
- **Root Cause**: By design in `vllm/v1/metrics/stats.py` (`LoRARequestStates`), `running_lora_adapters` reflects **in-flight active requests**, whereas static registered adapters are listed in `/v1/models`.
- **Resolution**: The Observer API and Adapter Explorer distinguish **Registered Static Adapters** (from `/v1/models`) from **Active In-Flight / Waiting Adapters** (from `vllm:lora_requests_info`). To observe `lora-affinity-scorer` scoring `1.0` vs `0.8` (or `0.0` vs `0.8`), issue concurrent/overlapping adapter requests using the routing test suite or Experiments screen.

## 5. Gateway Stuck in `Programmed=False` (Proxy-Only Subnet Missing)
- **Symptom**: `Gateway/giigl-inference-gateway` (`gke-l7-rilb`) fails to allocate a load balancer IP.
- **Root Cause**: Regional Application Load Balancers on GKE require an active `REGIONAL_MANAGED_PROXY` subnetwork in the same region and VPC.
- **Resolution**: Verify `google_compute_subnetwork.proxy_only` (`10.10.1.0/24`, `purpose = "REGIONAL_MANAGED_PROXY"`, `role = "ACTIVE"`) exists in `giigl-vpc` (`us-west1`).
