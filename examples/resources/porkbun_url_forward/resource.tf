resource "porkbun_url_forward" "shop" {
  domain       = "example.com"
  subdomain    = "shop"
  location     = "https://shop.example.net"
  type         = "permanent"
  include_path = true
}
