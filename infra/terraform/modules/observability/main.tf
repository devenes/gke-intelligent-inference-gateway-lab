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

variable "prefix" {
  description = "Unique resource prefix"
  type        = string
}

variable "k8s_namespace" {
  description = "Kubernetes namespace for log filtering"
  type        = string
}

resource "google_logging_metric" "observer_inference_requests" {
  project     = var.project_id
  name        = "${var.prefix}_observer_inference_requests_total"
  description = "Count of structured inference request events emitted by Go Observer API in ${var.k8s_namespace}"
  filter      = "resource.type=\"k8s_container\" AND resource.labels.namespace_name=\"${var.k8s_namespace}\" AND resource.labels.container_name=\"observer-api\" AND jsonPayload.msg=\"inference_completed\""

  metric_descriptor {
    metric_kind  = "DELTA"
    value_type   = "INT64"
    unit         = "1"
    display_name = "GIIGL Observer Inference Requests"
  }
}

resource "google_logging_metric" "model_armor_blocks" {
  project     = var.project_id
  name        = "${var.prefix}_model_armor_blocks_total"
  description = "Count of Model Armor policy blocks observed by the Go Observer API in ${var.k8s_namespace}"
  filter      = "resource.type=\"k8s_container\" AND resource.labels.namespace_name=\"${var.k8s_namespace}\" AND resource.labels.container_name=\"observer-api\" AND jsonPayload.armor_outcome=\"blocked\""

  metric_descriptor {
    metric_kind  = "DELTA"
    value_type   = "INT64"
    unit         = "1"
    display_name = "GIIGL Model Armor Blocked Requests"
  }
}

output "observer_requests_metric_name" {
  value = google_logging_metric.observer_inference_requests.name
}

output "model_armor_blocks_metric_name" {
  value = google_logging_metric.model_armor_blocks.name
}
