package provider

import (
	"context"
	"os"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/abtme/terraform-provider-porkbun/internal/client"
)

var _ provider.Provider = &PorkbunProvider{}

// PorkbunProvider is the provider implementation.
type PorkbunProvider struct {
	version string
}

type providerModel struct {
	BaseURL        types.String `tfsdk:"base_url"`
	APIKey         types.String `tfsdk:"api_key"`
	SecretAPIKey   types.String `tfsdk:"secret_api_key"`
	MaxRetries     types.Int64  `tfsdk:"max_retries"`
	AllowPurchases types.Bool   `tfsdk:"allow_purchases"`
}

// New returns a provider factory.
func New(version string) func() provider.Provider {
	return func() provider.Provider {
		return &PorkbunProvider{version: version}
	}
}

func (p *PorkbunProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "porkbun"
	resp.Version = p.version
}

func (p *PorkbunProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages domains, DNS, URL and email forwarding, webhooks, Link in Bio pages and hosting at Porkbun through the Porkbun API v3. " +
			"Create an API key at https://porkbun.com/account/api and turn on API access for each domain you want to manage.",
		Attributes: map[string]schema.Attribute{
			"base_url": schema.StringAttribute{
				Optional: true,
				Description: "API base URL. Defaults to https://api.porkbun.com/api/json/v3, or PORKBUN_BASE_URL. " +
					"Use https://api-ipv4.porkbun.com/api/json/v3 to force IPv4 (useful when the key has an IPv4-only allowlist).",
			},
			"api_key": schema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "API key (pk1_...). Can also be set with PORKBUN_API_KEY.",
			},
			"secret_api_key": schema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "Secret API key (sk1_...). Can also be set with PORKBUN_SECRET_API_KEY.",
			},
			"allow_purchases": schema.BoolAttribute{
				Optional: true,
				Description: "Let resources that spend money (registrations, renewals, transfers, hosting plans, mailboxes, closeouts, auto top-up) create or change things. " +
					"Off by default: such a plan fails. Can also be set with PORKBUN_ALLOW_PURCHASES=true. Each of those resources also has its own max_cost_cents cap.",
			},
			"max_retries": schema.Int64Attribute{
				Optional:    true,
				Description: "How many times a rate-limited (HTTP 429) call is retried after the server's Retry-After. Default 5.",
			},
		},
	}
}

func (p *PorkbunProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var cfg providerModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	pick := func(v types.String, env string) string {
		if !v.IsNull() && !v.IsUnknown() {
			return v.ValueString()
		}
		return os.Getenv(env)
	}
	baseURL := pick(cfg.BaseURL, "PORKBUN_BASE_URL")
	apiKey := pick(cfg.APIKey, "PORKBUN_API_KEY")
	secret := pick(cfg.SecretAPIKey, "PORKBUN_SECRET_API_KEY")
	if apiKey == "" {
		resp.Diagnostics.AddError("Missing api_key", "Set api_key in the provider block or the PORKBUN_API_KEY environment variable.")
	}
	if secret == "" {
		resp.Diagnostics.AddError("Missing secret_api_key", "Set secret_api_key in the provider block or the PORKBUN_SECRET_API_KEY environment variable.")
	}
	if resp.Diagnostics.HasError() {
		return
	}
	c := client.New(baseURL, apiKey, secret)
	c.UserAgent = "terraform-provider-porkbun/" + p.version
	if !cfg.MaxRetries.IsNull() && !cfg.MaxRetries.IsUnknown() {
		c.MaxRetries = int(cfg.MaxRetries.ValueInt64())
	}
	c.AllowPurchases = strings.EqualFold(os.Getenv("PORKBUN_ALLOW_PURCHASES"), "true") || os.Getenv("PORKBUN_ALLOW_PURCHASES") == "1"
	if !cfg.AllowPurchases.IsNull() && !cfg.AllowPurchases.IsUnknown() {
		c.AllowPurchases = cfg.AllowPurchases.ValueBool()
	}
	resp.ResourceData = c
	resp.DataSourceData = c
}

func (p *PorkbunProvider) Resources(_ context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		NewDNSRecordResource,
		NewDomainNameserversResource,
		NewURLForwardResource,
		NewGlueRecordResource,
		NewDNSSECRecordResource,
		NewDomainAutoRenewResource,
		NewDomainContactsResource,
		NewEmailForwardResource,
		NewWebhookResource,
		NewLinkInBioPageResource,
		NewLinkInBioLinkResource,
		NewHostingSettingsResource,
		NewHostingFileResource,
		NewHostingWPCredentialsResource,
		NewCloudflareRecordResource,
		NewCloudflareProxyResource,
		NewCloudflareZoneSettingsResource,
		NewLinkInBioLinkOrderResource,
		NewHostingStagingResource,
		NewHostingBackupResource,
		NewHostingDirectoryResource,
		NewEmailPasswordResource,
		NewSiteShareResource,
		NewANSAgentResource,
		NewDomainRegistrationResource,
		NewDomainRenewalResource,
		NewDomainTransferResource,
		NewHostingPlanResource,
		NewMailboxResource,
		NewCloseoutPurchaseResource,
		NewAccountAutoTopupResource,
	}
}

func (p *PorkbunProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{
		NewPingDataSource,
		NewDomainDataSource,
		NewDomainsDataSource,
		NewDNSRecordsDataSource,
		NewNameserversDataSource,
		NewGlueRecordsDataSource,
		NewURLForwardsDataSource,
		NewDNSSECRecordsDataSource,
		NewSSLBundleDataSource,
		NewPricingDataSource,
		NewDomainAvailabilityDataSource,
		NewDomainContactsDataSource,
		NewEmailForwardsDataSource,
		NewMailboxesDataSource,
		NewAccountBalanceDataSource,
		NewWebhookEventTypesDataSource,
		NewWebhooksDataSource,
		NewHostingDataSource,
		NewLinkInBioPageDataSource,
		NewTransferDataSource,
		NewAPIRequestDataSource,
		NewCloudflareRecordsDataSource,
		NewHostingPlansDataSource,
		NewHostingBackupsDataSource,
		NewRegistrationRequirementsDataSource,
		NewAutoTopupDataSource,
		NewSiteSharesDataSource,
	}
}
