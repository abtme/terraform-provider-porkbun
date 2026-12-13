package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/abtme/terraform-provider-porkbun/internal/client"
)

// simpleDS wires a data source from its type name, schema and read function,
// which keeps the many small data sources below short.
type simpleDS[M any] struct {
	baseResource
	name   string
	schema schema.Schema
	read   func(ctx context.Context, c *client.Client, m *M, diags *diagsT)
}

func (d *simpleDS[M]) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + d.name
}

func (d *simpleDS[M]) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = d.schema
}

func (d *simpleDS[M]) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *simpleDS[M]) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m M
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	d.read(ctx, d.client, &m, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func computedStr(desc string) schema.StringAttribute {
	return schema.StringAttribute{Computed: true, Description: desc}
}
func computedBool(desc string) schema.BoolAttribute {
	return schema.BoolAttribute{Computed: true, Description: desc}
}
func computedInt(desc string) schema.Int64Attribute {
	return schema.Int64Attribute{Computed: true, Description: desc}
}
func computedStrList(desc string) schema.ListAttribute {
	return schema.ListAttribute{Computed: true, ElementType: types.StringType, Description: desc}
}
func requiredDomain() schema.StringAttribute {
	return schema.StringAttribute{Required: true, Description: "The domain, e.g. \"example.com\"."}
}

// ---------------------------------------------------------------------------
// porkbun_ping
// ---------------------------------------------------------------------------

type pingModel struct {
	ID               types.String `tfsdk:"id"`
	YourIP           types.String `tfsdk:"your_ip"`
	CredentialsValid types.Bool   `tfsdk:"credentials_valid"`
	Account          types.String `tfsdk:"account"`
	Scopes           types.List   `tfsdk:"scopes"`
	Domains          types.List   `tfsdk:"domains"`
}

// NewPingDataSource returns porkbun_ping.
func NewPingDataSource() datasource.DataSource {
	return &simpleDS[pingModel]{
		name: "ping",
		schema: schema.Schema{
			Description: "Checks the API key and shows the IP address Porkbun sees (what to put in a key's IP allowlist).",
			Attributes: map[string]schema.Attribute{
				"id":                computedStr("Same as your_ip."),
				"your_ip":           computedStr("Caller IP address as Porkbun sees it."),
				"credentials_valid": computedBool("Whether the key pair is valid."),
				"account":           computedStr("Account the key belongs to."),
				"scopes":            computedStrList("Scopes granted to the key."),
				"domains":           computedStrList("Domains the key is limited to, if any."),
			},
		},
		read: func(_ context.Context, c *client.Client, m *pingModel, diags *diagsT) {
			p, err := c.Ping()
			if err != nil {
				diags.AddError("Ping failed", err.Error())
				return
			}
			m.ID = types.StringValue(p.YourIP)
			m.YourIP = types.StringValue(p.YourIP)
			m.CredentialsValid = types.BoolValue(bool(p.CredentialsValid))
			m.Account = types.StringValue(p.Account)
			m.Scopes = stringsToList(p.Scopes)
			m.Domains = stringsToList(p.Domains)
		},
	}
}

// ---------------------------------------------------------------------------
// porkbun_domain / porkbun_domains
// ---------------------------------------------------------------------------

type domainInfo struct {
	Domain       types.String `tfsdk:"domain"`
	Status       types.String `tfsdk:"status"`
	TLD          types.String `tfsdk:"tld"`
	CreateDate   types.String `tfsdk:"create_date"`
	ExpireDate   types.String `tfsdk:"expire_date"`
	SecurityLock types.Bool   `tfsdk:"security_lock"`
	WhoisPrivacy types.Bool   `tfsdk:"whois_privacy"`
	AutoRenew    types.Bool   `tfsdk:"auto_renew"`
	APIAccess    types.Bool   `tfsdk:"api_access"`
	NotLocal     types.Bool   `tfsdk:"not_local"`
	Labels       types.List   `tfsdk:"labels"`
}

func domainInfoAttrs() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"domain":        computedStr("Domain name."),
		"status":        computedStr("Status, e.g. ACTIVE."),
		"tld":           computedStr("Top-level domain."),
		"create_date":   computedStr("Registration date (UTC)."),
		"expire_date":   computedStr("Expiry date (UTC)."),
		"security_lock": computedBool("Transfer lock on."),
		"whois_privacy": computedBool("WHOIS privacy on."),
		"auto_renew":    computedBool("Auto-renew on."),
		"api_access":    computedBool("API access turned on for the domain."),
		"not_local":     computedBool("Domain is not registered at Porkbun (DNS only)."),
		"labels":        computedStrList("Labels (titles) on the domain."),
	}
}

func toDomainInfo(d client.Domain) domainInfo {
	var labels []string
	for _, l := range d.Labels {
		labels = append(labels, l.Title)
	}
	return domainInfo{
		Domain: types.StringValue(d.Domain), Status: types.StringValue(d.Status), TLD: types.StringValue(d.TLD),
		CreateDate: types.StringValue(d.CreateDate), ExpireDate: types.StringValue(d.ExpireDate),
		SecurityLock: types.BoolValue(bool(d.SecurityLock)), WhoisPrivacy: types.BoolValue(bool(d.WhoisPrivacy)),
		AutoRenew: types.BoolValue(bool(d.AutoRenew)), APIAccess: types.BoolValue(bool(d.APIAccess)),
		NotLocal: types.BoolValue(bool(d.NotLocal)), Labels: stringsToList(labels),
	}
}

type domainDSModel struct {
	ID     types.String `tfsdk:"id"`
	Name   types.String `tfsdk:"name"`
	Domain *domainInfo  `tfsdk:"info"`
}

// NewDomainDataSource returns porkbun_domain.
func NewDomainDataSource() datasource.DataSource {
	return &simpleDS[domainDSModel]{
		name: "domain",
		schema: schema.Schema{
			Description: "One domain in the account.",
			Attributes: map[string]schema.Attribute{
				"id":   computedStr("The domain."),
				"name": schema.StringAttribute{Required: true, Description: "The domain, e.g. \"example.com\"."},
				"info": schema.SingleNestedAttribute{Computed: true, Attributes: domainInfoAttrs(), Description: "Domain details."},
			},
		},
		read: func(_ context.Context, c *client.Client, m *domainDSModel, diags *diagsT) {
			d, err := c.GetDomain(m.Name.ValueString())
			if err != nil {
				diags.AddError("Failed to read domain", err.Error())
				return
			}
			info := toDomainInfo(*d)
			m.ID = m.Name
			m.Domain = &info
		},
	}
}

type domainsDSModel struct {
	ID                 types.String `tfsdk:"id"`
	NameContains       types.String `tfsdk:"name_contains"`
	TLDs               types.List   `tfsdk:"tlds"`
	ExpiringWithinDays types.Int64  `tfsdk:"expiring_within_days"`
	AutoRenew          types.Bool   `tfsdk:"auto_renew"`
	APIAccess          types.Bool   `tfsdk:"api_access"`
	Domains            []domainInfo `tfsdk:"domains"`
	Names              types.List   `tfsdk:"names"`
}

// NewDomainsDataSource returns porkbun_domains.
func NewDomainsDataSource() datasource.DataSource {
	return &simpleDS[domainsDSModel]{
		name: "domains",
		schema: schema.Schema{
			Description: "Every domain in the account, optionally filtered.",
			Attributes: map[string]schema.Attribute{
				"id":                   computedStr("Always \"domains\"."),
				"name_contains":        schema.StringAttribute{Optional: true, Description: "Only names containing this text."},
				"tlds":                 schema.ListAttribute{Optional: true, ElementType: types.StringType, Description: "Only these TLDs, e.g. [\"com\", \"uk\"]."},
				"expiring_within_days": schema.Int64Attribute{Optional: true, Description: "Only domains expiring within this many days."},
				"auto_renew":           schema.BoolAttribute{Optional: true, Description: "Only domains with auto-renew on (true) or off (false)."},
				"api_access":           schema.BoolAttribute{Optional: true, Description: "Only domains with API access on (true) or off (false)."},
				"domains":              schema.ListNestedAttribute{Computed: true, NestedObject: schema.NestedAttributeObject{Attributes: domainInfoAttrs()}, Description: "Matching domains."},
				"names":                computedStrList("Names of the matching domains."),
			},
		},
		read: func(ctx context.Context, c *client.Client, m *domainsDSModel, diags *diagsT) {
			f := client.ListDomainsFilter{}
			if known(m.NameContains) {
				f["nameContains"] = m.NameContains.ValueString()
			}
			if t := listToStrings(ctx, m.TLDs, diags); len(t) > 0 {
				f["tlds"] = t
			}
			if known(m.ExpiringWithinDays) {
				f["expiringWithinDays"] = m.ExpiringWithinDays.ValueInt64()
			}
			if known(m.AutoRenew) {
				f["autoRenew"] = map[bool]string{true: "yes", false: "no"}[m.AutoRenew.ValueBool()]
			}
			if known(m.APIAccess) {
				f["apiAccess"] = map[bool]string{true: "yes", false: "no"}[m.APIAccess.ValueBool()]
			}
			all, err := c.ListDomains(f)
			if err != nil {
				diags.AddError("Failed to list domains", err.Error())
				return
			}
			m.ID = types.StringValue("domains")
			m.Domains = []domainInfo{}
			var names []string
			for _, d := range all {
				m.Domains = append(m.Domains, toDomainInfo(d))
				names = append(names, d.Domain)
			}
			m.Names = stringsToList(names)
		},
	}
}

// ---------------------------------------------------------------------------
// porkbun_dns_records
// ---------------------------------------------------------------------------

type dnsRecordInfo struct {
	ID      types.String `tfsdk:"id"`
	Name    types.String `tfsdk:"name"`
	FQDN    types.String `tfsdk:"fqdn"`
	Type    types.String `tfsdk:"type"`
	Content types.String `tfsdk:"content"`
	TTL     types.Int64  `tfsdk:"ttl"`
	Prio    types.Int64  `tfsdk:"prio"`
	Notes   types.String `tfsdk:"notes"`
}

type dnsRecordsDSModel struct {
	ID      types.String    `tfsdk:"id"`
	Domain  types.String    `tfsdk:"domain"`
	Type    types.String    `tfsdk:"type"`
	Name    types.String    `tfsdk:"name"`
	Records []dnsRecordInfo `tfsdk:"records"`
}

// NewDNSRecordsDataSource returns porkbun_dns_records.
func NewDNSRecordsDataSource() datasource.DataSource {
	return &simpleDS[dnsRecordsDSModel]{
		name: "dns_records",
		schema: schema.Schema{
			Description: "DNS records in a domain's Porkbun zone, optionally filtered by type and name.",
			Attributes: map[string]schema.Attribute{
				"id":     computedStr("The domain."),
				"domain": requiredDomain(),
				"type":   schema.StringAttribute{Optional: true, Description: "Only this record type."},
				"name":   schema.StringAttribute{Optional: true, Description: "Only this subdomain (\"\" for the apex). Needs type."},
				"records": schema.ListNestedAttribute{Computed: true, Description: "Matching records.", NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id": computedStr("Record id."), "name": computedStr("Subdomain (\"\" for the apex)."), "fqdn": computedStr("Full name."),
					"type": computedStr("Type."), "content": computedStr("Content."), "ttl": computedInt("TTL."),
					"prio": computedInt("Priority."), "notes": computedStr("Notes."),
				}}},
			},
		},
		read: func(_ context.Context, c *client.Client, m *dnsRecordsDSModel, diags *diagsT) {
			d := m.Domain.ValueString()
			var recs []client.DNSRecord
			var err error
			if known(m.Type) && known(m.Name) {
				recs, err = c.ListDNSRecordsByNameType(d, strings.ToUpper(m.Type.ValueString()), m.Name.ValueString())
			} else {
				recs, err = c.ListDNSRecords(d)
			}
			if err != nil {
				diags.AddError("Failed to read DNS records", err.Error())
				return
			}
			m.ID = m.Domain
			m.Records = []dnsRecordInfo{}
			for _, r := range recs {
				if known(m.Type) && !strings.EqualFold(r.Type, m.Type.ValueString()) {
					continue
				}
				sub := client.Subdomain(r.Name, d)
				if known(m.Name) && !strings.EqualFold(sub, m.Name.ValueString()) {
					continue
				}
				m.Records = append(m.Records, dnsRecordInfo{
					ID: types.StringValue(string(r.ID)), Name: types.StringValue(sub), FQDN: types.StringValue(r.Name),
					Type: types.StringValue(r.Type), Content: types.StringValue(r.Content), TTL: types.Int64Value(r.TTL.Int64()),
					Prio: types.Int64Value(r.Prio.Int64()), Notes: types.StringValue(string(r.Notes)),
				})
			}
		},
	}
}

// ---------------------------------------------------------------------------
// porkbun_nameservers, porkbun_glue_records, porkbun_url_forwards,
// porkbun_dnssec_records
// ---------------------------------------------------------------------------

type nameserversDSModel struct {
	ID          types.String `tfsdk:"id"`
	Domain      types.String `tfsdk:"domain"`
	Nameservers types.List   `tfsdk:"nameservers"`
}

// NewNameserversDataSource returns porkbun_nameservers.
func NewNameserversDataSource() datasource.DataSource {
	return &simpleDS[nameserversDSModel]{
		name: "nameservers",
		schema: schema.Schema{
			Description: "The nameservers of a domain at the registry.",
			Attributes: map[string]schema.Attribute{
				"id": computedStr("The domain."), "domain": requiredDomain(), "nameservers": computedStrList("Nameservers."),
			},
		},
		read: func(_ context.Context, c *client.Client, m *nameserversDSModel, diags *diagsT) {
			ns, err := c.GetNameservers(m.Domain.ValueString())
			if err != nil {
				diags.AddError("Failed to read nameservers", err.Error())
				return
			}
			m.ID = m.Domain
			m.Nameservers = stringsToList(ns)
		},
	}
}

type glueInfo struct {
	Host types.String `tfsdk:"host"`
	V4   types.List   `tfsdk:"v4"`
	V6   types.List   `tfsdk:"v6"`
}

type glueDSModel struct {
	ID     types.String `tfsdk:"id"`
	Domain types.String `tfsdk:"domain"`
	Glue   []glueInfo   `tfsdk:"glue"`
}

// NewGlueRecordsDataSource returns porkbun_glue_records.
func NewGlueRecordsDataSource() datasource.DataSource {
	return &simpleDS[glueDSModel]{
		name: "glue_records",
		schema: schema.Schema{
			Description: "Glue records (registry host objects) under a domain.",
			Attributes: map[string]schema.Attribute{
				"id": computedStr("The domain."), "domain": requiredDomain(),
				"glue": schema.ListNestedAttribute{Computed: true, Description: "Glue hosts.", NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"host": computedStr("Host name."), "v4": computedStrList("IPv4 addresses."), "v6": computedStrList("IPv6 addresses."),
				}}},
			},
		},
		read: func(_ context.Context, c *client.Client, m *glueDSModel, diags *diagsT) {
			g, err := c.ListGlue(m.Domain.ValueString())
			if err != nil {
				diags.AddError("Failed to read glue records", err.Error())
				return
			}
			m.ID = m.Domain
			m.Glue = []glueInfo{}
			for _, x := range g {
				m.Glue = append(m.Glue, glueInfo{Host: types.StringValue(x.Host), V4: stringsToList(x.V4), V6: stringsToList(x.V6)})
			}
		},
	}
}

type urlForwardInfo struct {
	ID           types.String `tfsdk:"id"`
	Subdomain    types.String `tfsdk:"subdomain"`
	Location     types.String `tfsdk:"location"`
	Type         types.String `tfsdk:"type"`
	RedirectType types.String `tfsdk:"redirect_type"`
	IncludePath  types.Bool   `tfsdk:"include_path"`
	Wildcard     types.Bool   `tfsdk:"wildcard"`
}

type urlForwardsDSModel struct {
	ID       types.String     `tfsdk:"id"`
	Domain   types.String     `tfsdk:"domain"`
	Forwards []urlForwardInfo `tfsdk:"forwards"`
}

// NewURLForwardsDataSource returns porkbun_url_forwards.
func NewURLForwardsDataSource() datasource.DataSource {
	return &simpleDS[urlForwardsDSModel]{
		name: "url_forwards",
		schema: schema.Schema{
			Description: "URL forwards on a domain.",
			Attributes: map[string]schema.Attribute{
				"id": computedStr("The domain."), "domain": requiredDomain(),
				"forwards": schema.ListNestedAttribute{Computed: true, Description: "Forwards.", NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id": computedStr("Forward id."), "subdomain": computedStr("Subdomain."), "location": computedStr("Destination."),
					"type": computedStr("temporary, permanent or masked."), "redirect_type": computedStr("301, 302, 307 or masked."),
					"include_path": computedBool("Path appended."), "wildcard": computedBool("Wildcard."),
				}}},
			},
		},
		read: func(_ context.Context, c *client.Client, m *urlForwardsDSModel, diags *diagsT) {
			all, err := c.ListURLForwards(m.Domain.ValueString())
			if err != nil {
				diags.AddError("Failed to read URL forwards", err.Error())
				return
			}
			m.ID = m.Domain
			m.Forwards = []urlForwardInfo{}
			for _, f := range all {
				m.Forwards = append(m.Forwards, urlForwardInfo{
					ID: types.StringValue(string(f.ID)), Subdomain: types.StringValue(f.Subdomain), Location: types.StringValue(f.Location),
					Type: types.StringValue(f.Type), RedirectType: types.StringValue(string(f.RedirectType)),
					IncludePath: types.BoolValue(bool(f.IncludePath)), Wildcard: types.BoolValue(bool(f.Wildcard)),
				})
			}
		},
	}
}

type dnssecInfo struct {
	KeyTag     types.String `tfsdk:"key_tag"`
	Alg        types.String `tfsdk:"alg"`
	DigestType types.String `tfsdk:"digest_type"`
	Digest     types.String `tfsdk:"digest"`
}

type dnssecDSModel struct {
	ID      types.String `tfsdk:"id"`
	Domain  types.String `tfsdk:"domain"`
	Records []dnssecInfo `tfsdk:"records"`
}

// NewDNSSECRecordsDataSource returns porkbun_dnssec_records.
func NewDNSSECRecordsDataSource() datasource.DataSource {
	return &simpleDS[dnssecDSModel]{
		name: "dnssec_records",
		schema: schema.Schema{
			Description: "DNSSEC DS records held at the registry for a domain.",
			Attributes: map[string]schema.Attribute{
				"id": computedStr("The domain."), "domain": requiredDomain(),
				"records": schema.ListNestedAttribute{Computed: true, Description: "DS records.", NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"key_tag": computedStr("Key tag."), "alg": computedStr("Algorithm."), "digest_type": computedStr("Digest type."), "digest": computedStr("Digest."),
				}}},
			},
		},
		read: func(_ context.Context, c *client.Client, m *dnssecDSModel, diags *diagsT) {
			recs, err := c.ListDNSSECRecords(m.Domain.ValueString())
			if err != nil {
				diags.AddError("Failed to read DNSSEC records", err.Error())
				return
			}
			keys := make([]string, 0, len(recs))
			for k := range recs {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			m.ID = m.Domain
			m.Records = []dnssecInfo{}
			for _, k := range keys {
				r := recs[k]
				m.Records = append(m.Records, dnssecInfo{
					KeyTag: types.StringValue(string(r.KeyTag)), Alg: types.StringValue(string(r.Alg)),
					DigestType: types.StringValue(string(r.DigestType)), Digest: types.StringValue(r.Digest),
				})
			}
		},
	}
}

// ---------------------------------------------------------------------------
// porkbun_ssl_bundle
// ---------------------------------------------------------------------------

type sslDSModel struct {
	ID               types.String `tfsdk:"id"`
	Domain           types.String `tfsdk:"domain"`
	CertificateChain types.String `tfsdk:"certificate_chain"`
	PrivateKey       types.String `tfsdk:"private_key"`
	PublicKey        types.String `tfsdk:"public_key"`
}

// NewSSLBundleDataSource returns porkbun_ssl_bundle.
func NewSSLBundleDataSource() datasource.DataSource {
	return &simpleDS[sslDSModel]{
		name: "ssl_bundle",
		schema: schema.Schema{
			Description: "The free certificate Porkbun issues for a domain using its nameservers. The private key ends up in Terraform state.",
			Attributes: map[string]schema.Attribute{
				"id": computedStr("The domain."), "domain": requiredDomain(),
				"certificate_chain": computedStr("PEM certificate chain."),
				"private_key":       schema.StringAttribute{Computed: true, Sensitive: true, Description: "PEM private key."},
				"public_key":        computedStr("PEM public key."),
			},
		},
		read: func(_ context.Context, c *client.Client, m *sslDSModel, diags *diagsT) {
			b, err := c.GetSSLBundle(m.Domain.ValueString())
			if err != nil {
				diags.AddError("Failed to retrieve SSL bundle", err.Error())
				return
			}
			m.ID = m.Domain
			m.CertificateChain = types.StringValue(b.CertificateChain)
			m.PrivateKey = types.StringValue(b.PrivateKey)
			m.PublicKey = types.StringValue(b.PublicKey)
		},
	}
}

// ---------------------------------------------------------------------------
// porkbun_pricing, porkbun_domain_availability
// ---------------------------------------------------------------------------

type priceInfo struct {
	TLD          types.String `tfsdk:"tld"`
	Registration types.String `tfsdk:"registration"`
	Renewal      types.String `tfsdk:"renewal"`
	Transfer     types.String `tfsdk:"transfer"`
}

type pricingDSModel struct {
	ID     types.String `tfsdk:"id"`
	TLDs   types.List   `tfsdk:"tlds"`
	Prices []priceInfo  `tfsdk:"prices"`
}

// NewPricingDataSource returns porkbun_pricing.
func NewPricingDataSource() datasource.DataSource {
	return &simpleDS[pricingDSModel]{
		name: "pricing",
		schema: schema.Schema{
			Description: "Porkbun's default prices (USD) for registration, renewal and transfer.",
			Attributes: map[string]schema.Attribute{
				"id":   computedStr("Always \"pricing\"."),
				"tlds": schema.ListAttribute{Optional: true, ElementType: types.StringType, Description: "TLDs to price; every TLD when unset."},
				"prices": schema.ListNestedAttribute{Computed: true, Description: "Prices, sorted by TLD.", NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"tld": computedStr("TLD."), "registration": computedStr("Registration price."),
					"renewal": computedStr("Renewal price."), "transfer": computedStr("Transfer price."),
				}}},
			},
		},
		read: func(ctx context.Context, c *client.Client, m *pricingDSModel, diags *diagsT) {
			p, err := c.GetPricing(listToStrings(ctx, m.TLDs, diags))
			if err != nil {
				diags.AddError("Failed to read pricing", err.Error())
				return
			}
			keys := make([]string, 0, len(p))
			for k := range p {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			m.ID = types.StringValue("pricing")
			m.Prices = []priceInfo{}
			for _, k := range keys {
				m.Prices = append(m.Prices, priceInfo{
					TLD: types.StringValue(k), Registration: types.StringValue(string(p[k].Registration)),
					Renewal: types.StringValue(string(p[k].Renewal)), Transfer: types.StringValue(string(p[k].Transfer)),
				})
			}
		},
	}
}

type availDSModel struct {
	ID             types.String `tfsdk:"id"`
	Domain         types.String `tfsdk:"domain"`
	Available      types.Bool   `tfsdk:"available"`
	Premium        types.Bool   `tfsdk:"premium"`
	Price          types.String `tfsdk:"price"`
	RegularPrice   types.String `tfsdk:"regular_price"`
	FirstYearPromo types.Bool   `tfsdk:"first_year_promo"`
	RenewalPrice   types.String `tfsdk:"renewal_price"`
	TransferPrice  types.String `tfsdk:"transfer_price"`
	MinDuration    types.Int64  `tfsdk:"min_duration"`
	InYourAccount  types.Bool   `tfsdk:"in_your_account"`
}

// NewDomainAvailabilityDataSource returns porkbun_domain_availability.
func NewDomainAvailabilityDataSource() datasource.DataSource {
	return &simpleDS[availDSModel]{
		name: "domain_availability",
		schema: schema.Schema{
			Description: "Whether a domain can be registered, and its price. Rate limited by Porkbun (10 checks per 10 seconds).",
			Attributes: map[string]schema.Attribute{
				"id": computedStr("The domain."), "domain": requiredDomain(),
				"available": computedBool("Can be registered."), "premium": computedBool("Premium name."),
				"price": computedStr("First-year price (USD)."), "regular_price": computedStr("Regular price (USD)."),
				"first_year_promo": computedBool("Price is a first-year promotion."),
				"renewal_price":    computedStr("Renewal price (USD)."), "transfer_price": computedStr("Transfer price (USD)."),
				"min_duration": computedInt("Minimum registration years."), "in_your_account": computedBool("Already in your account."),
			},
		},
		read: func(_ context.Context, c *client.Client, m *availDSModel, diags *diagsT) {
			a, err := c.CheckDomain(m.Domain.ValueString())
			if err != nil {
				diags.AddError("Failed to check domain", err.Error())
				return
			}
			m.ID = m.Domain
			m.Available = types.BoolValue(bool(a.Avail))
			m.Premium = types.BoolValue(bool(a.Premium))
			m.Price = types.StringValue(string(a.Price))
			m.RegularPrice = types.StringValue(string(a.RegularPrice))
			m.FirstYearPromo = types.BoolValue(bool(a.FirstYearPromo))
			m.RenewalPrice = types.StringValue(string(a.Additional.Renewal.Price))
			m.TransferPrice = types.StringValue(string(a.Additional.Transfer.Price))
			m.MinDuration = types.Int64Value(a.MinDuration.Int64())
			m.InYourAccount = types.BoolValue(bool(a.InYourAccount))
		},
	}
}

// ---------------------------------------------------------------------------
// porkbun_domain_contacts
// ---------------------------------------------------------------------------

type contactsDSModel struct {
	ID         types.String  `tfsdk:"id"`
	Domain     types.String  `tfsdk:"domain"`
	Registrant *contactModel `tfsdk:"registrant"`
	Admin      *contactModel `tfsdk:"admin"`
	Tech       *contactModel `tfsdk:"tech"`
	Billing    *contactModel `tfsdk:"billing"`
}

func contactDSAttrs(desc string) schema.SingleNestedAttribute {
	attrs := map[string]schema.Attribute{}
	for _, n := range contactFieldNames() {
		attrs[n] = computedStr("")
	}
	return schema.SingleNestedAttribute{Computed: true, Description: desc, Attributes: attrs}
}

// NewDomainContactsDataSource returns porkbun_domain_contacts.
func NewDomainContactsDataSource() datasource.DataSource {
	return &simpleDS[contactsDSModel]{
		name: "domain_contacts",
		schema: schema.Schema{
			Description: "The WHOIS contacts of a domain.",
			Attributes: map[string]schema.Attribute{
				"id": computedStr("The domain."), "domain": requiredDomain(),
				"registrant": contactDSAttrs("Registrant."), "admin": contactDSAttrs("Admin."),
				"tech": contactDSAttrs("Tech."), "billing": contactDSAttrs("Billing."),
			},
		},
		read: func(_ context.Context, c *client.Client, m *contactsDSModel, diags *diagsT) {
			ct, err := c.GetContacts(m.Domain.ValueString())
			if err != nil {
				diags.AddError("Failed to read contacts", err.Error())
				return
			}
			m.ID = m.Domain
			m.Registrant = contactFromAPI(nil, ct.Registrant)
			m.Admin = contactFromAPI(nil, ct.Admin)
			m.Tech = contactFromAPI(nil, ct.Tech)
			m.Billing = contactFromAPI(nil, ct.Billing)
		},
	}
}

// ---------------------------------------------------------------------------
// porkbun_email_forwards, porkbun_mailboxes
// ---------------------------------------------------------------------------

type emailForwardInfo struct {
	Address   types.String `tfsdk:"address"`
	ForwardTo types.String `tfsdk:"forward_to"`
	Created   types.String `tfsdk:"created"`
}

type emailForwardsDSModel struct {
	ID       types.String       `tfsdk:"id"`
	Domain   types.String       `tfsdk:"domain"`
	Forwards []emailForwardInfo `tfsdk:"forwards"`
}

// NewEmailForwardsDataSource returns porkbun_email_forwards.
func NewEmailForwardsDataSource() datasource.DataSource {
	return &simpleDS[emailForwardsDSModel]{
		name: "email_forwards",
		schema: schema.Schema{
			Description: "Email forwards on a domain.",
			Attributes: map[string]schema.Attribute{
				"id": computedStr("The domain."), "domain": requiredDomain(),
				"forwards": schema.ListNestedAttribute{Computed: true, Description: "Forwards.", NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"address": computedStr("Forwarded address."), "forward_to": computedStr("Destination."), "created": computedStr("Created."),
				}}},
			},
		},
		read: func(_ context.Context, c *client.Client, m *emailForwardsDSModel, diags *diagsT) {
			all, err := c.ListEmailForwards(m.Domain.ValueString())
			if err != nil {
				diags.AddError("Failed to read email forwards", err.Error())
				return
			}
			m.ID = m.Domain
			m.Forwards = []emailForwardInfo{}
			for _, f := range all {
				m.Forwards = append(m.Forwards, emailForwardInfo{
					Address: types.StringValue(f.Address), ForwardTo: types.StringValue(f.ForwardTo), Created: types.StringValue(f.Created),
				})
			}
		},
	}
}

type mailboxInfo struct {
	ID         types.String `tfsdk:"id"`
	Address    types.String `tfsdk:"address"`
	Status     types.String `tfsdk:"status"`
	Trial      types.Bool   `tfsdk:"trial"`
	Expires    types.String `tfsdk:"expires"`
	Quota      types.String `tfsdk:"quota"`
	AutoRenews types.Bool   `tfsdk:"auto_renews"`
}

type mailboxesDSModel struct {
	ID        types.String  `tfsdk:"id"`
	Domain    types.String  `tfsdk:"domain"`
	Mailboxes []mailboxInfo `tfsdk:"mailboxes"`
}

// NewMailboxesDataSource returns porkbun_mailboxes.
func NewMailboxesDataSource() datasource.DataSource {
	return &simpleDS[mailboxesDSModel]{
		name: "mailboxes",
		schema: schema.Schema{
			Description: "Hosted email mailboxes on a domain.",
			Attributes: map[string]schema.Attribute{
				"id": computedStr("The domain."), "domain": requiredDomain(),
				"mailboxes": schema.ListNestedAttribute{Computed: true, Description: "Mailboxes.", NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id": computedStr("Mailbox id."), "address": computedStr("Address."), "status": computedStr("Status."),
					"trial": computedBool("On a trial."), "expires": computedStr("Expiry date."), "quota": computedStr("Quota."),
					"auto_renews": computedBool("Renews automatically."),
				}}},
			},
		},
		read: func(_ context.Context, c *client.Client, m *mailboxesDSModel, diags *diagsT) {
			all, err := c.ListMailboxes(m.Domain.ValueString())
			if err != nil {
				diags.AddError("Failed to read mailboxes", err.Error())
				return
			}
			m.ID = m.Domain
			m.Mailboxes = []mailboxInfo{}
			for _, x := range all {
				m.Mailboxes = append(m.Mailboxes, mailboxInfo{
					ID: types.StringValue(string(x.ID)), Address: types.StringValue(x.Address), Status: types.StringValue(x.Status),
					Trial: types.BoolValue(bool(x.Trial)), Expires: types.StringValue(x.Expires), Quota: types.StringValue(x.Quota),
					AutoRenews: types.BoolValue(bool(x.AutoRenews)),
				})
			}
		},
	}
}

// ---------------------------------------------------------------------------
// porkbun_account_balance, porkbun_webhook_event_types, porkbun_webhooks
// ---------------------------------------------------------------------------

type balanceDSModel struct {
	ID           types.String `tfsdk:"id"`
	BalanceCents types.Int64  `tfsdk:"balance_cents"`
	Display      types.String `tfsdk:"display"`
}

// NewAccountBalanceDataSource returns porkbun_account_balance.
func NewAccountBalanceDataSource() datasource.DataSource {
	return &simpleDS[balanceDSModel]{
		name: "account_balance",
		schema: schema.Schema{
			Description: "Account credit balance.",
			Attributes: map[string]schema.Attribute{
				"id": computedStr("Always \"balance\"."), "balance_cents": computedInt("Balance in US cents."), "display": computedStr("Formatted balance, e.g. \"$50.00\"."),
			},
		},
		read: func(_ context.Context, c *client.Client, m *balanceDSModel, diags *diagsT) {
			b, err := c.GetBalance()
			if err != nil {
				diags.AddError("Failed to read balance", err.Error())
				return
			}
			m.ID = types.StringValue("balance")
			m.BalanceCents = types.Int64Value(b.Balance.Int64())
			m.Display = types.StringValue(b.Display)
		},
	}
}

type eventTypesDSModel struct {
	ID         types.String `tfsdk:"id"`
	EventTypes types.List   `tfsdk:"event_types"`
}

// NewWebhookEventTypesDataSource returns porkbun_webhook_event_types.
func NewWebhookEventTypesDataSource() datasource.DataSource {
	return &simpleDS[eventTypesDSModel]{
		name: "webhook_event_types",
		schema: schema.Schema{
			Description: "Event types a webhook can subscribe to.",
			Attributes: map[string]schema.Attribute{
				"id": computedStr("Always \"event_types\"."), "event_types": computedStrList("Event type names."),
			},
		},
		read: func(_ context.Context, c *client.Client, m *eventTypesDSModel, diags *diagsT) {
			ev, err := c.ListWebhookEventTypes()
			if err != nil {
				diags.AddError("Failed to read webhook event types", err.Error())
				return
			}
			m.ID = types.StringValue("event_types")
			m.EventTypes = stringsToList(ev)
		},
	}
}

type webhookInfo struct {
	ID                  types.String `tfsdk:"id"`
	URL                 types.String `tfsdk:"url"`
	Events              types.List   `tfsdk:"events"`
	Status              types.String `tfsdk:"status"`
	ConsecutiveFailures types.Int64  `tfsdk:"consecutive_failures"`
	LastSuccessDate     types.String `tfsdk:"last_success_date"`
	LastFailureDate     types.String `tfsdk:"last_failure_date"`
	LastError           types.String `tfsdk:"last_error"`
}

type webhooksDSModel struct {
	ID       types.String  `tfsdk:"id"`
	Webhooks []webhookInfo `tfsdk:"webhooks"`
}

// NewWebhooksDataSource returns porkbun_webhooks.
func NewWebhooksDataSource() datasource.DataSource {
	return &simpleDS[webhooksDSModel]{
		name: "webhooks",
		schema: schema.Schema{
			Description: "Webhook endpoints on the account, with delivery health.",
			Attributes: map[string]schema.Attribute{
				"id": computedStr("Always \"webhooks\"."),
				"webhooks": schema.ListNestedAttribute{Computed: true, Description: "Endpoints.", NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id": computedStr("Endpoint id."), "url": computedStr("URL."), "events": computedStrList("Events."),
					"status": computedStr("ACTIVE or DISABLED."), "consecutive_failures": computedInt("Failed deliveries in a row."),
					"last_success_date": computedStr("Last successful delivery."), "last_failure_date": computedStr("Last failed delivery."),
					"last_error": computedStr("Last delivery error."),
				}}},
			},
		},
		read: func(_ context.Context, c *client.Client, m *webhooksDSModel, diags *diagsT) {
			all, err := c.ListWebhooks()
			if err != nil {
				diags.AddError("Failed to list webhooks", err.Error())
				return
			}
			m.ID = types.StringValue("webhooks")
			m.Webhooks = []webhookInfo{}
			for _, w := range all {
				m.Webhooks = append(m.Webhooks, webhookInfo{
					ID: types.StringValue(string(w.ID)), URL: types.StringValue(w.URL), Events: stringsToList(w.Events),
					Status: types.StringValue(w.Status), ConsecutiveFailures: types.Int64Value(w.ConsecutiveFailures.Int64()),
					LastSuccessDate: types.StringValue(w.LastSuccessDate), LastFailureDate: types.StringValue(w.LastFailureDate),
					LastError: types.StringValue(w.LastError),
				})
			}
		},
	}
}

// ---------------------------------------------------------------------------
// porkbun_hosting, porkbun_linkinbio_page, porkbun_transfer
// ---------------------------------------------------------------------------

type hostingDSModel struct {
	ID                   types.String `tfsdk:"id"`
	Domain               types.String `tfsdk:"domain"`
	Product              types.String `tfsdk:"product"`
	Status               types.String `tfsdk:"status"`
	Plan                 types.String `tfsdk:"plan"`
	Server               types.String `tfsdk:"server"`
	IsTrial              types.Bool   `tfsdk:"is_trial"`
	AutoRenew            types.Bool   `tfsdk:"auto_renew"`
	ExpireDate           types.String `tfsdk:"expire_date"`
	WPAdminURL           types.String `tfsdk:"wordpress_admin_url"`
	WPRestURL            types.String `tfsdk:"wordpress_rest_url"`
	PHPVersion           types.String `tfsdk:"php_version"`
	AvailablePHPVersions types.List   `tfsdk:"available_php_versions"`
	WordPressVersion     types.String `tfsdk:"wordpress_version"`
}

// NewHostingDataSource returns porkbun_hosting.
func NewHostingDataSource() datasource.DataSource {
	return &simpleDS[hostingDSModel]{
		name: "hosting",
		schema: schema.Schema{
			Description: "The hosting product on a domain (static, WordPress or Link in Bio).",
			Attributes: map[string]schema.Attribute{
				"id": computedStr("The domain."), "domain": requiredDomain(),
				"product": computedStr("Product."), "status": computedStr("Status."), "plan": computedStr("Plan."),
				"server": computedStr("Server."), "is_trial": computedBool("On a trial."), "auto_renew": computedBool("Auto-renew on."),
				"expire_date": computedStr("Expiry date."), "wordpress_admin_url": computedStr("WordPress admin URL."),
				"wordpress_rest_url": computedStr("WordPress REST URL."), "php_version": computedStr("PHP version."),
				"available_php_versions": computedStrList("PHP versions php_version accepts."),
				"wordpress_version":      computedStr("WordPress version setting."),
			},
		},
		read: func(_ context.Context, c *client.Client, m *hostingDSModel, diags *diagsT) {
			h, err := c.GetHosting(m.Domain.ValueString())
			if err != nil {
				diags.AddError("Failed to read hosting", err.Error())
				return
			}
			m.ID = m.Domain
			m.Product = types.StringValue(h.Product)
			m.Status = types.StringValue(h.Status)
			m.Plan = types.StringValue(h.Plan)
			m.Server = types.StringValue(h.Server)
			m.IsTrial = types.BoolValue(bool(h.IsTrial))
			m.AutoRenew = types.BoolValue(bool(h.AutoRenew))
			m.ExpireDate = types.StringValue(h.ExpireDate)
			m.WPAdminURL, m.WPRestURL = types.StringValue(""), types.StringValue("")
			m.PHPVersion, m.WordPressVersion = types.StringValue(""), types.StringValue("")
			m.AvailablePHPVersions = stringsToList(nil)
			if h.WordPress != nil {
				m.WPAdminURL = types.StringValue(h.WordPress.AdminURL)
				m.WPRestURL = types.StringValue(h.WordPress.RestURL)
				if s := h.WordPress.Site; s != nil {
					m.PHPVersion = types.StringValue(s.PHPVersion)
					m.WordPressVersion = types.StringValue(s.WordPressVersion)
					m.AvailablePHPVersions = stringsToList(s.AvailablePHPVersions)
				}
			}
		},
	}
}

type linkInfo struct {
	ID       types.String `tfsdk:"id"`
	Type     types.String `tfsdk:"type"`
	Title    types.String `tfsdk:"title"`
	URL      types.String `tfsdk:"url"`
	Enabled  types.Bool   `tfsdk:"enabled"`
	Position types.Int64  `tfsdk:"position"`
}

type linkInBioDSModel struct {
	ID     types.String `tfsdk:"id"`
	Domain types.String `tfsdk:"domain"`
	URL    types.String `tfsdk:"url"`
	Status types.String `tfsdk:"status"`
	Plan   types.String `tfsdk:"plan"`
	Title  types.String `tfsdk:"title"`
	Bio    types.String `tfsdk:"bio"`
	Links  []linkInfo   `tfsdk:"links"`
}

// NewLinkInBioPageDataSource returns porkbun_linkinbio_page.
func NewLinkInBioPageDataSource() datasource.DataSource {
	return &simpleDS[linkInBioDSModel]{
		name: "linkinbio_page",
		schema: schema.Schema{
			Description: "A domain's Link in Bio page and its links.",
			Attributes: map[string]schema.Attribute{
				"id": computedStr("The domain."), "domain": requiredDomain(), "url": computedStr("Page URL."),
				"status": computedStr("Status."), "plan": computedStr("Plan name."), "title": computedStr("Title."), "bio": computedStr("Bio."),
				"links": schema.ListNestedAttribute{Computed: true, Description: "Links in page order.", NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id": computedStr("Link id."), "type": computedStr("Type."), "title": computedStr("Title."), "url": computedStr("URL."),
					"enabled": computedBool("Shown."), "position": computedInt("Position."),
				}}},
			},
		},
		read: func(_ context.Context, c *client.Client, m *linkInBioDSModel, diags *diagsT) {
			p, err := c.GetLinkInBio(m.Domain.ValueString())
			if err != nil {
				diags.AddError("Failed to read Link in Bio page", err.Error())
				return
			}
			m.ID = m.Domain
			m.URL = types.StringValue(p.URL)
			m.Status = types.StringValue(p.Status)
			m.Plan = types.StringValue(p.Plan.Name)
			m.Title = types.StringValue(p.Profile.Title)
			m.Bio = types.StringValue(p.Profile.Bio)
			m.Links = []linkInfo{}
			for _, l := range p.Links {
				m.Links = append(m.Links, linkInfo{
					ID: types.StringValue(string(l.ID)), Type: types.StringValue(l.Type), Title: types.StringValue(l.Title),
					URL: types.StringValue(l.URL), Enabled: types.BoolValue(bool(l.Enabled)), Position: types.Int64Value(l.Position.Int64()),
				})
			}
		},
	}
}

type transferDSModel struct {
	ID                types.String `tfsdk:"id"`
	Domain            types.String `tfsdk:"domain"`
	Status            types.String `tfsdk:"status"`
	StatusDescription types.String `tfsdk:"status_description"`
	TransferDate      types.String `tfsdk:"transfer_date"`
	OrderID           types.String `tfsdk:"order_id"`
}

// NewTransferDataSource returns porkbun_transfer.
func NewTransferDataSource() datasource.DataSource {
	return &simpleDS[transferDSModel]{
		name: "transfer",
		schema: schema.Schema{
			Description: "The state of an inbound domain transfer.",
			Attributes: map[string]schema.Attribute{
				"id": computedStr("The domain."), "domain": requiredDomain(),
				"status":             computedStr("NEW, PENDINGAUTH, PENDINGSUBMIT, PENDINGTRANSFER, DONE, CANCELED or INIT."),
				"status_description": computedStr("Explanation of the status."),
				"transfer_date":      computedStr("Transfer date."), "order_id": computedStr("Order id."),
			},
		},
		read: func(_ context.Context, c *client.Client, m *transferDSModel, diags *diagsT) {
			t, err := c.GetTransfer(m.Domain.ValueString())
			if err != nil {
				diags.AddError("Failed to read transfer", err.Error())
				return
			}
			m.ID = m.Domain
			m.Status = types.StringValue(t.Status)
			m.StatusDescription = types.StringValue(t.StatusDescription)
			m.TransferDate = types.StringValue(t.TransferDate)
			m.OrderID = types.StringValue(string(t.OrderID))
		},
	}
}

// ---------------------------------------------------------------------------
// porkbun_api_request: any read-only endpoint, raw JSON
// ---------------------------------------------------------------------------

// readOnlyEndpoint matches endpoint names that only read. A data source runs
// on every plan, so anything that changes, buys or sends is refused.
var readOnlyEndpoint = regexp.MustCompile(`^(ping|ip|retrieve|retrieveByNameType|get[A-Za-z]*|list[A-Za-z]*|check[A-Za-z]*|search|scan|preflight|history|diff|plans|files|balance|invoices|invoice|apiSettings|eventTypes|deliveries|delivery|inventory|inviteStatus|certificates|verifyHost|shares|topupCryptoStatus|backups|invoicePdf|verifyManifest)$`)

// getOnlyEndpoint reads with GET but changes settings with POST.
var getOnlyEndpoint = regexp.MustCompile(`^(autoTopup|verifyArtifact)$`)

// readOnlyCall reports whether method on path p only reads.
func readOnlyCall(p, method string) bool {
	if readOnlyPath(p) {
		return true
	}
	segs := strings.Split(strings.Trim(p, "/"), "/")
	return method == http.MethodGet && len(segs) >= 2 && segs[0] != "sandbox" && segs[0] != "mock" && getOnlyEndpoint.MatchString(segs[1])
}

func readOnlyPath(p string) bool {
	segs := strings.Split(strings.Trim(p, "/"), "/")
	if len(segs) == 0 || segs[0] == "" {
		return false
	}
	if segs[0] == "ping" || segs[0] == "ip" {
		return len(segs) == 1
	}
	if len(segs) < 2 {
		return false
	}
	if segs[0] == "sandbox" || segs[0] == "mock" {
		return false
	}
	return readOnlyEndpoint.MatchString(segs[1])
}

type apiRequestModel struct {
	ID           types.String `tfsdk:"id"`
	Path         types.String `tfsdk:"path"`
	Method       types.String `tfsdk:"method"`
	Query        types.Map    `tfsdk:"query"`
	Body         types.String `tfsdk:"body"`
	ResponseJSON types.String `tfsdk:"response_json"`
}

// NewAPIRequestDataSource returns porkbun_api_request.
func NewAPIRequestDataSource() datasource.DataSource {
	return &simpleDS[apiRequestModel]{
		name: "api_request",
		schema: schema.Schema{
			Description: "Calls any read-only Porkbun API endpoint and returns the raw JSON answer (decode it with jsondecode()). " +
				"Covers reads that have no typed data source, e.g. dns/history/{domain}, dns/scan/{domain}, hosting/plans, account/invoices, " +
				"domain/listTransfers, domain/getRegistrationRequirements/{tld}, cloudflare/getZone/{domain}. " +
				"Only endpoints whose name reads (get*, list*, retrieve*, check*, search, scan...) are allowed.",
			Attributes: map[string]schema.Attribute{
				"id":     computedStr("The path."),
				"path":   schema.StringAttribute{Required: true, Description: "Endpoint path after /api/json/v3/, e.g. \"dns/history/example.com\"."},
				"method": schema.StringAttribute{Optional: true, Description: "GET (default) or POST. Some reads accept only one; see Porkbun's API docs.", Validators: []validator.String{stringvalidator.OneOf("GET", "POST")}},
				"query":  schema.MapAttribute{Optional: true, ElementType: types.StringType, Description: "Query string parameters (GET)."},
				"body":   schema.StringAttribute{Optional: true, Description: "JSON object body (POST), e.g. jsonencode({path = \"index.html\"}). Credentials are added for you."},
				"response_json": schema.StringAttribute{
					Computed: true, Sensitive: true,
					Description: "Raw JSON answer. Marked sensitive because some reads return secrets; use nonsensitive() when you know it is safe.",
				},
			},
		},
		read: func(ctx context.Context, c *client.Client, m *apiRequestModel, diags *diagsT) {
			p := strings.Trim(m.Path.ValueString(), "/")
			method := http.MethodGet
			if known(m.Method) {
				method = m.Method.ValueString()
			}
			if !readOnlyCall(p, method) {
				diags.AddError("Endpoint not allowed", fmt.Sprintf("%s %q is not a read-only call. Use a resource for changes.", method, p))
				return
			}
			q := url.Values{}
			if known(m.Query) {
				qm := map[string]string{}
				diags.Append(m.Query.ElementsAs(ctx, &qm, false)...)
				for k, v := range qm {
					q.Set(k, v)
				}
			}
			var body map[string]interface{}
			if known(m.Body) && m.Body.ValueString() != "" {
				if err := json.Unmarshal([]byte(m.Body.ValueString()), &body); err != nil {
					diags.AddError("body is not a JSON object", err.Error())
					return
				}
				if method == http.MethodGet {
					method = http.MethodPost
				}
			}
			raw, err := c.Raw(method, p, q, body)
			if err != nil {
				diags.AddError("API request failed", err.Error())
				return
			}
			b, _ := json.Marshal(raw)
			m.ID = types.StringValue(p)
			m.ResponseJSON = types.StringValue(string(b))
		},
	}
}
