# Needs allow_purchases = true. Change the trigger to renew again.
resource "porkbun_domain_renewal" "example" {
  domain     = "example.com"
  cost_cents = 1099
  triggers   = { year = "2027" }
}
