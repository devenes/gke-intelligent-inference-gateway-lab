terraform {
  required_version = ">= 1.6.0, < 2.0.0"

  backend "gcs" {
    bucket = "giigl-tfstate-123456789012"
    prefix = "environments/lab"
  }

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

provider "google" {
  project                     = var.project_id
  region                      = var.region
  zone                        = var.zone
  billing_project             = var.project_id
  user_project_override       = true
  model_armor_custom_endpoint = "https://modelarmor.${var.region}.rep.googleapis.com/v1/"
}

provider "google-beta" {
  project                     = var.project_id
  region                      = var.region
  zone                        = var.zone
  billing_project             = var.project_id
  user_project_override       = true
  model_armor_custom_endpoint = "https://modelarmor.${var.region}.rep.googleapis.com/v1/"
}
