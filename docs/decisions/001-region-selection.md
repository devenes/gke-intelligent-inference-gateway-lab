# ADR 001: Selection of `us-west1` Over `us-west4` for Model Armor & GKE Co-Location

- **Status**: Accepted
- **Date**: 2026-10-27

## Context
Earlier experiments in `your-gcp-project-id` used `us-west4`. However, this lab requires real Google Cloud Model Armor request and response inspection via GKE `GCPTrafficExtension`.

## Findings
1. Official Google Cloud Model Armor documentation confirms that `us-west4` is **not** a supported Model Armor location.
2. `us-west1` (Oregon) and `us-central1` (Iowa) are full-support Model Armor regions supporting Prompt Injection/Jailbreak detection, Responsible AI (RAI) filters, Sensitive Data Protection (SDP), and Malicious URI filtering.
3. GKE Inference Gateway's `GCPTrafficExtension` requires the GKE cluster to be in the exact same region as the regional Model Armor endpoint (`modelarmor.<region>.rep.googleapis.com`).
4. Live preflight checks verified `C3_CPUS = 24` quota (`0` in use) and HTTP 200 responsiveness on `https://modelarmor.us-west1.rep.googleapis.com/v1/projects/your-gcp-project-id/locations/us-west1/templates`.

## Decision
Deploy the entire lab stack (`giigl-*`) in **`us-west1` (`us-west1-a`)**.
