locals {
  common_labels = {
    project     = "gke-intelligent-inference-gateway-lab"
    environment = "lab"
    managed-by  = "terraform"
    stack       = var.prefix
  }

  required_apis = toset([
    "artifactregistry.googleapis.com",
    "cloudtrace.googleapis.com",
    "compute.googleapis.com",
    "container.googleapis.com",
    "dlp.googleapis.com",
    "iam.googleapis.com",
    "logging.googleapis.com",
    "modelarmor.googleapis.com",
    "monitoring.googleapis.com",
    "networkservices.googleapis.com",
    "serviceusage.googleapis.com",
  ])
}

resource "google_project_service" "required_apis" {
  for_each           = local.required_apis
  project            = var.project_id
  service            = each.value
  disable_on_destroy = false
}

module "network" {
  source     = "../../modules/network"
  project_id = var.project_id
  region     = var.region
  prefix     = var.prefix
  labels     = local.common_labels

  depends_on = [google_project_service.required_apis]
}

module "iam" {
  source         = "../../modules/iam"
  project_id     = var.project_id
  project_number = var.project_number
  prefix         = var.prefix
  k8s_namespace  = var.k8s_namespace

  depends_on = [google_project_service.required_apis]
}

module "gke" {
  source           = "../../modules/gke"
  project_id       = var.project_id
  zone             = var.zone
  prefix           = var.prefix
  vpc_id           = module.network.vpc_id
  nodes_subnet_id  = module.network.nodes_subnet_id
  node_sa_email    = module.iam.node_sa_email
  observer_sa_name = module.iam.observer_sa_name
  k8s_namespace    = var.k8s_namespace
  machine_type     = var.machine_type
  node_count       = var.node_count
  disk_size_gb     = var.disk_size_gb
  labels           = local.common_labels

  depends_on = [module.network, module.iam]
}

module "artifact_registry" {
  source     = "../../modules/artifact-registry"
  project_id = var.project_id
  region     = var.region
  prefix     = var.prefix
  labels     = local.common_labels

  depends_on = [google_project_service.required_apis]
}

module "model_armor" {
  source     = "../../modules/model-armor"
  project_id = var.project_id
  region     = var.region
  prefix     = var.prefix
  labels     = local.common_labels

  depends_on = [google_project_service.required_apis, module.iam]
}

module "observability" {
  source        = "../../modules/observability"
  project_id    = var.project_id
  prefix        = var.prefix
  k8s_namespace = var.k8s_namespace

  depends_on = [google_project_service.required_apis]
}
