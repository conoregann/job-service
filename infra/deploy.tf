# Lets GitHub release a new version. It gets access that lasts about an hour,
# so there is no key to store or steal.
resource "google_project_service" "deploy" {
  service            = "sts.googleapis.com"
  disable_on_destroy = false
}

resource "google_iam_workload_identity_pool" "github" {
  workload_identity_pool_id = "github"
  depends_on                = [google_project_service.server]
}

resource "google_iam_workload_identity_pool_provider" "github" {
  workload_identity_pool_id          = google_iam_workload_identity_pool.github.workload_identity_pool_id
  workload_identity_pool_provider_id = "github"
  attribute_mapping = {
    "google.subject"          = "assertion.sub"
    "attribute.repository_id" = "assertion.repository_id"
  }
  # Only this repository's main branch. The ID is conoregann/job-service, and
  # unlike the name, nobody else can ever have it.
  attribute_condition = "assertion.repository_id == '1506334854' && assertion.ref == 'refs/heads/main'"
  oidc {
    issuer_uri = "https://token.actions.githubusercontent.com"
  }
}

resource "google_service_account" "deploy" {
  account_id   = "job-service-deploy"
  display_name = "Deployment from GitHub"
}

resource "google_service_account_iam_member" "github" {
  service_account_id = google_service_account.deploy.name
  role               = "roles/iam.workloadIdentityUser"
  member             = "principalSet://iam.googleapis.com/${google_iam_workload_identity_pool.github.name}/attribute.repository_id/1506334854"
}

resource "google_artifact_registry_repository_iam_member" "deploy" {
  repository = google_artifact_registry_repository.images.name
  location   = google_artifact_registry_repository.images.location
  role       = "roles/artifactregistry.writer"
  member     = google_service_account.deploy.member
}

# The next four are what SSH needs: reach the server through Google's proxy,
# sign in with sudo, act on a machine that has its own identity, and look up
# the machine.
resource "google_iap_tunnel_instance_iam_member" "deploy" {
  zone     = google_compute_instance.server.zone
  instance = google_compute_instance.server.name
  role     = "roles/iap.tunnelResourceAccessor"
  member   = google_service_account.deploy.member
}

resource "google_compute_instance_iam_member" "deploy" {
  zone          = google_compute_instance.server.zone
  instance_name = google_compute_instance.server.name
  role          = "roles/compute.osAdminLogin"
  member        = google_service_account.deploy.member
}

resource "google_service_account_iam_member" "deploy" {
  service_account_id = google_service_account.server.name
  role               = "roles/iam.serviceAccountUser"
  member             = google_service_account.deploy.member
}

resource "google_project_iam_member" "deploy" {
  project = data.google_project.this.project_id
  role    = "roles/compute.viewer"
  member  = google_service_account.deploy.member
}
