# Checks the public address from three places every minute. It runs outside the
# server, so it notices when the server or the tunnel is down.
resource "google_monitoring_uptime_check_config" "ready" {
  display_name     = "jobs.conor.studio is ready"
  period           = "60s"
  timeout          = "10s"
  selected_regions = ["EUROPE", "USA_OREGON", "USA_VIRGINIA"]
  http_check {
    path         = "/readyz"
    port         = 443
    use_ssl      = true
    validate_ssl = true
  }
  content_matchers {
    content = "ready"
  }
  monitored_resource {
    type = "uptime_url"
    labels = {
      project_id = "job-service-518510"
      host       = "jobs.conor.studio"
    }
  }
}

resource "google_monitoring_notification_channel" "email" {
  display_name = "Job service email"
  type         = "email"
  labels = {
    email_address = var.alert_email
  }
}

resource "google_monitoring_alert_policy" "unreachable" {
  display_name          = "Service unreachable"
  combiner              = "OR"
  notification_channels = [google_monitoring_notification_channel.email.id]
  conditions {
    display_name = "At least two places can't reach it for 5 minutes"
    condition_threshold {
      filter = join(" AND ", [
        "resource.type = \"uptime_url\"",
        "metric.type = \"monitoring.googleapis.com/uptime_check/check_passed\"",
        "metric.labels.check_id = \"${google_monitoring_uptime_check_config.ready.uptime_check_id}\"",
      ])
      comparison      = "COMPARISON_GT"
      threshold_value = 1
      duration        = "300s"
      aggregations {
        alignment_period     = "60s"
        per_series_aligner   = "ALIGN_NEXT_OLDER"
        cross_series_reducer = "REDUCE_COUNT_FALSE"
        group_by_fields      = ["resource.label.host"]
      }
    }
  }
  documentation {
    content = "https://jobs.conor.studio/readyz doesn't answer from outside. Is the machine running?"
  }
}
