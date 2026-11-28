terraform {
  required_version = ">= 1.6.0, < 2.0.0"
  required_providers {
    google = {
      source  = "hashicorp/google"
      version = ">= 7.25.0, < 8.0.0"
    }
    google-beta = {
      source  = "hashicorp/google-beta"
      version = ">= 7.25.0, < 8.0.0"
    }
  }
}

variable "project_id" {
  description = "GCP Project ID"
  type        = string
}

variable "project_number" {
  description = "GCP Project Number"
  type        = string
}

variable "prefix" {
  description = "Unique resource prefix"
  type        = string
}

variable "k8s_namespace" {
  description = "Kubernetes namespace for Workload Identity binding"
  type        = string
}

variable "observer_k8s_sa" {
  description = "Kubernetes ServiceAccount name for Go Observer API"
  type        = string
  default     = "giigl-observer-api"
}

locals {
  node_sa_roles = toset([
    "roles/logging.logWriter",
    "roles/monitoring.metricWriter",
    "roles/monitoring.viewer",
    "roles/stackdriver.resourceMetadata.writer",
    "roles/artifactregistry.reader",
    "roles/container.defaultNodeServiceAccount",
    "roles/cloudtrace.agent",
  ])

  observer_sa_roles = toset([
    "roles/monitoring.viewer",
    "roles/logging.viewer",
    "roles/cloudtrace.agent",
    "roles/modelarmor.viewer",
  ])

  # Required IAM roles for GKE Gateway Service Extensions service agent to invoke Model Armor
  dep_service_agent_roles = toset([
    "roles/container.admin",
    "roles/modelarmor.calloutUser",
    "roles/serviceusage.serviceUsageConsumer",
    "roles/modelarmor.user",
  ])
}

resource "google_service_account" "node_sa" {
  project      = var.project_id
  account_id   = "${var.prefix}-node-sa"
  display_name = "GKE Node SA for ${var.prefix}"
  description  = "Least-privilege GKE node pool service account for gke-intelligent-inference-gateway-lab"
}

resource "google_project_iam_member" "node_sa_bindings" {
  for_each = local.node_sa_roles
  project  = var.project_id
  role     = each.value
  member   = "serviceAccount:${google_service_account.node_sa.email}"
}

resource "google_service_account" "observer_sa" {
  project      = var.project_id
  account_id   = "${var.prefix}-observer-sa"
  display_name = "Observer API Workload Identity SA for ${var.prefix}"
  description  = "Workload Identity service account for Go Observer API telemetry and Model Armor inspection status"
}

resource "google_project_iam_member" "observer_sa_bindings" {
  for_each = local.observer_sa_roles
  project  = var.project_id
  role     = each.value
  member   = "serviceAccount:${google_service_account.observer_sa.email}"
}

# Provision the Network Services / Service Extensions service identity (service-<PROJECT_NUMBER>@gcp-sa-dep.iam.gserviceaccount.com)
resource "google_project_service_identity" "networkservices" {
  provider = google-beta
  project  = var.project_id
  service  = "networkservices.googleapis.com"
}

resource "google_project_iam_member" "dep_service_agent_model_armor" {
  for_each = local.dep_service_agent_roles
  project  = var.project_id
  role     = each.value
  member   = "serviceAccount:service-${var.project_number}@gcp-sa-dep.iam.gserviceaccount.com"

  depends_on = [google_project_service_identity.networkservices]
}

output "node_sa_email" {
  value = google_service_account.node_sa.email
}

output "observer_sa_email" {
  value = google_service_account.observer_sa.email
}

output "observer_sa_name" {
  value = google_service_account.observer_sa.name
}
