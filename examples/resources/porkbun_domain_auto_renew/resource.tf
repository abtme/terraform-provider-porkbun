resource "porkbun_domain_auto_renew" "this" {
  domain  = "example.com"
  enabled = true
}
