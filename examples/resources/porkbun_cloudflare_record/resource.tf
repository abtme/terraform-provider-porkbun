# Only for domains Porkbun has connected to your Cloudflare account.
resource "porkbun_cloudflare_record" "www" {
  domain  = "example.com"
  name    = "www"
  type    = "A"
  content = "192.0.2.10"
  proxied = true
}

resource "porkbun_cloudflare_record" "caa" {
  domain = "example.com"
  type   = "CAA"
  data   = jsonencode({ flags = 0, tag = "issue", value = "letsencrypt.org" })
}
