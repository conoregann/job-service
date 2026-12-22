resource "google_project_service" "budgets" {
  service            = "billingbudgets.googleapis.com"
  disable_on_destroy = false
}

# Emails the billing administrators at €1. It doesn't stop spending.
resource "google_billing_budget" "monthly" {
  billing_account = data.google_project.this.billing_account
  display_name    = "job-service"

  budget_filter {
    projects = ["projects/${data.google_project.this.number}"]
    # Count only what is charged after the free limits.
    credit_types_treatment = "INCLUDE_SPECIFIED_CREDITS"
    credit_types           = ["FREE_TIER"]
  }
  amount {
    specified_amount {
      currency_code = "EUR"
      units         = "1"
    }
  }
  threshold_rules {
    threshold_percent = 1
  }
  depends_on = [google_project_service.budgets]
}
