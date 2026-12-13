terraform {
  required_providers {
    porkbun = {
      source = "registry.terraform.io/abtme/porkbun"
    }
  }
}

# Keys come from PORKBUN_API_KEY / PORKBUN_SECRET_API_KEY when not set here.
# API access must be turned on for each domain in the Porkbun UI.
provider "porkbun" {}
