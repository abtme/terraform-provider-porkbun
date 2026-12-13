# Needs allow_purchases = true.
data "porkbun_hosting_plans" "all" {}

locals {
  static_monthly = [for p in data.porkbun_hosting_plans.all.plans : p if p.sku == "PIXIESECURESTATICM2"][0]
}

resource "porkbun_hosting_plan" "site" {
  domain     = "example.com"
  sku        = local.static_monthly.sku
  cost_cents = local.static_monthly.price_cents
}
