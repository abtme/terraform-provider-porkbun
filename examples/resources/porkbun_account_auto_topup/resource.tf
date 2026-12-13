# Turning it on needs allow_purchases = true.
resource "porkbun_account_auto_topup" "account" {
  enabled         = true
  threshold_cents = 2000
  amount_cents    = 5000
}
