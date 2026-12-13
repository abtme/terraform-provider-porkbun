# Terraform Provider for Porkbun

A [Terraform](https://www.terraform.io) / [OpenTofu](https://opentofu.org)
provider for the [Porkbun API v3](https://porkbun.com/api/json/v3/documentation):
DNS, nameservers, glue, DNSSEC, URL and email forwarding, WHOIS contacts,
auto-renew, webhooks, Link in Bio pages, hosting (files, staging, backups),
mailboxes, site shares, Cloudflare-connected zones, agent names (ANS) and,
when you allow it, purchases: registrations, renewals, transfers, hosting
plans, mailboxes, closeouts and auto top-up.

## Using the provider

```hcl
terraform {
  required_providers {
    porkbun = {
      source = "registry.terraform.io/abtme/porkbun"
    }
  }
}

# Or set PORKBUN_API_KEY and PORKBUN_SECRET_API_KEY.
provider "porkbun" {
  api_key        = var.porkbun_api_key
  secret_api_key = var.porkbun_secret_api_key
}

resource "porkbun_dns_record" "www" {
  domain  = "example.com"
  name    = "www"
  type    = "A"
  content = "192.0.2.10"
}
```

Before you start:

- Create an API key at <https://porkbun.com/account/api>. Give it the scopes
  you need (`read`, `dns`, `domains`, `email`, `hosting`; auto-renew on
  needs `purchase` too, as do the paid resources).
- Turn on **API Access** for every domain you manage, in the domain's
  details in the Porkbun UI. Otherwise calls for that domain fail.
- If the key has an IP allowlist and your machine has IPv6, either allow
  your IPv6 address or set
  `base_url = "https://api-ipv4.porkbun.com/api/json/v3"`. The `porkbun_ping`
  data source shows the address Porkbun sees.

Rate-limited calls (HTTP 429) are retried after the server's `Retry-After`
(`max_retries`, default 5). Set `PORKBUN_DEBUG_HTTP=1` to log every request
and response to stderr, with the keys redacted.

## Resources

| Resource | Manages |
|---|---|
| `porkbun_dns_record` | A DNS record (A, AAAA, MX, CNAME, ALIAS, TXT, NS, SRV, TLSA, CAA, SSHFP, HTTPS, SVCB, DS, SMIMEA, OPENPGPKEY) |
| `porkbun_domain_nameservers` | A domain's nameservers at the registry |
| `porkbun_glue_record` | A glue host (e.g. ns1.example.com) |
| `porkbun_dnssec_record` | A DS record at the registry |
| `porkbun_url_forward` | A web redirect |
| `porkbun_domain_auto_renew` | Auto-renew on or off |
| `porkbun_domain_contacts` | WHOIS contacts (only the roles you set) |
| `porkbun_email_forward` | Email forwarding of one address |
| `porkbun_webhook` | A webhook endpoint (signing secret exported) |
| `porkbun_linkinbio_page` | Link in Bio page: profile, socials, appearance, settings |
| `porkbun_linkinbio_link` | One link on a Link in Bio page |
| `porkbun_hosting_settings` | Hosting auto-renew, PHP and WordPress version, search visibility |
| `porkbun_hosting_file` | One file on Secure Static Hosting |
| `porkbun_hosting_wp_credentials` | A WordPress application password |
| `porkbun_hosting_staging` | The staging copy of a WordPress site and its gate/guard settings |
| `porkbun_hosting_backup` | An on-demand site backup (files + database) |
| `porkbun_hosting_directory` | An empty directory on static hosting |
| `porkbun_linkinbio_link_order` | The order of links on a Link in Bio page |
| `porkbun_email_password` | A mailbox password (write-only) |
| `porkbun_site_share` | Sharing one site with someone, after your approval on porkbun.com |
| `porkbun_cloudflare_record` | A record in a Cloudflare-connected zone |
| `porkbun_cloudflare_proxy` | Cloudflare proxy (orange cloud) on or off |
| `porkbun_cloudflare_zone_settings` | SSL mode, HTTPS, TLS minimum, cache level... |
| `porkbun_ans_agent` | An AI agent name (experimental; public and permanent) |

Resources that spend money (see "Purchases" below):

| Resource | Buys |
|---|---|
| `porkbun_domain_registration` | A new domain |
| `porkbun_domain_renewal` | One renewal (change `triggers` to renew again) |
| `porkbun_domain_transfer` | An inbound transfer, optionally held until the DNS zone is ready |
| `porkbun_hosting_plan` | A hosting plan (first one per product is a 15-day trial) |
| `porkbun_mailbox` | A mailbox (free when setting up a trial or paid-for one) |
| `porkbun_closeout_purchase` | An expired domain from the closeout list |
| `porkbun_account_auto_topup` | Auto top-up of account credit |

Resources with an `import.sh` under `examples/resources/` can be imported;
see each page in `docs/resources/` for the id format.

Some resources only stop managing a setting when destroyed, because the
API has nothing to undo: nameservers, auto-renew, contacts, hosting settings
the Link in Bio page and link order, email passwords, Cloudflare proxy and
zone settings, and auto top-up are left as they are. Registrations,
renewals, closeouts and mailboxes are only forgotten (there is no refund or
delete); hosting plans and transfers are cancelled only with
`cancel_on_destroy = true`.

## Purchases

Nothing is bought unless the provider has `allow_purchases = true` (or
`PORKBUN_ALLOW_PURCHASES=true`); without it, a plan that would create a
paid resource fails. Each paid resource also needs `cost_cents`, the exact
price (from `porkbun_pricing`, `porkbun_domain_availability` or
`porkbun_hosting_plans`). The provider runs Porkbun's dry run first, so a
wrong price or missing funds stop it before any charge, and sends an
`Idempotency-Key` so a retried request cannot buy twice. Purchases are
paid from account credit.

## Data sources

`porkbun_ping`, `porkbun_domain`, `porkbun_domains`, `porkbun_dns_records`,
`porkbun_nameservers`, `porkbun_glue_records`, `porkbun_url_forwards`,
`porkbun_dnssec_records`, `porkbun_ssl_bundle`, `porkbun_pricing`,
`porkbun_domain_availability`, `porkbun_domain_contacts`,
`porkbun_email_forwards`, `porkbun_mailboxes`, `porkbun_account_balance`,
`porkbun_webhook_event_types`, `porkbun_webhooks`, `porkbun_hosting`,
`porkbun_linkinbio_page`, `porkbun_transfer`, `porkbun_cloudflare_records`,
`porkbun_hosting_plans`, `porkbun_hosting_backups`,
`porkbun_registration_requirements`, `porkbun_auto_topup`,
`porkbun_site_shares`.

`porkbun_api_request` calls any other **read-only** endpoint and returns the
raw JSON, e.g. `dns/history/{domain}`, `dns/scan/{domain}`, `hosting/plans`,
`account/invoices`, `domain/listTransfers`,
`closeout/get/{domain}`. It refuses endpoints that change anything.

## Not covered

One-off actions with no lasting object to manage are left to the Porkbun UI
or API: account top-ups and payments, DNS zone restore, publishing or
resetting staging, restoring backups, WordPress requests and media uploads,
and Cloudflare connect/disconnect. Porkbun has not published the answer
format of its Cloudflare endpoints, so the Cloudflare resources read it
loosely and have only been tested against the fake API.

## Developing

Requires Go (see `go.mod`) and Terraform or OpenTofu.

```shell
go build ./...
go test ./...      # runs real Terraform against an in-memory fake Porkbun API
```

The tests in `internal/provider` start a fake API (`fake_test.go`) that
answers in Porkbun's own shapes and quirks, then apply, re-plan (the plan
must be empty), import and destroy every resource. To run them with
OpenTofu: `TF_ACC_PROVIDER_NAMESPACE=abtme TF_ACC_TERRAFORM_PATH=$(which tofu) go test ./...`.

Docs in `docs/` are generated from the schema and `examples/`:

```shell
go run github.com/hashicorp/terraform-plugin-docs/cmd/tfplugindocs@latest generate --provider-name porkbun
```

### Releasing

Pushing a `v*` tag runs `.github/workflows/release.yml`: GoReleaser builds
and GPG-signs the release, and the Terraform Registry picks it up.

## License

See [LICENSE](LICENSE).
