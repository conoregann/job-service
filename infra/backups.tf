resource "google_storage_bucket" "backups" {
  name                        = "job-service-518510-backups"
  location                    = "us-east1"
  uniform_bucket_level_access = true
  public_access_prevention    = "enforced"
  lifecycle_rule {
    action {
      type = "Delete"
    }
    condition {
      age = 14
    }
  }
  lifecycle {
    prevent_destroy = true
  }
}

# The server can add backups, but can't read, replace or delete them. Someone
# who takes over the server therefore can't destroy them.
resource "google_storage_bucket_iam_member" "server" {
  bucket = google_storage_bucket.backups.name
  role   = "roles/storage.objectCreator"
  member = google_service_account.server.member
}
