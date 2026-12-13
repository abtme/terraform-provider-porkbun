resource "porkbun_cloudflare_proxy" "site" {
  domain  = "example.com"
  enabled = true
  records = ["@", "www"]
}
