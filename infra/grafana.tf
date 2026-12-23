variable "alert_email" {
  description = "Where alerts are sent. Kept out of the repository."
  type        = string
}

# The login comes from GRAFANA_AUTH.
provider "grafana" {
  url      = "https://cordialweasel73.grafana.net"
  stack_id = 1974458
}

locals {
  metrics = "grafanacloud-prom" # the data source that Grafana Cloud sets up

  # An alert fires when its query returns something for as long as "for" says.
  alerts = {
    "No metrics" = {
      query   = "absent(up{job=\"job-service\"} == 1)"
      for     = "5m" # Prometheus itself takes 5 minutes to call data missing
      summary = "No metrics from the service for 10 minutes. Is the machine or only the collector down?"
    }
    "Queue stuck" = {
      query   = "jobs_overdue_oldest_seconds > 60"
      for     = "5m"
      summary = "A job has been due for over a minute. Are the workers busy, or stopped?"
    }
    "Many failures" = {
      query   = <<-EOT
        sum(increase(job_attempts_total{outcome=~"failed|expired"}[15m])) / sum(increase(job_attempts_total[15m])) > 0.5
        and sum(increase(job_attempts_total[15m])) >= 10
      EOT
      for     = "0s"
      summary = "Over half of the attempts in the last 15 minutes failed. Which kind, and with what error?"
    }
    "Dead job" = {
      query   = "jobs_current{status=\"dead\"} > 0"
      for     = "0s"
      summary = "A job has used all its attempts, or failed for good. Look at its attempts and last error."
    }
    "Backup late" = {
      query   = "time() - backup_last_success_timestamp_seconds > 26 * 3600"
      for     = "0s"
      summary = "No backup for 26 hours. Look at the log of job-service-backup, and its access to storage."
    }
    "Disk filling" = {
      query   = "node_filesystem_avail_bytes{mountpoint=\"/metrics\"} / node_filesystem_size_bytes < 0.2"
      for     = "10m"
      summary = "The disk is over 80% full. Look at the database, logs and images."
    }
  }
}

resource "grafana_folder" "main" {
  title = "Job service"
}

resource "grafana_dashboard" "main" {
  folder      = grafana_folder.main.uid
  config_json = file("${path.module}/dashboard.json")
}

resource "grafana_apps_notifications_receiver_v1beta1" "email" {
  metadata {
    uid = "job-service-email"
  }
  spec {
    title = "Job service email"
    email_v1 {
      uid       = "job-service-email"
      addresses = [var.alert_email]
    }
  }
}

resource "grafana_rule_group" "main" {
  name             = "Job service"
  folder_uid       = grafana_folder.main.uid
  interval_seconds = 60

  dynamic "rule" {
    for_each = local.alerts
    content {
      name      = rule.key
      condition = "firing"
      for       = rule.value.for
      # "No metrics" covers missing data. The other queries return nothing when
      # all is well, so that must not count as a problem.
      no_data_state  = "OK"
      exec_err_state = "Error"
      annotations    = { summary = rule.value.summary }

      data {
        ref_id         = "query"
        datasource_uid = local.metrics
        relative_time_range {
          from = 900
          to   = 0
        }
        model = jsonencode({ refId = "query", expr = rule.value.query, instant = true })
      }
      # Any result means a problem, whatever its value is.
      data {
        ref_id         = "firing"
        datasource_uid = "__expr__"
        relative_time_range {
          from = 0
          to   = 0
        }
        model = jsonencode({ refId = "firing", type = "math", expression = "is_number($query)" })
      }
      notification_settings {
        contact_point = grafana_apps_notifications_receiver_v1beta1.email.spec.title
        # One email when a problem starts, one when it ends, and one a day between.
        repeat_interval = "1d"
      }
    }
  }
}
