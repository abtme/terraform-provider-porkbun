resource "porkbun_hosting_settings" "this" {
  domain         = "example.com"
  auto_renew     = true
  php_version    = "8.4"
  search_visible = true
}
