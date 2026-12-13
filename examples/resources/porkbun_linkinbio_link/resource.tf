resource "porkbun_linkinbio_link" "shop" {
  domain = porkbun_linkinbio_page.this.domain
  title  = "Shop"
  url    = "https://shop.example.net"
}
