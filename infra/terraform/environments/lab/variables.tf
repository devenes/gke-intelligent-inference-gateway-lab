variable "project_id" {
  description = "Target GCP Project ID"
  type        = string
  default     = "your-gcp-project-id"

  validation {
    condition     = length(trimspace(var.project_id)) > 0
    error_message = "Target project_id must not be empty."
  }
}

variable "project_number" {
  description = "Target GCP Project Number"
  type        = string
  default     = "123456789012"

  validation {
    condition     = can(regex("^[0-9]+$", var.project_number))
    error_message = "Target project_number must be a numeric GCP project number."
  }
}

variable "region" {
  description = "Model Armor and GKE region (must support all Model Armor filters)"
  type        = string
  default     = "us-west1"

  validation {
    condition     = contains(["us-west1", "us-central1"], var.region)
    error_message = "Region must be a full-support Model Armor region (us-west1 or us-central1)."
  }
}

variable "zone" {
  description = "GKE zonal cluster location inside var.region"
  type        = string
  default     = "us-west1-a"
}

variable "prefix" {
  description = "Unique resource prefix for gke-intelligent-inference-gateway-lab"
  type        = string
  default     = "giigl"

  validation {
    condition     = can(regex("^giigl", var.prefix))
    error_message = "Prefix must begin with 'giigl' to isolate resources in the shared project."
  }
}

variable "k8s_namespace" {
  description = "Dedicated Kubernetes namespace for lab resources"
  type        = string
  default     = "gke-intelligent-inference-gateway-lab"
}

variable "machine_type" {
  description = "CPU-only machine type for the GKE node pool"
  type        = string
  default     = "c3-standard-8"

  validation {
    condition     = !can(regex("^(a2|a3|g2|ct)", var.machine_type))
    error_message = "GPU/TPU accelerator machine families are strictly disallowed."
  }
}

variable "node_count" {
  description = "Number of CPU nodes in the primary node pool"
  type        = number
  default     = 1

  validation {
    condition     = var.node_count >= 1 && var.node_count <= 2
    error_message = "Node count must remain between 1 and 2 to stay within the USD 500/month budget guardrail."
  }
}

variable "disk_size_gb" {
  description = "Boot disk size in GiB per node"
  type        = number
  default     = 100
}
