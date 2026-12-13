resource "porkbun_hosting_file" "index" {
  domain  = "example.com"
  path    = "index.html"
  content = file("${path.module}/site/index.html")
}

resource "porkbun_hosting_file" "logo" {
  domain         = "example.com"
  path           = "img/logo.png"
  content_base64 = filebase64("${path.module}/site/img/logo.png")
}
