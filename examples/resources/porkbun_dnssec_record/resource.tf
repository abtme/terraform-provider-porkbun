resource "porkbun_dnssec_record" "ds" {
  domain      = "example.com"
  key_tag     = "2371"
  alg         = "13"
  digest_type = "2"
  digest      = "1F3A...E9"
}
