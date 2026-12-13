resource "porkbun_email_password" "me" {
  address  = "me@example.com"
  password = var.mailbox_password
}
