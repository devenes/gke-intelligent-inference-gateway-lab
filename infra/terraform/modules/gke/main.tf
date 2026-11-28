terraform {
  required_version = ">= 1.6.0, < 2.0.0"
  required_providers {
    google = {
      source  = "hashicorp/google"
      version = ">= 7.25.0, < 8.0.0"
    }
  }
}

variable "project_id" {
  description = "GCP Project ID"
  type        = string
}

variable "zone" {
  description = "GCP zone for the zonal GKE Standard cluster"
  type        = string
}

variable "prefix" {
  description = "Unique resource prefix"
  type        = string
}

variable "vpc_id" {
  description = "VPC network ID"
  type        = string
}

variable "nodes_subnet_id" {
  description = "Subnetwork ID for GKE nodes"
  type        = string
}

variable "node_sa_email" {
  description = "Least-privilege service account email for GKE nodes"
  type        = string
}

variable "observer_sa_name" {
  description = "Observer GCP Service Account resource name for Workload Identity binding"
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

variable "machine_type" {
  description = "CPU-only machine type (Intel Sapphire Rapids AMX BF16)"
  type        = string
  default     = "c3-standard-8"

  validation {
    condition     = !can(regex("^(a2|a3|g2|ct)", var.machine_type))
    error_message = "GPU and TPU accelerator machine families are strictly forbidden in this CPU-only lab."
  }
}

variable "node_count" {
  description = "Number of CPU nodes in the primary node pool"
  type        = number
  default     = 1

  validation {
    condition     = var.node_count >= 1 && var.node_count <= 2
    error_message = "Node count must be between 1 and 2 to stay within the $500/month cost guardrail."
  }
}

variable "disk_size_gb" {
  description = "Boot disk size in GiB"
  type        = number
  default     = 100
}

variable "labels" {
  description = "Common resource labels"
  type        = map(string)
  default     = {}
}

resource "google_container_cluster" "primary" {
  project  = var.project_id
  name     = "${var.prefix}-cluster"
  location = var.zone

  network    = var.vpc_id
  subnetwork = var.nodes_subnet_id

  remove_default_node_pool = true
  initial_node_count       = 1
  deletion_protection      = false
  networking_mode          = "VPC_NATIVE"

  release_channel {
    channel = "REGULAR"
  }

  ip_allocation_policy {
    cluster_secondary_range_name  = "pods"
    services_secondary_range_name = "services"
  }

  gateway_api_config {
    channel = "CHANNEL_STANDARD"
  }

  addons_config {
    http_load_balancing {
      disabled = false
    }
    horizontal_pod_autoscaling {
      disabled = false
    }
  }

  workload_identity_config {
    workload_pool = "${var.project_id}.svc.id.goog"
  }

  logging_config {
    enable_components = ["SYSTEM_COMPONENTS", "WORKLOADS"]
  }

  monitoring_config {
    enable_components = ["SYSTEM_COMPONENTS"]
    managed_prometheus {
      enabled = true
    }
  }

  resource_labels = var.labels
}

resource "google_container_node_pool" "cpu_pool" {
  project    = var.project_id
  name       = "${var.prefix}-cpu-pool"
  location   = var.zone
  cluster    = google_container_cluster.primary.name
  node_count = var.node_count

  management {
    auto_repair  = true
    auto_upgrade = true
  }

  node_config {
    machine_type    = var.machine_type
    disk_size_gb    = var.disk_size_gb
    disk_type       = "pd-balanced"
    image_type      = "COS_CONTAINERD"
    service_account = var.node_sa_email

    oauth_scopes = [
      "https://www.googleapis.com/auth/cloud-platform",
    ]

    gvnic {
      enabled = true
    }

    workload_metadata_config {
      mode = "GKE_METADATA"
    }

    shielded_instance_config {
      enable_secure_boot          = true
      enable_integrity_monitoring = true
    }

    labels = merge(var.labels, {
      "role"                = "cpu-inference"
      "giigl.io/node-pool"  = "cpu-inference"
      "llm-d.ai/node-role"  = "inference"
      "llm-d.ai/cpu-family" = "intel-sapphire-rapids"
    })

    tags = ["${var.prefix}-node"]
  }
}

resource "google_service_account_iam_member" "observer_workload_identity" {
  service_account_id = var.observer_sa_name
  role               = "roles/iam.workloadIdentityUser"
  member             = "serviceAccount:${var.project_id}.svc.id.goog[${var.k8s_namespace}/${var.observer_k8s_sa}]"

  depends_on = [google_container_cluster.primary]
}

output "cluster_name" {
  value = google_container_cluster.primary.name
}

output "cluster_endpoint" {
  value     = google_container_cluster.primary.endpoint
  sensitive = true
}

output "cluster_location" {
  value = google_container_cluster.primary.location
}

output "node_pool_name" {
  value = google_container_node_pool.cpu_pool.name
}
