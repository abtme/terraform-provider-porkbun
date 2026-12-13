resource "porkbun_webhook" "events" {
  url    = "https://hooks.example.net/porkbun"
  events = ["domain.renewed", "dns.record.created"]
}

output "webhook_secret" {
  value     = porkbun_webhook.events.secret
  sensitive = true
}
