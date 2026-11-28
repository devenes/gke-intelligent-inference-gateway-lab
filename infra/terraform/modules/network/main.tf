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

variable "region" {
  description = "GCP region"
  type        = string
}

variable "prefix" {
  description = "Unique resource prefix"
  type        = string
}

variable "nodes_subnet_cidr" {
  description = "Primary CIDR for GKE nodes subnet"
  type        = string
  default     = "10.10.0.0/24"
}

variable "pods_subnet_cidr" {
  description = "Secondary CIDR for GKE pods"
  type        = string
  default     = "10.20.0.0/16"
}

variable "services_subnet_cidr" {
  description = "Secondary CIDR for GKE services"
  type        = string
  default     = "10.30.0.0/20"
}

variable "proxy_subnet_cidr" {
  description = "CIDR for the regional managed proxy-only subnet required by GKE Gateway"
  type        = string
  default     = "10.10.1.0/24"
}

variable "labels" {
  description = "Common resource labels"
  type        = map(string)
  default     = {}
}

resource "google_compute_network" "vpc" {
  project                 = var.project_id
  name                    = "${var.prefix}-vpc"
  auto_create_subnetworks = false
  routing_mode            = "REGIONAL"
  description             = "Dedicated VPC for GKE Intelligent Inference Gateway Lab"
}

resource "google_compute_subnetwork" "nodes" {
  project                  = var.project_id
  name                     = "${var.prefix}-nodes-subnet"
  ip_cidr_range            = var.nodes_subnet_cidr
  region                   = var.region
  network                  = google_compute_network.vpc.id
  private_ip_google_access = true

  secondary_ip_range {
    range_name    = "pods"
    ip_cidr_range = var.pods_subnet_cidr
  }

  secondary_ip_range {
    range_name    = "services"
    ip_cidr_range = var.services_subnet_cidr
  }
}

# Regional Managed Proxy-Only Subnet required by GKE Gateway (gke-l7-rilb & gke-l7-regional-external-managed)
resource "google_compute_subnetwork" "proxy_only" {
  project       = var.project_id
  name          = "${var.prefix}-proxy-only"
  ip_cidr_range = var.proxy_subnet_cidr
  region        = var.region
  network       = google_compute_network.vpc.id
  purpose       = "REGIONAL_MANAGED_PROXY"
  role          = "ACTIVE"
}

resource "google_compute_router" "router" {
  project = var.project_id
  name    = "${var.prefix}-router"
  region  = var.region
  network = google_compute_network.vpc.id
}

# Target only the nodes subnet so Cloud NAT does not attempt to NAT the REGIONAL_MANAGED_PROXY subnet
resource "google_compute_router_nat" "nat" {
  project                            = var.project_id
  name                               = "${var.prefix}-nat"
  router                             = google_compute_router.router.name
  region                             = var.region
  nat_ip_allocate_option             = "AUTO_ONLY"
  source_subnetwork_ip_ranges_to_nat = "LIST_OF_SUBNETWORKS"

  subnetwork {
    name                    = google_compute_subnetwork.nodes.id
    source_ip_ranges_to_nat = ["ALL_IP_RANGES"]
  }

  log_config {
    enable = true
    filter = "ERRORS_ONLY"
  }
}

resource "google_compute_firewall" "allow_internal" {
  project     = var.project_id
  name        = "${var.prefix}-allow-internal"
  network     = google_compute_network.vpc.name
  description = "Allow internal traffic between nodes, pods, and services"
  direction   = "INGRESS"

  source_ranges = [
    var.nodes_subnet_cidr,
    var.pods_subnet_cidr,
    var.services_subnet_cidr,
  ]

  allow {
    protocol = "tcp"
    ports    = ["80", "443", "4317", "4318", "5556", "5559", "8000", "8080", "8081", "9002", "9003", "9004", "9005", "9090", "16686", "19001"]
  }

  allow {
    protocol = "udp"
  }

  allow {
    protocol = "icmp"
  }
}

resource "google_compute_firewall" "allow_gateway_and_hc" {
  project     = var.project_id
  name        = "${var.prefix}-allow-gateway-hc"
  network     = google_compute_network.vpc.name
  description = "Allow GKE Gateway regional managed proxies and GCP health check ranges to reach vLLM, EPP, and BBR"
  direction   = "INGRESS"

  source_ranges = [
    var.proxy_subnet_cidr,
    "130.211.0.0/22",
    "35.191.0.0/16",
  ]

  destination_ranges = [
    var.nodes_subnet_cidr,
    var.pods_subnet_cidr,
  ]

  allow {
    protocol = "tcp"
    ports    = ["8000", "8080", "8081", "9002", "9003", "9004", "9005", "9090", "19001"]
  }
}

output "vpc_id" {
  value = google_compute_network.vpc.id
}

output "vpc_name" {
  value = google_compute_network.vpc.name
}

output "nodes_subnet_id" {
  value = google_compute_subnetwork.nodes.id
}

output "nodes_subnet_name" {
  value = google_compute_subnetwork.nodes.name
}

output "proxy_subnet_id" {
  value = google_compute_subnetwork.proxy_only.id
}
