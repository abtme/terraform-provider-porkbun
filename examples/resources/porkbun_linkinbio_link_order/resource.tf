resource "porkbun_linkinbio_link_order" "order" {
  domain = "example.com"
  link_ids = [
    porkbun_linkinbio_link.shop.link_id,
    porkbun_linkinbio_link.blog.link_id,
  ]
}
