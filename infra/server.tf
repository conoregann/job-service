resource "google_project_service" "server" {
  for_each           = toset(["compute.googleapis.com", "iam.googleapis.com", "iap.googleapis.com"])
  service            = each.key
  disable_on_destroy = false
}

resource "google_compute_network" "main" {
  name                    = "job-service"
  auto_create_subnetworks = false
  depends_on              = [google_project_service.server]
}

# The private IPv4 range is free, and Google's SSH proxy needs it.
resource "google_compute_subnetwork" "main" {
  name                     = "job-service"
  network                  = google_compute_network.main.id
  ip_cidr_range            = "10.0.0.0/24"
  stack_type               = "IPV4_IPV6"
  ipv6_access_type         = "EXTERNAL"
  private_ip_google_access = true
}

# The only way in. Google blocks all other incoming traffic by default, and
# this range belongs to its SSH proxy, which checks who is signing in.
resource "google_compute_firewall" "ssh" {
  name          = "job-service-ssh"
  network       = google_compute_network.main.id
  source_ranges = ["35.235.240.0/20"]
  allow {
    protocol = "tcp"
    ports    = ["22"]
  }
}

# Its permissions are in release.tf.
resource "google_service_account" "server" {
  account_id   = "job-service-server"
  display_name = "Server"
  depends_on   = [google_project_service.server]
}

# The free allowance covers one e2-micro and 30 GB of standard disk.
resource "google_compute_instance" "server" {
  name                = "job-service"
  machine_type        = "e2-micro"
  zone                = "us-east1-b"
  deletion_protection = true

  boot_disk {
    initialize_params {
      image = "debian-cloud/debian-13"
      type  = "pd-standard"
      size  = 30
    }
  }
  network_interface {
    subnetwork = google_compute_subnetwork.main.id
    stack_type = "IPV4_IPV6"
    # There is no access_config block, because it would add a public IPv4
    # address, which is charged for.
    ipv6_access_config {
      network_tier = "PREMIUM"
    }
  }
  service_account {
    email  = google_service_account.server.email
    scopes = ["cloud-platform"]
  }
  metadata = {
    enable-oslogin = "TRUE"
    startup-script = file("${path.module}/startup.sh")
  }
  lifecycle {
    prevent_destroy = true
  }
}
