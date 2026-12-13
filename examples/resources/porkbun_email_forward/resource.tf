resource "porkbun_email_forward" "info" {
  domain     = "example.com"
  address    = "info"
  forward_to = "someone@example.net"
}
