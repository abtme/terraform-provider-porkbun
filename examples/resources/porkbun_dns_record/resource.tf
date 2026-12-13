resource "porkbun_dns_record" "www" {
  domain  = "example.com"
  name    = "www"
  type    = "A"
  content = "192.0.2.10"
  ttl     = 600
}

resource "porkbun_dns_record" "mx" {
  domain  = "example.com"
  type    = "MX"
  content = "mail.example.com"
  prio    = 10
}
