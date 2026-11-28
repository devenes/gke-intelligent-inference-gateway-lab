# Deployment & Operations Runbook — GKE Intelligent Inference Gateway Lab

## 1. Prerequisites

- **GCP Project**: `your-gcp-project-id` (`123456789012`)
- **Region / Zone**: `us-west1` / `us-west1-a`
- **Verified Local Tooling**:
  - `gcloud` (`>= 500.0.0`)
  - `kubectl` (`>= v1.30`)
  - `terraform` (`>= v1.6.0`)
  - `helm` (`>= v3.14` / `v4.x`)
  - `docker` with `buildx`
  - `go` (`>= 1.24`)
  - `node` (`>= v22`) & `pnpm` (`>= 10`)

---

## 2. Step-by-Step Provisioning & Deployment

### Step 1: Preflight & Local Quality Gates
```bash
make doctor
make preflight
make validate
make test
```

### Step 2: Bootstrap Isolated Terraform State & Apply Cloud Infrastructure
```bash
make terraform-plan
make terraform-apply
```
This provisions:
- Isolated GCS state bucket `giigl-tfstate-123456789012` (versioned, uniform bucket-level access, public access enforced)
- VPC `giigl-vpc`, node subnet `giigl-nodes-subnet` (`10.10.0.0/24`), regional managed proxy subnet `giigl-proxy-only` (`10.10.1.0/24`), Cloud Router & Cloud NAT, and firewall rules
- Least-privilege IAM service accounts (`giigl-node-sa`, `giigl-observer-sa`) and Service Extensions Model Armor callout bindings (`service-123456789012@gcp-sa-dep.iam.gserviceaccount.com`)
- Zonal GKE Standard cluster `giigl-cluster` in `us-west1-a` with `1x c3-standard-8` CPU node (`giigl-cpu-pool`)
- Artifact Registry repository `giigl-repo` in `us-west1`
- Google Cloud Model Armor template `projects/your-gcp-project-id/locations/us-west1/templates/giigl-llm-safety`

### Step 3: Build & Push Observer API and Web UI Images
```bash
make build
```

### Step 4: Deploy Kubernetes Stack
```bash
make deploy
```
Applies in dependency order:
1. Namespace `gke-intelligent-inference-gateway-lab`
2. Gateway API Inference Extension CRDs (`v1.5.0`)
3. Observability stack (`prometheus`, `otel-collector`, `jaeger`) and `NetworkPolicy`
4. vLLM CPU multi-LoRA deployments (`giigl-vllm-a`, `giigl-vllm-b`) and BBR adapter allowlist `ConfigMap/giigl-qwen-adapters`
5. `InferencePool/giigl-qwen-pool`, `llm-d` Endpoint Picker (`giigl-qwen-pool-epp`), `InferenceObjective`s, `GCPBackendPolicy`, and `HealthCheckPolicy`
6. GKE Inference Gateway (`Gateway/giigl-inference-gateway`, `gatewayClassName: gke-l7-rilb`), Body-Based Router (`giigl-body-based-router` + `GCPRoutingExtension`), `GCPTrafficExtension/giigl-model-armor-extension`, and `HTTPRoute/giigl-inference-route`
7. Go Observer API (`giigl-observer-api`) and React Web UI (`giigl-web`)

---

## 3. Secure Local Access (`kubectl port-forward`)

Because the GKE Inference Gateway uses `gke-l7-rilb` (Regional Internal Application Load Balancer) and all in-cluster services are `ClusterIP`, **no unauthenticated public inference endpoint is exposed to the internet**.

To access the UI and Go Observer API locally:
```bash
kubectl port-forward -n gke-intelligent-inference-gateway-lab svc/giigl-observer-api 18080:8080 &
kubectl port-forward -n gke-intelligent-inference-gateway-lab svc/giigl-web 15173:8080 &
```
- **Web UI**: `http://127.0.0.1:15173`
- **Go Observer API**: `http://127.0.0.1:18080`

---

## 4. Live Verification & Benchmarks

```bash
make verify
make benchmark
make report
```

> [!NOTE]
> Per project operational policy, **the deployed environment is intentionally left running after verification and is not automatically torn down**.
