output "project_id" {
  description = "GCP Project ID"
  value       = var.project_id
}

output "region" {
  description = "GCP region"
  value       = var.region
}

output "zone" {
  description = "GKE cluster zone"
  value       = var.zone
}

output "cluster_name" {
  description = "GKE cluster name"
  value       = module.gke.cluster_name
}

output "node_pool_name" {
  description = "GKE CPU node pool name"
  value       = module.gke.node_pool_name
}

output "vpc_name" {
  description = "Dedicated VPC name"
  value       = module.network.vpc_name
}

output "artifact_registry_url" {
  description = "Artifact Registry Docker repository URL"
  value       = module.artifact_registry.repository_url
}

output "model_armor_template_id" {
  description = "Model Armor template ID"
  value       = module.model_armor.template_id
}

output "model_armor_template_name" {
  description = "Full Model Armor template resource name"
  value       = module.model_armor.template_name
}

output "model_armor_regional_service" {
  description = "Regional Model Armor REP service name for GCPTrafficExtension"
  value       = module.model_armor.regional_api_service_name
}

output "observer_sa_email" {
  description = "Workload Identity GCP Service Account email for Go Observer API"
  value       = module.iam.observer_sa_email
}
