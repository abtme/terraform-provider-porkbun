# Needs allow_purchases = true. Build the zone first, then set release = true.
resource "porkbun_domain_transfer" "example" {
  domain             = "example.io"
  auth_code          = var.example_io_auth_code
  cost_cents         = 3999
  hold_for_dns_setup = true
  release            = false
}
