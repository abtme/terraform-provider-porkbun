package provider

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func init() { pollInterval = 10 * time.Millisecond }

// cfgBuy is cfg with purchases allowed.
func cfgBuy(url, body string) string {
	return strings.Replace(cfg(url, body), "max_retries    = 0", "max_retries    = 0\n  allow_purchases = true", 1)
}

func checkFake(desc string, ok func() bool) resource.TestCheckFunc {
	return func(*terraform.State) error {
		if !ok() {
			return fmt.Errorf("fake API: %s", desc)
		}
		return nil
	}
}

func TestCloudflare(t *testing.T) {
	f := newFake()
	u := f.start(t)
	run(t,
		resource.TestStep{
			Config: cfg(u, `
resource "porkbun_cloudflare_record" "www" {
  domain  = "example.com"
  name    = "www"
  type    = "a"
  content = "192.0.2.10"
  proxied = true
}
resource "porkbun_cloudflare_record" "caa" {
  domain = "example.com"
  type   = "CAA"
  data   = jsonencode({ flags = 0, tag = "issue", value = "letsencrypt.org" })
}
resource "porkbun_cloudflare_zone_settings" "z" {
  domain          = "example.com"
  ssl             = "strict"
  min_tls_version = "1.2"
}
data "porkbun_cloudflare_records" "all" {
  domain     = "example.com"
  depends_on = [porkbun_cloudflare_record.www, porkbun_cloudflare_record.caa]
}`),
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr("porkbun_cloudflare_record.www", "fqdn", "www.example.com"),
				resource.TestCheckResourceAttr("porkbun_cloudflare_record.www", "ttl", "1"),
				resource.TestCheckResourceAttr("porkbun_cloudflare_record.caa", "name", "@"),
				resource.TestCheckResourceAttr("data.porkbun_cloudflare_records.all", "records.#", "2"),
				checkFake("zone settings not set", func() bool {
					return f.x.cfZone["example.com"]["ssl"] == "strict" && f.x.cfZone["example.com"]["cache_level"] == ""
				}),
			),
		},
		resource.TestStep{
			Config: cfg(u, `
resource "porkbun_cloudflare_record" "www" {
  domain  = "example.com"
  name    = "www"
  type    = "a"
  content = "192.0.2.11"
  comment = "moved"
}
resource "porkbun_cloudflare_record" "caa" {
  domain = "example.com"
  type   = "CAA"
  data   = jsonencode({ flags = 0, tag = "issue", value = "letsencrypt.org" })
}
resource "porkbun_cloudflare_proxy" "p" {
  domain  = "example.com"
  enabled = false
  records = ["www"]
}`),
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr("porkbun_cloudflare_record.www", "content", "192.0.2.11"),
				resource.TestCheckResourceAttr("porkbun_cloudflare_record.www", "proxied", "false"),
			),
		},
		resource.TestStep{
			ResourceName: "porkbun_cloudflare_record.www", ImportState: true, ImportStateVerify: true,
			ImportStateVerifyIgnore: []string{"type"}, // config says "a"; import reads "A"
			ImportStateIdFunc: func(s *terraform.State) (string, error) {
				return "example.com/" + s.RootModule().Resources["porkbun_cloudflare_record.www"].Primary.ID, nil
			},
		},
	)
}

func TestWebhookRotateAndLinkOrder(t *testing.T) {
	f := newFake()
	u := f.start(t)
	base := `
resource "porkbun_webhook" "w" {
  url                   = "https://hooks.example.net/porkbun"
  events                = ["dns.record.created"]
  rotate_secret_trigger = %q
}
resource "porkbun_linkinbio_page" "p" {
  domain = "example.com"
}
resource "porkbun_linkinbio_link" "a" {
  domain = porkbun_linkinbio_page.p.domain
  title  = "Shop"
  url    = "https://shop.example.net"
}
resource "porkbun_linkinbio_link_order" "o" {
  domain   = porkbun_linkinbio_page.p.domain
  link_ids = [porkbun_linkinbio_link.a.link_id]
}`
	run(t,
		resource.TestStep{
			Config: cfg(u, fmt.Sprintf(base, "1")),
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr("porkbun_webhook.w", "secret", "whsec_abc"),
				checkFake("new link not first", func() bool {
					links := f.lib["example.com"]["links"].([]interface{})
					return len(links) == 2 && links[0].(map[string]interface{})["title"] == "Shop"
				}),
			),
		},
		resource.TestStep{
			Config: cfg(u, fmt.Sprintf(base, "2")),
			Check: resource.ComposeTestCheckFunc(
				resource.TestMatchResourceAttr("porkbun_webhook.w", "secret", regexp.MustCompile(`^whsec_rot`)),
			),
		},
	)
}

func TestStagingBackupDirectory(t *testing.T) {
	f := newFake()
	u := f.start(t)
	run(t,
		resource.TestStep{
			Config: cfg(u, `
resource "porkbun_hosting_staging" "s" {
  domain             = "example.com"
  block_api_requests = true
}
resource "porkbun_hosting_backup" "b" {
  domain   = "example.com"
  triggers = { when = "one" }
}
resource "porkbun_hosting_directory" "d" {
  domain = "example.com"
  path   = "assets/img"
}
data "porkbun_hosting_backups" "all" {
  domain     = "example.com"
  depends_on = [porkbun_hosting_backup.b]
}`),
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr("porkbun_hosting_staging.s", "password_protection", "true"),
				resource.TestCheckResourceAttr("porkbun_hosting_staging.s", "password", "gen-stage-pw"),
				resource.TestCheckResourceAttr("porkbun_hosting_staging.s", "block_email", "true"),
				resource.TestCheckResourceAttr("porkbun_hosting_staging.s", "block_api_requests", "true"),
				resource.TestCheckResourceAttr("porkbun_hosting_staging.s", "environment", "staging"),
				resource.TestCheckResourceAttrSet("porkbun_hosting_backup.b", "files_backup_id"),
				resource.TestCheckResourceAttrSet("porkbun_hosting_backup.b", "database_backup_id"),
				resource.TestCheckResourceAttr("data.porkbun_hosting_backups.all", "backups.#", "2"),
			),
		},
		resource.TestStep{
			Config: cfg(u, `
resource "porkbun_hosting_staging" "s" {
  domain              = "example.com"
  password_protection = false
  environment         = "production"
}
resource "porkbun_hosting_backup" "b" {
  domain   = "example.com"
  triggers = { when = "two" }
}`),
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr("porkbun_hosting_staging.s", "password_protection", "false"),
				resource.TestCheckResourceAttr("porkbun_hosting_staging.s", "environment", "production"),
				resource.TestCheckResourceAttr("porkbun_hosting_staging.s", "block_api_requests", "true"),
				checkFake("directory not removed / backups not replaced", func() bool {
					_, dir := f.files["example.com"]["assets/img"]
					return !dir && len(f.x.backups["example.com"]) == 2
				}),
			),
		},
		resource.TestStep{
			Config: cfg(u, ``),
			Check: checkFake("staging or backups left", func() bool {
				return f.x.staging["example.com"] == nil && len(f.x.backups["example.com"]) == 0
			}),
		},
	)
}

func TestEmailPasswordShareAgent(t *testing.T) {
	f := newFake()
	u := f.start(t)
	run(t,
		resource.TestStep{
			Config: cfg(u, `
resource "porkbun_email_password" "me" {
  address  = "me@example.com"
  password = "Correct-Horse-1!"
}
resource "porkbun_site_share" "s" {
  domain      = "example.com"
  shared_with = "Designer"
}
resource "porkbun_ans_agent" "a" {
  endpoint_url     = "https://agent.example.com/mcp"
  identity_csr_pem = "-----BEGIN CERTIFICATE REQUEST-----\nTEST\n-----END CERTIFICATE REQUEST-----\n"
  protocol         = "MCP"
  enable_dnssec    = true
}
data "porkbun_site_shares" "all" { depends_on = [porkbun_site_share.s] }`),
			ExpectNonEmptyPlan: false,
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr("porkbun_site_share.s", "status", "PENDING"),
				resource.TestMatchResourceAttr("porkbun_site_share.s", "approve_url", regexp.MustCompile(`/approve/`)),
				resource.TestCheckResourceAttr("porkbun_ans_agent.a", "status", "ACTIVE"),
				resource.TestCheckResourceAttr("porkbun_ans_agent.a", "ans_name", "ans://v1.0.0.agent.example.com"),
				resource.TestCheckResourceAttr("data.porkbun_site_shares.all", "shares.#", "1"),
				checkFake("password/dnssec not set", func() bool {
					for _, a := range f.x.agents {
						if a["dnssec"] != true {
							return false
						}
					}
					return f.x.emailPw["me@example.com"] == "Correct-Horse-1!"
				}),
			),
		},
		resource.TestStep{
			Config: cfg(u, ``),
			Check: checkFake("share or agent not revoked", func() bool {
				for _, s := range f.x.shares {
					if s["status"] != "REVOKED" {
						return false
					}
				}
				for _, a := range f.x.agents {
					if a["status"] != "REVOKED" {
						return false
					}
				}
				return true
			}),
		},
	)
}

func TestPurchasesBlockedByDefault(t *testing.T) {
	f := newFake()
	u := f.start(t)
	for _, res := range []string{
		`resource "porkbun_domain_registration" "r" {
  domain         = "example.org"
  cost_cents     = 1099
  agree_to_terms = true
}`,
		`resource "porkbun_hosting_plan" "h" {
  domain     = "example.com"
  sku        = "PIXIESECURESTATICM2"
  cost_cents = 300
}`,
		`resource "porkbun_mailbox" "m" {
  domain     = "example.com"
  address    = "me"
  cost_cents = 3600
}`,
		`resource "porkbun_account_auto_topup" "t" { enabled = true }`,
	} {
		run(t, resource.TestStep{
			Config: cfg(u, res), PlanOnly: true, ExpectError: regexp.MustCompile(`Purchases are turned off`),
		})
	}
	if len(f.x.bought) != 0 {
		t.Fatalf("bought with purchases off: %v", f.x.bought)
	}
	// A free mailbox setup and auto top-up switched off need no permission.
	f.x.pending["example.com"] = 1
	run(t, resource.TestStep{
		Config: cfg(u, `
resource "porkbun_mailbox" "m" {
  domain  = "example.com"
  address = "me"
}
resource "porkbun_account_auto_topup" "t" {
  enabled         = false
  threshold_cents = 500
}`),
		Check: resource.ComposeTestCheckFunc(
			resource.TestCheckResourceAttr("porkbun_mailbox.m", "id", "me@example.com"),
			resource.TestCheckResourceAttr("porkbun_mailbox.m", "password", "Trial-Pass-9!"),
			resource.TestCheckResourceAttr("porkbun_mailbox.m", "trial", "true"),
			resource.TestCheckResourceAttr("porkbun_account_auto_topup.t", "threshold_cents", "500"),
		),
	})
}

func TestPurchases(t *testing.T) {
	f := newFake()
	u := f.start(t)
	run(t,
		resource.TestStep{ // wrong price: the dry run stops it before any charge
			Config: cfgBuy(u, `
resource "porkbun_domain_registration" "r" {
  domain         = "example.org"
  cost_cents     = 999
  agree_to_terms = true
}`),
			ExpectError: regexp.MustCompile(`cost must be 1099`),
		},
		resource.TestStep{
			Config: cfgBuy(u, `
resource "porkbun_domain_registration" "r" {
  domain         = "example.org"
  cost_cents     = 1099
  agree_to_terms = true
}
resource "porkbun_domain_renewal" "n" {
  domain     = "example.com"
  cost_cents = 1099
  triggers   = { year = "2027" }
}
resource "porkbun_domain_transfer" "t" {
  domain             = "example.io"
  auth_code          = "abc123"
  cost_cents         = 999
  hold_for_dns_setup = true
  cancel_on_destroy  = true
}
data "porkbun_hosting_plans" "p" {}
resource "porkbun_hosting_plan" "h" {
  domain            = "example.net"
  sku               = data.porkbun_hosting_plans.p.plans[0].sku
  cost_cents        = data.porkbun_hosting_plans.p.plans[0].price_cents
  cancel_on_destroy = true
}
resource "porkbun_mailbox" "m" {
  domain     = "example.com"
  address    = "sales"
  cost_cents = 3600
}
resource "porkbun_closeout_purchase" "c" {
  domain     = "example.xyz"
  cost_cents = 2500
}
resource "porkbun_account_auto_topup" "a" {
  enabled         = true
  threshold_cents = 1500
  amount_cents    = 5000
}
data "porkbun_registration_requirements" "com" { tld = "com" }
data "porkbun_auto_topup" "a" { depends_on = [porkbun_account_auto_topup.a] }`),
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttrSet("porkbun_domain_registration.r", "order_id"),
				resource.TestCheckResourceAttr("porkbun_domain_registration.r", "status", "ACTIVE"),
				resource.TestCheckResourceAttr("porkbun_domain_renewal.n", "expire_date", "2027-12-13"),
				resource.TestCheckResourceAttr("porkbun_domain_transfer.t", "status", "PENDINGDNS"),
				resource.TestCheckResourceAttr("porkbun_hosting_plan.h", "status", "ACTIVE"),
				resource.TestCheckResourceAttr("porkbun_hosting_plan.h", "trial", "true"),
				resource.TestCheckResourceAttr("porkbun_mailbox.m", "password", "Gen-Pass-123!"),
				resource.TestCheckResourceAttr("data.porkbun_registration_requirements.com", "api_registerable", "true"),
				resource.TestCheckResourceAttr("data.porkbun_auto_topup.a", "amount_cents", "5000"),
				checkFake("not 6 purchases with distinct idempotency keys", func() bool {
					seen := map[string]bool{}
					for _, k := range f.x.idemKeys {
						seen[k] = true
					}
					return len(f.x.bought) == 6 && len(seen) == 6
				}),
			),
		},
		resource.TestStep{ // new auth code, release the held transfer, renew again
			Config: cfgBuy(u, `
resource "porkbun_domain_registration" "r" {
  domain         = "example.org"
  cost_cents     = 1099
  agree_to_terms = true
}
resource "porkbun_domain_renewal" "n" {
  domain     = "example.com"
  cost_cents = 1099
  triggers   = { year = "2028" }
}
resource "porkbun_domain_transfer" "t" {
  domain             = "example.io"
  auth_code          = "new-code"
  cost_cents         = 999
  hold_for_dns_setup = true
  release            = true
  cancel_on_destroy  = true
}
resource "porkbun_hosting_plan" "h" {
  domain            = "example.net"
  sku               = "PIXIESECURESTATICM2"
  cost_cents        = 300
  cancel_on_destroy = true
}
resource "porkbun_mailbox" "m" {
  domain     = "example.com"
  address    = "sales"
  cost_cents = 3600
}
resource "porkbun_closeout_purchase" "c" {
  domain     = "example.xyz"
  cost_cents = 2500
}
resource "porkbun_account_auto_topup" "a" {
  enabled         = true
  threshold_cents = 1500
  amount_cents    = 5000
}`),
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr("porkbun_domain_transfer.t", "status", "PENDING"),
				checkFake("auth code not sent / renewal not repeated", func() bool {
					return f.x.transfers["example.io"]["authCode"] == "new-code" && len(f.x.bought) == 7
				}),
			),
		},
		resource.TestStep{
			Config: cfgBuy(u, ``),
			Check: checkFake("hosting not cancelled / transfer not cancelled / buys after destroy", func() bool {
				return f.hosting["example.net"] == nil && f.x.transfers["example.io"]["status"] == "CANCELLED" && len(f.x.bought) == 7
			}),
		},
	)
}

func TestAPIRequestGetOnly(t *testing.T) {
	for _, c := range []struct {
		path, method string
		want         bool
	}{
		{"account/autoTopup", "GET", true},
		{"account/autoTopup", "POST", false},
		{"hosting/backups/example.com", "POST", true},
		{"account/invoicePdf/123", "GET", true},
		{"mock/autoTopup", "GET", false},
	} {
		if got := readOnlyCall(c.path, c.method); got != c.want {
			t.Errorf("readOnlyCall(%q, %q) = %v, want %v", c.path, c.method, got, c.want)
		}
	}
}
