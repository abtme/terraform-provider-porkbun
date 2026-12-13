resource "porkbun_site_share" "designer" {
  domain       = "example.com"
  shared_with  = "Website designer"
  access_hours = 72
}

# Open this on porkbun.com to approve the share.
output "approve_url" {
  value = porkbun_site_share.designer.approve_url
}
