resource "porkbun_cloudflare_zone_settings" "example" {
  domain           = "example.com"
  ssl              = "strict"
  always_use_https = "on"
  min_tls_version  = "1.2"
}
