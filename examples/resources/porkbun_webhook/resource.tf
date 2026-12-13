resource "porkbun_webhook" "events" {
  url    = "https://hooks.example.net/porkbun"
  events = ["domain.renewed", "dns.record.created"]

  # Change this to have Porkbun issue a new signing secret.
  rotate_secret_trigger = "2026-12"
}

output "webhook_secret" {
  value     = porkbun_webhook.events.secret
  sensitive = true
}
