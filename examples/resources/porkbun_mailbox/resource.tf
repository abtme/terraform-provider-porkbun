# Free: set up the trial mailbox that came with the registration.
resource "porkbun_mailbox" "me" {
  domain  = "example.com"
  address = "me"
}

# Paid (needs allow_purchases = true): buy another mailbox.
resource "porkbun_mailbox" "sales" {
  domain     = "example.com"
  address    = "sales"
  cost_cents = 3600
}
