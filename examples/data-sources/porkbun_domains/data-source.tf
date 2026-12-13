data "porkbun_domains" "expiring" {
  expiring_within_days = 60
  auto_renew           = false
}
