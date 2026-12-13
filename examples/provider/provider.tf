terraform {
  required_providers {
    porkbun = {
      source = "registry.terraform.io/abtme/porkbun"
    }
  }
}

# Keys come from PORKBUN_API_KEY / PORKBUN_SECRET_API_KEY when not set here.
# API access must be turned on for each domain in the Porkbun UI.
provider "porkbun" {
  # Resources that spend money (registrations, renewals, transfers, hosting
  # plans, paid mailboxes, closeouts, turning on auto top-up) fail at plan
  # time unless this is true. Off by default.
  allow_purchases = false
}
