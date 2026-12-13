data "porkbun_ping" "this" {}

output "my_ip" {
  value = data.porkbun_ping.this.your_ip
}
