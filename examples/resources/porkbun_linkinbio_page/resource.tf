resource "porkbun_linkinbio_page" "this" {
  domain  = "example.com"
  title   = "Jane Baker"
  bio     = "Bread, cakes and classes"
  socials = { instagram = "janebakes" }
  preset  = "ocean"
}
