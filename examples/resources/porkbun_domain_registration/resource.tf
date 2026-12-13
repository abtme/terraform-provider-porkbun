# Needs allow_purchases = true in the provider block.
data "porkbun_domain_availability" "new" {
  domain = "example.org"
}

resource "porkbun_domain_registration" "new" {
  domain         = "example.org"
  cost_cents     = 1099 # exact price; check data.porkbun_domain_availability.new
  agree_to_terms = true
}
