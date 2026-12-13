# Change the trigger to take a fresh on-demand backup.
resource "porkbun_hosting_backup" "before_upgrade" {
  domain   = "example.com"
  triggers = { reason = "wordpress-7.0-upgrade" }
}
