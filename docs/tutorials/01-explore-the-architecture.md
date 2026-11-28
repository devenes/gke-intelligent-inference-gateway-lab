# Tutorial 01: Explore the Architecture & Inspect Live Gateway Resources

## 1. Learning Objectives
By completing this tutorial, you will:
- Navigate the repository layout across `infra/terraform/`, `deploy/`, `apps/`, `scripts/`, and `artifacts/`.
- Distinguish **control-plane configuration resources** (`Gateway`, `HTTPRoute`, `GCPTrafficExtension`, `GCPRoutingExtension`, `InferencePool`, `InferenceObjective`) from **data-plane serving pods** (`giigl-vllm-a`, `giigl-vllm-b`, `giigl-qwen-pool-epp`, `giigl-body-based-router`).
- Verify readiness conditions (`Accepted=True`, `Programmed=True`, `ResolvedRefs=True`) on the live GKE cluster using read-only commands.

## 2. Required Background Knowledge
- Basic familiarity with `kubectl` (`get`, `describe`, `-o yaml`) and Kubernetes namespaces.
- High-level familiarity with L7 HTTP load balancers and reverse proxies.

## 3. Concepts Explained Before the Lab
- **Why Gateway API Instead of `Ingress`?** Standard Kubernetes `Ingress` lacks native support for inference pool scheduling (`InferencePool`), body-based header extraction (`GCPRoutingExtension`), and request/response safety callouts (`GCPTrafficExtension`).
- **Regional Internal Gateway (`gke-l7-rilb`):** In this lab, `Gateway/giigl-inference-gateway` uses `gatewayClassName: gke-l7-rilb`. Google Cloud provisions an internal regional Envoy proxy fleet in the `REGIONAL_MANAGED_PROXY` subnet (`10.10.1.0/24`) with private VIP `10.10.0.5:80` in `giigl-nodes-subnet` (`10.10.0.0/24`).

## 4. Prerequisites
- Working directory: `gke-intelligent-inference-gateway-lab`
- `kubectl` configured for cluster `giigl-cluster` (`us-west1-a`, project `your-gcp-project-id`), or access to the captured audit snapshot in [`artifacts/test-results/audit-20261027-200430/`](../../artifacts/test-results/audit-20261027-200430/01-live-environment-status.txt).

---

## 5. Step-by-Step Hands-On Walkthrough

### Step 1: Inspect the Repository Structure and Run Static Manifest Validation
Run the offline manifest validator to see how the `47` Kubernetes resources across `19` YAML files are organized and checked for CPU-only and internal-gateway guardrails:

```bash
./scripts/validate-manifests.sh
```

**Expected Output:**
```text
=== Validating Kubernetes Manifests & Security Guardrails ===
Validated 47 Kubernetes resources across 19 manifest files (0 GPU/TPU requests, internal gke-l7-rilb verified).
```

### Step 2: Check Node Pool Sizing and Verify Zero Accelerators (Read-Only)
Inspect the GKE node pool and verify that the lab runs on a single `c3-standard-8` CPU node (`8 vCPU`, `32 GiB RAM`, Intel Sapphire Rapids AMX BF16) with zero GPUs/TPUs:

```bash
kubectl get nodes -o wide
```

**Expected Output (from [`01-live-environment-status.txt`](../../artifacts/test-results/audit-20261027-200430/01-live-environment-status.txt)):**
```text
NAME                                             STATUS   ROLES    AGE   VERSION               INTERNAL-IP   EXTERNAL-IP   OS-IMAGE                             KERNEL-VERSION   CONTAINER-RUNTIME
gke-giigl-cluster-giigl-cpu-pool-aa518733-dstj   Ready    <none>   99m   v1.36.4-gke.2046003   10.10.0.4     <none>        Container-Optimized OS from Google   6.6.134+         containerd://2.0.7
```

### Step 3: Inspect All Running Pods in `gke-intelligent-inference-gateway-lab`
```bash
kubectl -n gke-intelligent-inference-gateway-lab get pods -o wide
```

**Expected Output:**
```text
NAME                                       READY   STATUS    RESTARTS   AGE   IP           NODE
giigl-body-based-router-575674dc4d-w7p2l   1/1     Running   0          99m   10.20.0.19   gke-giigl-cluster-giigl-cpu-pool-aa518733-dstj
giigl-observer-api-5f458b5bc9-pv89q        1/1     Running   0          99m   10.20.0.22   gke-giigl-cluster-giigl-cpu-pool-aa518733-dstj
giigl-qwen-pool-epp-5cf48bb7c7-8tjqp       1/1     Running   0          99m   10.20.0.18   gke-giigl-cluster-giigl-cpu-pool-aa518733-dstj
giigl-vllm-a-6bcf4b4d89-vz88c              1/1     Running   0          99m   10.20.0.16   gke-giigl-cluster-giigl-cpu-pool-aa518733-dstj
giigl-vllm-b-6fd8776fc5-mpj25              1/1     Running   0          99m   10.20.0.17   gke-giigl-cluster-giigl-cpu-pool-aa518733-dstj
giigl-web-7c6b49d778-wst59                 1/1     Running   0          99m   10.20.0.21   gke-giigl-cluster-giigl-cpu-pool-aa518733-dstj
jaeger-67689dcb59-twqqh                    1/1     Running   0          99m   10.20.0.15   gke-giigl-cluster-giigl-cpu-pool-aa518733-dstj
otel-collector-7bd9b46464-wbl2p            1/1     Running   0          99m   10.20.0.14   gke-giigl-cluster-giigl-cpu-pool-aa518733-dstj
prometheus-5f569886b4-wt7xd                1/1     Running   0          99m   10.20.0.13   gke-giigl-cluster-giigl-cpu-pool-aa518733-dstj
```

### Step 4: Inspect the Gateway, HTTPRoute, InferencePool, and Service Extensions
```bash
kubectl -n gke-intelligent-inference-gateway-lab get gateway,httproute,inferencepool,inferenceobjective,gcptrafficextension,gcproutingextension
```

**Expected Output (from [`01-gateway-crds-images-tfstate.txt`](../../artifacts/test-results/audit-20261027-200430/01-gateway-crds-images-tfstate.txt)):**
```text
NAME                                                        CLASS         ADDRESS     PROGRAMMED   AGE
gateway.gateway.networking.k8s.io/giigl-inference-gateway   gke-l7-rilb   10.10.0.5   True         99m

NAME                                                        HOSTNAMES   AGE
httproute.gateway.networking.k8s.io/giigl-inference-route               99m

NAME                                                    AGE
inferencepool.inference.networking.k8s.io/giigl-qwen-pool   99m

NAME                                                                 AGE
inferenceobjective.inference.networking.x-k8s.io/qwen-base-objective 99m
inferenceobjective.inference.networking.x-k8s.io/receipt-extractor   99m
inferenceobjective.inference.networking.x-k8s.io/xsum-lora           99m

NAME                                                                     AGE
gcptrafficextension.networking.gke.io/giigl-model-armor-extension        99m

NAME                                                                     AGE
gcproutingextension.networking.gke.io/giigl-body-based-router            99m
```

### Step 5: Verify Controller Reconciliation Conditions via JSONPath
Check that the GKE Gateway controller has reconciled every extension and route without errors:

```bash
kubectl -n gke-intelligent-inference-gateway-lab get gateway giigl-inference-gateway \
  -o jsonpath='{range .status.conditions[*]}{.type}={.status} ({.reason}){"\n"}{end}'

kubectl -n gke-intelligent-inference-gateway-lab get gcptrafficextension giigl-model-armor-extension \
  -o jsonpath='{range .status.conditions[*]}{.type}={.status} ({.reason}){"\n"}{end}'
```

**Expected Output:**
```text
Accepted=True (Accepted)
Programmed=True (Programmed)
GatewayHealthy=True (Healthy)

Accepted=True (Accepted)
ResolvedRefs=True (ResolvedRefs)
Programmed=True (Programmed)
```

---

## 6. How to Interpret the Result
- **`ADDRESS: 10.10.0.5` and `PROGRAMMED: True` on `Gateway/giigl-inference-gateway`** proves that Google Cloud has provisioned the internal regional Envoy proxy and bound it to the private VPC IP `10.10.0.5`.
- **`Programmed=True` on `GCPTrafficExtension` and `GCPRoutingExtension`** confirms that the Envoy proxy fleet has attached both the Model Armor callout (`modelarmor.us-west1.rep.googleapis.com`) and the Body-Based Router (`Service/giigl-body-based-router:9004`).

## 7. Troubleshooting
- If `Gateway` shows `Programmed=False`, check whether the `REGIONAL_MANAGED_PROXY` subnet (`giigl-proxy-only`, `10.10.1.0/24`) exists in `us-west1` (see [Troubleshooting Guide](../troubleshooting.md#5-gateway-stuck-in-programmedfalse-proxy-only-subnet-missing)).
- If `GCPTrafficExtension` shows `Programmed=False`, verify IAM roles on `service-123456789012@gcp-sa-dep.iam.gserviceaccount.com` (see [Troubleshooting Guide](../troubleshooting.md#2-gcptrafficextension-not-reaching-programmedtrue)).

## 8. Cleanup & Safety Considerations
- All commands in this tutorial were strictly read-only (`get`, `validate-manifests.sh`).
- **Do not delete any resources or run `terraform destroy`.** Proceed directly to [Tutorial 02: Run Base Model Inference](02-run-base-model-inference.md).
