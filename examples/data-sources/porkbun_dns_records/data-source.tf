data "porkbun_dns_records" "mx" {
  domain = "example.com"
  type   = "MX"
}
