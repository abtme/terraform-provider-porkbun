resource "porkbun_domain_nameservers" "this" {
  domain      = "example.com"
  nameservers = ["ns1.example.net", "ns2.example.net"]
}
