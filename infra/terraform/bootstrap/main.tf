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
  default     = "your-gcp-project-id"

  validation {
    condition     = length(trimspace(var.project_id)) > 0
    error_message = "Target project_id must not be empty."
  }
}

variable "project_number" {
  description = "GCP Project Number"
  type        = string
  default     = "123456789012"

  validation {
    condition     = can(regex("^[0-9]+$", var.project_number))
    error_message = "Target project_number must be a numeric GCP project number."
  }
}

variable "region" {
  description = "Region for the isolated Terraform state bucket"
  type        = string
  default     = "us-west1"
}

variable "prefix" {
  description = "Unique resource prefix for gke-intelligent-inference-gateway-lab"
  type        = string
  default     = "giigl"
}

provider "google" {
  project = var.project_id
  region  = var.region
}

resource "google_storage_bucket" "tfstate" {
  name                        = "${var.prefix}-tfstate-${var.project_number}"
  project                     = var.project_id
  location                    = var.region
  storage_class               = "STANDARD"
  uniform_bucket_level_access = true
  public_access_prevention    = "enforced"
  force_destroy               = false

  versioning {
    enabled = true
  }

  labels = {
    project    = "gke-intelligent-inference-gateway-lab"
    managed-by = "terraform"
    component  = "tfstate-bootstrap"
  }
}

output "state_bucket_name" {
  description = "Isolated GCS bucket name for Terraform remote state"
  value       = google_storage_bucket.tfstate.name
}
