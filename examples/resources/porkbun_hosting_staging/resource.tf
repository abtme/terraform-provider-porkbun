resource "porkbun_hosting_staging" "site" {
  domain              = "example.com"
  password_protection = true
  block_email         = true
}

output "staging_url" {
  value = porkbun_hosting_staging.site.url
}
