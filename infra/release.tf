resource "google_project_service" "release" {
  for_each           = toset(["artifactregistry.googleapis.com", "secretmanager.googleapis.com"])
  service            = each.key
  disable_on_destroy = false
}

resource "google_artifact_registry_repository" "images" {
  repository_id = "job-service"
  location      = "us-east1"
  format        = "DOCKER"
  # Keeps the newest three. A rule to delete does nothing to images that a rule
  # to keep also matches.
  cleanup_policies {
    id     = "keep-newest"
    action = "KEEP"
    most_recent_versions {
      keep_count = 3
    }
  }
  cleanup_policies {
    id     = "delete-the-rest"
    action = "DELETE"
    condition {
      tag_state = "ANY"
    }
  }
  depends_on = [google_project_service.release]
}

resource "google_artifact_registry_repository_iam_member" "server" {
  repository = google_artifact_registry_repository.images.name
  location   = google_artifact_registry_repository.images.location
  role       = "roles/artifactregistry.reader"
  member     = google_service_account.server.member
}

# The value is added by hand, so that it never reaches Terraform's state.
resource "google_secret_manager_secret" "settings" {
  secret_id = "job-service-settings"
  replication {
    auto {}
  }
  depends_on = [google_project_service.release]
}

resource "google_secret_manager_secret_iam_member" "server" {
  secret_id = google_secret_manager_secret.settings.id
  role      = "roles/secretmanager.secretAccessor"
  member    = google_service_account.server.member
}
