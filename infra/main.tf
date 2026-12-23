terraform {
  required_version = "~> 1.17"
  required_providers {
    google = {
      source  = "hashicorp/google"
      version = "~> 7.0"
    }
    grafana = {
      source  = "grafana/grafana"
      version = "~> 5.3"
    }
  }
  # Created once by hand, because Terraform can't store state in a bucket that
  # doesn't exist yet.
  backend "gcs" {
    bucket = "job-service-518510-terraform"
  }
}

# The budget API needs to know which project is asking.
provider "google" {
  project               = "job-service-518510"
  region                = "us-east1"
  billing_project       = "job-service-518510"
  user_project_override = true
}

data "google_project" "this" {}
