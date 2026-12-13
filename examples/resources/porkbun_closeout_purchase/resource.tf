# Needs allow_purchases = true. cost_cents is totalPrice from closeout/get.
data "porkbun_api_request" "closeout" {
  path = "closeout/get/example.xyz"
}

resource "porkbun_closeout_purchase" "example" {
  domain     = "example.xyz"
  cost_cents = 2500
}
