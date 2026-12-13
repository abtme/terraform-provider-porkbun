resource "porkbun_domain_contacts" "this" {
  domain = "example.com"

  # Only the roles set here are managed.
  registrant = {
    first_name         = "Ada"
    last_name          = "Lovelace"
    organization       = "Analytical Engines"
    address1           = "1 Example Street"
    city               = "London"
    postal_code        = "N1 1AA"
    country            = "GB"
    phone              = "2070000000"
    phone_country_code = "44"
    email              = "hostmaster@example.com"
  }
}
