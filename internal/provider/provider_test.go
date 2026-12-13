package provider

import (
	"encoding/base64"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// These tests run real Terraform against the in-memory fake API. Each apply
// is followed by a plan that must be empty, which catches perpetual diffs.

var factories = map[string]func() (tfprotov6.ProviderServer, error){
	"porkbun": providerserver.NewProtocol6WithError(New("test")()),
}

func TestMain(m *testing.M) {
	// The fake API needs no network; let the tests run without TF_ACC.
	if os.Getenv("TF_ACC") == "" {
		os.Setenv("TF_ACC", "1")
	}
	os.Exit(m.Run())
}

func cfg(url, body string) string {
	return fmt.Sprintf(`
provider "porkbun" {
  base_url       = %q
  api_key        = "pk1_test"
  secret_api_key = "sk1_test"
  max_retries    = 0
}
%s`, url, body)
}

func run(t *testing.T, steps ...resource.TestStep) {
	resource.UnitTest(t, resource.TestCase{ProtoV6ProviderFactories: factories, Steps: steps})
}

func TestDNSRecord(t *testing.T) {
	f := newFake()
	u := f.start(t)
	run(t,
		resource.TestStep{
			Config: cfg(u, `
resource "porkbun_dns_record" "www" {
  domain  = "example.com"
  name    = "www"
  type    = "A"
  content = "192.0.2.10"
}
resource "porkbun_dns_record" "apex_mx" {
  domain  = "example.com"
  type    = "MX"
  content = "Mail.Example.com"
  prio    = 10
  ttl     = 3600
  notes   = "primary"
}`),
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr("porkbun_dns_record.www", "fqdn", "www.example.com"),
				resource.TestCheckResourceAttr("porkbun_dns_record.www", "ttl", "600"),
				resource.TestCheckResourceAttr("porkbun_dns_record.www", "prio", "0"),
				resource.TestCheckResourceAttr("porkbun_dns_record.apex_mx", "name", ""),
				resource.TestCheckResourceAttr("porkbun_dns_record.apex_mx", "prio", "10"),
				resource.TestCheckResourceAttr("porkbun_dns_record.apex_mx", "ttl", "3600"),
			),
		},
		resource.TestStep{
			Config: cfg(u, `
resource "porkbun_dns_record" "www" {
  domain  = "example.com"
  name    = "web"
  type    = "A"
  content = "192.0.2.11"
  ttl     = 900
}
resource "porkbun_dns_record" "apex_mx" {
  domain  = "example.com"
  type    = "MX"
  content = "Mail.Example.com"
  prio    = 10
  ttl     = 3600
  notes   = "primary"
}`),
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr("porkbun_dns_record.www", "fqdn", "web.example.com"),
				resource.TestCheckResourceAttr("porkbun_dns_record.www", "content", "192.0.2.11"),
				resource.TestCheckResourceAttr("porkbun_dns_record.www", "ttl", "900"),
			),
		},
		resource.TestStep{
			ResourceName:      "porkbun_dns_record.www",
			ImportState:       true,
			ImportStateVerify: true,
			ImportStateIdFunc: func(s *terraform.State) (string, error) {
				return "example.com/" + s.RootModule().Resources["porkbun_dns_record.www"].Primary.ID, nil
			},
		},
		resource.TestStep{
			// Removing the resources deletes the records.
			Config: cfg(u, ``),
			Check: func(*terraform.State) error {
				if n := len(f.records["example.com"]); n != 0 {
					return fmt.Errorf("%d records left after destroy", n)
				}
				return nil
			},
		},
	)
}

func TestDNSRecordGoneOutsideTerraform(t *testing.T) {
	f := newFake()
	u := f.start(t)
	conf := cfg(u, `
resource "porkbun_dns_record" "txt" {
  domain  = "example.com"
  name    = "_check"
  type    = "TXT"
  content = "hello"
}`)
	run(t,
		resource.TestStep{Config: conf},
		resource.TestStep{
			PreConfig: func() { f.mu.Lock(); f.records["example.com"] = nil; f.mu.Unlock() },
			Config:    conf,
			Check:     resource.TestCheckResourceAttr("porkbun_dns_record.txt", "content", "hello"),
		},
	)
}

func TestDNSRecordsDataSource(t *testing.T) {
	f := newFake()
	u := f.start(t)
	run(t, resource.TestStep{
		Config: cfg(u, `
resource "porkbun_dns_record" "a" {
  domain  = "example.com"
  name    = "a"
  type    = "A"
  content = "192.0.2.1"
}
resource "porkbun_dns_record" "txt" {
  domain  = "example.com"
  type    = "TXT"
  content = "v=spf1 -all"
}
data "porkbun_dns_records" "txt" {
  domain     = "example.com"
  type       = "TXT"
  depends_on = [porkbun_dns_record.a, porkbun_dns_record.txt]
}`),
		Check: resource.ComposeTestCheckFunc(
			resource.TestCheckResourceAttr("data.porkbun_dns_records.txt", "records.#", "1"),
			resource.TestCheckResourceAttr("data.porkbun_dns_records.txt", "records.0.name", ""),
			resource.TestCheckResourceAttr("data.porkbun_dns_records.txt", "records.0.content", "v=spf1 -all"),
		),
	})
}

func TestNameserversGlueDNSSEC(t *testing.T) {
	f := newFake()
	u := f.start(t)
	conf := cfg(u, `
resource "porkbun_domain_nameservers" "ns" {
  domain      = "example.com"
  nameservers = ["NS1.Example.net", "ns2.example.net."]
}
resource "porkbun_glue_record" "ns1" {
  domain    = "example.com"
  subdomain = "ns1"
  ips       = ["192.0.2.53", "2001:db8::53"]
}
resource "porkbun_dnssec_record" "ds" {
  domain      = "example.com"
  key_tag     = "2371"
  alg         = "13"
  digest_type = "2"
  digest      = "abcdef0123"
}
data "porkbun_nameservers" "ns" {
  domain     = "example.com"
  depends_on = [porkbun_domain_nameservers.ns]
}
data "porkbun_glue_records" "g" {
  domain     = "example.com"
  depends_on = [porkbun_glue_record.ns1]
}
data "porkbun_dnssec_records" "d" {
  domain     = "example.com"
  depends_on = [porkbun_dnssec_record.ds]
}`)
	run(t,
		resource.TestStep{
			Config: conf,
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr("porkbun_glue_record.ns1", "host", "ns1.example.com"),
				resource.TestCheckResourceAttr("data.porkbun_nameservers.ns", "nameservers.0", "ns1.example.net"),
				resource.TestCheckResourceAttr("data.porkbun_glue_records.g", "glue.0.v6.0", "2001:db8::53"),
				resource.TestCheckResourceAttr("data.porkbun_dnssec_records.d", "records.0.digest", "ABCDEF0123"),
			),
		},
		resource.TestStep{
			Config: strings.Replace(conf, `"192.0.2.53", "2001:db8::53"`, `"192.0.2.54"`, 1),
			Check:  resource.TestCheckResourceAttr("porkbun_glue_record.ns1", "ips.#", "1"),
		},
		resource.TestStep{
			ResourceName: "porkbun_glue_record.ns1", ImportState: true, ImportStateVerify: true, ImportStateId: "example.com/ns1",
		},
		resource.TestStep{
			ResourceName: "porkbun_dnssec_record.ds", ImportState: true, ImportStateId: "example.com/2371",
		},
	)
}

func TestURLForward(t *testing.T) {
	f := newFake()
	u := f.start(t)
	run(t,
		resource.TestStep{
			Config: cfg(u, `
resource "porkbun_url_forward" "shop" {
  domain       = "example.com"
  subdomain    = "shop"
  location     = "https://shop.example.net/"
  type         = "permanent"
  include_path = true
}
data "porkbun_url_forwards" "all" {
  domain     = "example.com"
  depends_on = [porkbun_url_forward.shop]
}`),
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr("porkbun_url_forward.shop", "redirect_type", "301"),
				resource.TestCheckResourceAttr("porkbun_url_forward.shop", "include_path", "true"),
				resource.TestCheckResourceAttr("porkbun_url_forward.shop", "wildcard", "false"),
				resource.TestCheckResourceAttr("data.porkbun_url_forwards.all", "forwards.#", "1"),
			),
		},
		resource.TestStep{
			ResourceName: "porkbun_url_forward.shop", ImportState: true, ImportStateVerify: true,
			ImportStateIdFunc: func(s *terraform.State) (string, error) {
				return s.RootModule().Resources["porkbun_url_forward.shop"].Primary.ID, nil
			},
		},
		resource.TestStep{
			// Changing location replaces the forward.
			Config: cfg(u, `
resource "porkbun_url_forward" "shop" {
  domain       = "example.com"
  subdomain    = "shop"
  location     = "https://new.example.net"
  type         = "permanent"
  include_path = true
}`),
			Check: func(*terraform.State) error {
				if n := len(f.forwards["example.com"]); n != 1 {
					return fmt.Errorf("want 1 forward after replace, have %d", n)
				}
				return nil
			},
		},
	)
}

func TestAutoRenewAndDomainData(t *testing.T) {
	f := newFake()
	u := f.start(t)
	run(t,
		resource.TestStep{
			Config: cfg(u, `
resource "porkbun_domain_auto_renew" "a" {
  domain  = "example.com"
  enabled = true
}
data "porkbun_domain" "d" {
  name       = "example.com"
  depends_on = [porkbun_domain_auto_renew.a]
}
data "porkbun_domains" "all" {}
data "porkbun_domains" "net" { name_contains = ".net" }
data "porkbun_ping" "p" {}`),
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr("porkbun_domain_auto_renew.a", "expire_date", "2027-01-01 00:00:00"),
				resource.TestCheckResourceAttr("data.porkbun_domain.d", "info.auto_renew", "true"),
				resource.TestCheckResourceAttr("data.porkbun_domain.d", "info.security_lock", "true"),
				resource.TestCheckResourceAttr("data.porkbun_domains.all", "names.#", "2"),
				resource.TestCheckResourceAttr("data.porkbun_domains.all", "domains.0.labels.0", "prod"),
				resource.TestCheckResourceAttr("data.porkbun_domains.net", "names.0", "example.net"),
				resource.TestCheckResourceAttr("data.porkbun_ping.p", "your_ip", "192.0.2.1"),
			),
		},
		resource.TestStep{
			Config: cfg(u, `
resource "porkbun_domain_auto_renew" "a" {
  domain  = "example.com"
  enabled = false
}`),
			Check: func(*terraform.State) error {
				if f.autoRen["example.com"] != 0 {
					return fmt.Errorf("auto-renew still on")
				}
				return nil
			},
		},
	)
}

func TestContacts(t *testing.T) {
	f := newFake()
	u := f.start(t)
	run(t,
		resource.TestStep{
			Config: cfg(u, `
resource "porkbun_domain_contacts" "c" {
  domain = "example.com"
  registrant = {
    first_name = "Ada"
    last_name  = "Lovelace"
    address1   = "1 Countess Rd"
    city       = "London"
    postal_code = "NW5 1AA"
    country    = "GB"
    phone      = "2071234567"
    phone_country_code = "44"
    email      = "ada@example.org"
  }
}
data "porkbun_domain_contacts" "c" {
  domain     = "example.com"
  depends_on = [porkbun_domain_contacts.c]
}`),
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr("porkbun_domain_contacts.c", "registrant.city", "London"),
				resource.TestCheckResourceAttr("data.porkbun_domain_contacts.c", "registrant.city", "LONDON"),
				// admin was not set, so it keeps its old value
				resource.TestCheckResourceAttr("data.porkbun_domain_contacts.c", "admin.first_name", "Old"),
			),
		},
	)
}

func TestEmailForwardAndWebhook(t *testing.T) {
	f := newFake()
	u := f.start(t)
	run(t,
		resource.TestStep{
			Config: cfg(u, `
resource "porkbun_email_forward" "info" {
  domain     = "example.com"
  address    = "info"
  forward_to = "me@example.net"
}
resource "porkbun_webhook" "w" {
  url    = "https://hooks.example.net/porkbun"
  events = ["dns.record.created"]
}
data "porkbun_email_forwards" "e" {
  domain     = "example.com"
  depends_on = [porkbun_email_forward.info]
}
data "porkbun_webhook_event_types" "t" {}
data "porkbun_webhooks" "all" { depends_on = [porkbun_webhook.w] }`),
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr("porkbun_email_forward.info", "email", "info@example.com"),
				resource.TestCheckResourceAttr("data.porkbun_email_forwards.e", "forwards.0.address", "info@example.com"),
				resource.TestCheckResourceAttr("porkbun_webhook.w", "secret", "whsec_abc"),
				resource.TestCheckResourceAttr("porkbun_webhook.w", "enabled", "true"),
				resource.TestCheckResourceAttr("data.porkbun_webhook_event_types.t", "event_types.#", "2"),
				resource.TestCheckResourceAttr("data.porkbun_webhooks.all", "webhooks.#", "1"),
			),
		},
		resource.TestStep{
			Config: cfg(u, `
resource "porkbun_email_forward" "info" {
  domain     = "example.com"
  address    = "info"
  forward_to = "me@example.net"
}
resource "porkbun_webhook" "w" {
  url     = "https://hooks.example.net/porkbun2"
  events  = ["dns.record.created", "domain.renewed"]
  enabled = false
}`),
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr("porkbun_webhook.w", "secret", "whsec_abc"),
				resource.TestCheckResourceAttr("porkbun_webhook.w", "events.#", "2"),
			),
		},
		resource.TestStep{
			ResourceName: "porkbun_email_forward.info", ImportState: true, ImportStateVerify: true,
			ImportStateId: "example.com/info/me@example.net",
		},
	)
}

func TestLinkInBio(t *testing.T) {
	f := newFake()
	u := f.start(t)
	run(t,
		resource.TestStep{
			Config: cfg(u, `
resource "porkbun_linkinbio_page" "p" {
  domain                = "example.com"
  title                 = "Jane Baker"
  bio                   = "Bread and more"
  socials               = { instagram = "janebakes" }
  preset                = "ocean"
  page_background_color = "#abcdef"
}
resource "porkbun_linkinbio_link" "shop" {
  domain     = "example.com"
  title      = "Shop"
  url        = "https://shop.example.net"
  depends_on = [porkbun_linkinbio_page.p]
}`),
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr("porkbun_linkinbio_page.p", "status", "ACTIVE"),
				resource.TestCheckResourceAttr("porkbun_linkinbio_page.p", "font_family", "inter"),
				resource.TestCheckResourceAttr("porkbun_linkinbio_page.p", "socials.instagram", "janebakes"),
				resource.TestCheckResourceAttr("porkbun_linkinbio_link.shop", "type", "link"),
				resource.TestCheckResourceAttr("porkbun_linkinbio_link.shop", "enabled", "true"),
			),
		},
		resource.TestStep{
			Config: cfg(u, `
resource "porkbun_linkinbio_page" "p" {
  domain                = "example.com"
  title                 = "Jane Baker"
  bio                   = "Bread and more"
  socials               = { youtube = "janebakes" }
  preset                = "ocean"
  page_background_color = "#abcdef"
}
resource "porkbun_linkinbio_link" "shop" {
  domain     = "example.com"
  title      = "My shop"
  url        = "https://shop.example.net"
  enabled    = false
  depends_on = [porkbun_linkinbio_page.p]
}
data "porkbun_linkinbio_page" "d" {
  domain     = "example.com"
  depends_on = [porkbun_linkinbio_link.shop]
}`),
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr("porkbun_linkinbio_page.p", "socials.%", "1"),
				resource.TestCheckResourceAttr("porkbun_linkinbio_link.shop", "title", "My shop"),
				resource.TestCheckResourceAttr("data.porkbun_linkinbio_page.d", "links.#", "2"),
			),
		},
	)
}

func TestHosting(t *testing.T) {
	f := newFake()
	f.hosting["example.com"] = map[string]interface{}{
		"domain": "example.com", "product": "wordpress", "status": "ACTIVE", "autoRenew": false, "expireDate": "2027-02-01",
		"wordpress": map[string]interface{}{"adminUrl": "https://example.com/wp-admin", "restUrl": "https://example.com/wp-json/",
			"site": map[string]interface{}{"phpVersion": "8.3", "availablePhpVersions": []string{"8.3", "8.4"}, "wordPressVersion": "latest"}},
	}
	u := f.start(t)
	png := base64.StdEncoding.EncodeToString([]byte{0x89, 'P', 'N', 'G', 0, 1, 2})
	run(t,
		resource.TestStep{
			Config: cfg(u, fmt.Sprintf(`
resource "porkbun_hosting_settings" "s" {
  domain         = "example.com"
  auto_renew     = true
  php_version    = "8.4"
  search_visible = false
}
resource "porkbun_hosting_file" "index" {
  domain  = "example.com"
  path    = "index.html"
  content = "<h1>hi</h1>"
}
resource "porkbun_hosting_file" "logo" {
  domain         = "example.com"
  path           = "img/logo.png"
  content_base64 = %q
}
data "porkbun_hosting" "h" {
  domain     = "example.com"
  depends_on = [porkbun_hosting_settings.s]
}`, png)),
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr("data.porkbun_hosting.h", "php_version", "8.4"),
				resource.TestCheckResourceAttr("data.porkbun_hosting.h", "auto_renew", "true"),
				resource.TestCheckResourceAttr("porkbun_hosting_settings.s", "product", "wordpress"),
				func(*terraform.State) error {
					if string(f.files["example.com"]["index.html"]) != "<h1>hi</h1>" {
						return fmt.Errorf("index.html not deployed")
					}
					return nil
				},
			),
		},
		resource.TestStep{
			// A change made outside Terraform is put back.
			PreConfig: func() { f.mu.Lock(); f.files["example.com"]["index.html"] = []byte("tampered"); f.mu.Unlock() },
			Config: cfg(u, fmt.Sprintf(`
resource "porkbun_hosting_settings" "s" {
  domain         = "example.com"
  auto_renew     = true
  php_version    = "8.4"
  search_visible = false
}
resource "porkbun_hosting_file" "index" {
  domain  = "example.com"
  path    = "index.html"
  content = "<h1>hi</h1>"
}
resource "porkbun_hosting_file" "logo" {
  domain         = "example.com"
  path           = "img/logo.png"
  content_base64 = %q
}`, png)),
			Check: func(*terraform.State) error {
				if string(f.files["example.com"]["index.html"]) != "<h1>hi</h1>" {
					return fmt.Errorf("index.html not restored")
				}
				return nil
			},
		},
	)
}

func TestAPIRequest(t *testing.T) {
	f := newFake()
	u := f.start(t)
	run(t,
		resource.TestStep{
			Config: cfg(u, `
data "porkbun_api_request" "ns" {
  path = "domain/getNs/example.com"
}
output "first_ns" {
  value = jsondecode(nonsensitive(data.porkbun_api_request.ns.response_json)).ns[0]
}`),
			Check: resource.TestCheckOutput("first_ns", "curitiba.ns.porkbun.com"),
		},
		resource.TestStep{
			Config:      cfg(u, `data "porkbun_api_request" "bad" { path = "domain/create/example.com" }`),
			ExpectError: regexp.MustCompile(`not a read-only endpoint`),
		},
	)
}

func TestReadOnlyPath(t *testing.T) {
	allowed := []string{"ping", "dns/retrieve/x.com", "dns/retrieve/x.com/1", "domain/getNs/x.com", "domain/listAll",
		"dns/history/x.com", "hosting/plans", "account/invoices", "pricing/get", "domain/checkDomain/x.com", "cloudflare/getZone/x.com"}
	refused := []string{"", "dns/create/x.com", "domain/create/x.com", "domain/renew/x.com", "account/topup", "dns/restore/x.com",
		"webhook/delete", "sandbox/reset", "hosting/deploy/x.com", "apikey/revoke", "dns", "mock/ping"}
	for _, p := range allowed {
		if !readOnlyPath(p) {
			t.Errorf("%s should be allowed", p)
		}
	}
	for _, p := range refused {
		if readOnlyPath(p) {
			t.Errorf("%s should be refused", p)
		}
	}
}
