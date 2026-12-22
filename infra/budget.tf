resource "google_project_service" "budgets" {
  service            = "billingbudgets.googleapis.com"
  disable_on_destroy = false
}

# Emails the billing administrators at €1 and €5. It doesn't stop spending.
resource "google_billing_budget" "monthly" {
  billing_account = data.google_project.this.billing_account
  display_name    = "job-service"

  budget_filter {
    projects = ["projects/${data.google_project.this.number}"]
    # Free limits are taken off first. Trial credit isn't, so that the alert
    # still shows what would be charged after the trial.
    credit_types_treatment = "INCLUDE_SPECIFIED_CREDITS"
    credit_types           = ["FREE_TIER"]
  }
  amount {
    specified_amount {
      currency_code = "EUR"
      units         = "5"
    }
  }
  threshold_rules {
    threshold_percent = 0.2
  }
  threshold_rules {
    threshold_percent = 1
  }
  depends_on = [google_project_service.budgets]
}
