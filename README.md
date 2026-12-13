# Terraform Provider for Porkbun

A [Terraform](https://www.terraform.io) / [OpenTofu](https://opentofu.org)
provider for the [Porkbun API v3](https://porkbun.com/api/json/v3/documentation):
DNS, nameservers, glue, DNSSEC, URL and email forwarding, WHOIS contacts,
auto-renew, webhooks, Link in Bio pages and hosting.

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
  needs `purchase` too).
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

Every resource except `porkbun_hosting_wp_credentials` can be imported; see
each page in `docs/resources/` for the id format.

Some resources only stop managing a setting when destroyed, because the
API has nothing to undo: nameservers, auto-renew, contacts, hosting settings
and the Link in Bio page are left as they are.

## Data sources

`porkbun_ping`, `porkbun_domain`, `porkbun_domains`, `porkbun_dns_records`,
`porkbun_nameservers`, `porkbun_glue_records`, `porkbun_url_forwards`,
`porkbun_dnssec_records`, `porkbun_ssl_bundle`, `porkbun_pricing`,
`porkbun_domain_availability`, `porkbun_domain_contacts`,
`porkbun_email_forwards`, `porkbun_mailboxes`, `porkbun_account_balance`,
`porkbun_webhook_event_types`, `porkbun_webhooks`, `porkbun_hosting`,
`porkbun_linkinbio_page`, `porkbun_transfer`.

`porkbun_api_request` calls any other **read-only** endpoint and returns the
raw JSON, e.g. `dns/history/{domain}`, `dns/scan/{domain}`, `hosting/plans`,
`account/invoices`, `domain/listTransfers`,
`domain/getRegistrationRequirements/{tld}`. It refuses endpoints that change
anything.

## Not covered

On purpose, nothing in this provider spends money or runs one-off actions:
registering, renewing or transferring domains, buying mailboxes or hosting,
top-ups and payments, DNS zone restore, hosting backups and staging, API key
sharing, and Porkbun's Cloudflare and agent-registry (ANS) features.

## Developing

Requires Go (see `go.mod`) and Terraform or OpenTofu.

```shell
go build ./...
go test ./...      # runs real Terraform against an in-memory fake Porkbun API
```

The tests in `internal/provider` start a fake API (`fake_test.go`) that
answers in Porkbun's own shapes and quirks, then apply, re-plan (the plan
must be empty), import and destroy every resource. Use
`TF_ACC_TERRAFORM_PATH=$(which tofu)` to run them with OpenTofu.

Docs in `docs/` are generated from the schema and `examples/`:

```shell
go run github.com/hashicorp/terraform-plugin-docs/cmd/tfplugindocs@latest generate --provider-name porkbun
```

### Releasing

Pushing a `v*` tag runs `.github/workflows/release.yml`: GoReleaser builds
and GPG-signs the release, and the Terraform Registry picks it up.

## License

See [LICENSE](LICENSE).
