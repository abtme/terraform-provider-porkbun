package provider

import (
	"context"
	"encoding/json"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/abtme/terraform-provider-porkbun/internal/client"
)

// ---------------------------------------------------------------------------
// porkbun_cloudflare_records
// ---------------------------------------------------------------------------

type cfRecordInfo struct {
	ID       types.String `tfsdk:"id"`
	Name     types.String `tfsdk:"name"`
	Type     types.String `tfsdk:"type"`
	Content  types.String `tfsdk:"content"`
	Data     types.String `tfsdk:"data"`
	TTL      types.Int64  `tfsdk:"ttl"`
	Priority types.Int64  `tfsdk:"priority"`
	Proxied  types.Bool   `tfsdk:"proxied"`
	Comment  types.String `tfsdk:"comment"`
}

type cfRecordsDSModel struct {
	ID      types.String   `tfsdk:"id"`
	Domain  types.String   `tfsdk:"domain"`
	Records []cfRecordInfo `tfsdk:"records"`
}

// NewCloudflareRecordsDataSource returns porkbun_cloudflare_records.
func NewCloudflareRecordsDataSource() datasource.DataSource {
	return &simpleDS[cfRecordsDSModel]{
		name: "cloudflare_records",
		schema: schema.Schema{
			Description: "The DNS records in a domain's Cloudflare zone (for domains Porkbun has connected to Cloudflare).",
			Attributes: map[string]schema.Attribute{
				"id": computedStr("The domain."), "domain": requiredDomain(),
				"records": schema.ListNestedAttribute{Computed: true, Description: "Records.", NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id": computedStr("Record id."), "name": computedStr("Full name."), "type": computedStr("Type."),
					"content": computedStr("Value."), "data": computedStr("Structured value as JSON, when there is one."),
					"ttl": computedInt("TTL (1 = automatic)."), "priority": computedInt("Priority."),
					"proxied": computedBool("Proxied (orange cloud)."), "comment": computedStr("Comment."),
				}}},
			},
		},
		read: func(_ context.Context, c *client.Client, m *cfRecordsDSModel, diags *diagsT) {
			all, err := c.ListCFRecords(m.Domain.ValueString())
			if err != nil {
				diags.AddError("Failed to read Cloudflare records", err.Error())
				return
			}
			m.ID = m.Domain
			m.Records = []cfRecordInfo{}
			for _, r := range all {
				data := ""
				if r.Data != nil {
					b, _ := json.Marshal(r.Data)
					data = string(b)
				}
				m.Records = append(m.Records, cfRecordInfo{
					ID: types.StringValue(r.ID), Name: types.StringValue(r.Name), Type: types.StringValue(r.Type),
					Content: types.StringValue(r.Content), Data: types.StringValue(data), TTL: types.Int64Value(r.TTL),
					Priority: types.Int64Value(r.Priority), Proxied: types.BoolValue(r.Proxied), Comment: types.StringValue(r.Comment),
				})
			}
		},
	}
}

// ---------------------------------------------------------------------------
// porkbun_hosting_plans
// ---------------------------------------------------------------------------

type hostingPlanInfo struct {
	SKU        types.String `tfsdk:"sku"`
	Product    types.String `tfsdk:"product"`
	Plan       types.String `tfsdk:"plan"`
	Name       types.String `tfsdk:"name"`
	Interval   types.String `tfsdk:"interval"`
	PriceCents types.Int64  `tfsdk:"price_cents"`
	Price      types.String `tfsdk:"price_display"`
	TrialDays  types.Int64  `tfsdk:"trial_days"`
}

type hostingPlansDSModel struct {
	ID    types.String      `tfsdk:"id"`
	Plans []hostingPlanInfo `tfsdk:"plans"`
}

// NewHostingPlansDataSource returns porkbun_hosting_plans.
func NewHostingPlansDataSource() datasource.DataSource {
	return &simpleDS[hostingPlansDSModel]{
		name: "hosting_plans",
		schema: schema.Schema{
			Description: "Hosting plans on sale, with the SKU and price porkbun_hosting_plan needs.",
			Attributes: map[string]schema.Attribute{
				"id": computedStr("Always \"plans\"."),
				"plans": schema.ListNestedAttribute{Computed: true, Description: "Plans.", NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"sku": computedStr("SKU."), "product": computedStr("Product."), "plan": computedStr("Plan."), "name": computedStr("Name."),
					"interval": computedStr("Billing interval."), "price_cents": computedInt("Price in cents (the plan's cost_cents)."),
					"price_display": computedStr("Price as text."), "trial_days": computedInt("Free trial days."),
				}}},
			},
		},
		read: func(_ context.Context, c *client.Client, m *hostingPlansDSModel, diags *diagsT) {
			all, err := c.ListHostingPlans()
			if err != nil {
				diags.AddError("Failed to read hosting plans", err.Error())
				return
			}
			m.ID = types.StringValue("plans")
			m.Plans = []hostingPlanInfo{}
			for _, p := range all {
				name := p.DisplayName
				if name == "" {
					name = p.Name
				}
				m.Plans = append(m.Plans, hostingPlanInfo{
					SKU: types.StringValue(p.SKU), Product: types.StringValue(p.Product), Plan: types.StringValue(p.Plan),
					Name: types.StringValue(name), Interval: types.StringValue(p.Interval), PriceCents: types.Int64Value(p.Price.Int64()),
					Price: types.StringValue(p.PriceFormatted), TrialDays: types.Int64Value(p.TrialDays.Int64()),
				})
			}
		},
	}
}

// ---------------------------------------------------------------------------
// porkbun_hosting_backups
// ---------------------------------------------------------------------------

type backupInfo struct {
	ID        types.String `tfsdk:"id"`
	Type      types.String `tfsdk:"type"`
	OnDemand  types.Bool   `tfsdk:"on_demand"`
	CreatedAt types.String `tfsdk:"created_at"`
	Bytes     types.Int64  `tfsdk:"bytes"`
}

type backupsDSModel struct {
	ID      types.String `tfsdk:"id"`
	Domain  types.String `tfsdk:"domain"`
	Staging types.Bool   `tfsdk:"staging"`
	Backups []backupInfo `tfsdk:"backups"`
}

// NewHostingBackupsDataSource returns porkbun_hosting_backups.
func NewHostingBackupsDataSource() datasource.DataSource {
	return &simpleDS[backupsDSModel]{
		name: "hosting_backups",
		schema: schema.Schema{
			Description: "Backups of a Cloud for WordPress site (daily and on-demand, files and database).",
			Attributes: map[string]schema.Attribute{
				"id": computedStr("The domain."), "domain": requiredDomain(),
				"staging": schema.BoolAttribute{Optional: true, Description: "List the staging site's backups."},
				"backups": schema.ListNestedAttribute{Computed: true, Description: "Backups.", NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id": computedStr("Backup id."), "type": computedStr("files or database."), "on_demand": computedBool("Taken on demand."),
					"created_at": computedStr("When."), "bytes": computedInt("Size."),
				}}},
			},
		},
		read: func(_ context.Context, c *client.Client, m *backupsDSModel, diags *diagsT) {
			all, err := c.ListBackups(m.Domain.ValueString(), m.Staging.ValueBool())
			if err != nil {
				diags.AddError("Failed to read backups", err.Error())
				return
			}
			m.ID = m.Domain
			m.Backups = []backupInfo{}
			for _, b := range all {
				m.Backups = append(m.Backups, backupInfo{
					ID: types.StringValue(b.ID), Type: types.StringValue(b.Type), OnDemand: types.BoolValue(bool(b.OnDemand)),
					CreatedAt: types.StringValue(b.CreatedAt), Bytes: types.Int64Value(b.Bytes.Int64()),
				})
			}
		},
	}
}

// ---------------------------------------------------------------------------
// porkbun_registration_requirements
// ---------------------------------------------------------------------------

type regReqDSModel struct {
	ID                       types.String `tfsdk:"id"`
	TLD                      types.String `tfsdk:"tld"`
	APIRegisterable          types.Bool   `tfsdk:"api_registerable"`
	NotRegisterableReason    types.String `tfsdk:"not_api_registerable_reason"`
	DurationYears            types.Int64  `tfsdk:"registration_years"`
	MaxYears                 types.Int64  `tfsdk:"max_registration_years"`
	WhoisPrivacySupported    types.Bool   `tfsdk:"whois_privacy_supported"`
	RequiresValidatedAddress types.Bool   `tfsdk:"requires_validated_address"`
	RegistrantOnly           types.Bool   `tfsdk:"registrant_only"`
	RawJSON                  types.String `tfsdk:"raw_json"`
}

// NewRegistrationRequirementsDataSource returns porkbun_registration_requirements.
func NewRegistrationRequirementsDataSource() datasource.DataSource {
	return &simpleDS[regReqDSModel]{
		name: "registration_requirements",
		schema: schema.Schema{
			Description: "What a TLD needs before it can be registered over the API (extra contact fields, address checks...).",
			Attributes: map[string]schema.Attribute{
				"id":                          computedStr("The TLD."),
				"tld":                         schema.StringAttribute{Required: true, Description: "TLD, e.g. \"com\" or \"co.uk\"."},
				"api_registerable":            computedBool("Can be registered over the API."),
				"not_api_registerable_reason": computedStr("Why not, when it cannot."),
				"registration_years":          computedInt("Registration term in years."),
				"max_registration_years":      computedInt("Longest term."),
				"whois_privacy_supported":     computedBool("WHOIS privacy available."),
				"requires_validated_address":  computedBool("The contact address must pass validation."),
				"registrant_only":             computedBool("Only a registrant contact is used."),
				"raw_json":                    computedStr("The whole answer as JSON (contact field requirements etc.)."),
			},
		},
		read: func(_ context.Context, c *client.Client, m *regReqDSModel, diags *diagsT) {
			r, raw, err := c.GetRegistrationRequirements(m.TLD.ValueString())
			if err != nil {
				diags.AddError("Failed to read registration requirements", err.Error())
				return
			}
			b, _ := json.Marshal(raw)
			m.ID = m.TLD
			m.APIRegisterable = types.BoolValue(bool(r.APIRegisterable))
			m.NotRegisterableReason = types.StringValue(r.NotAPIRegisterableReason)
			m.DurationYears = types.Int64Value(r.RegistrationDurationYears.Int64())
			m.MaxYears = types.Int64Value(r.MaxRegistrationYears.Int64())
			m.WhoisPrivacySupported = types.BoolValue(bool(r.WhoisPrivacySupported))
			m.RequiresValidatedAddress = types.BoolValue(bool(r.RequiresValidatedAddress))
			m.RegistrantOnly = types.BoolValue(bool(r.RegistrantOnly))
			m.RawJSON = types.StringValue(string(b))
		},
	}
}

// ---------------------------------------------------------------------------
// porkbun_auto_topup
// ---------------------------------------------------------------------------

type topupDSModel struct {
	ID             types.String `tfsdk:"id"`
	Enabled        types.Bool   `tfsdk:"enabled"`
	ThresholdCents types.Int64  `tfsdk:"threshold_cents"`
	AmountCents    types.Int64  `tfsdk:"amount_cents"`
	EffectiveCents types.Int64  `tfsdk:"effective_amount_cents"`
	CardOnFile     types.Bool   `tfsdk:"payment_method_on_file"`
}

// NewAutoTopupDataSource returns porkbun_auto_topup.
func NewAutoTopupDataSource() datasource.DataSource {
	return &simpleDS[topupDSModel]{
		name: "auto_topup",
		schema: schema.Schema{
			Description: "The account's auto top-up setting.",
			Attributes: map[string]schema.Attribute{
				"id": computedStr("Always \"account\"."), "enabled": computedBool("On."),
				"threshold_cents": computedInt("Top up below this."), "amount_cents": computedInt("Amount added."),
				"effective_amount_cents": computedInt("What a top-up actually adds."), "payment_method_on_file": computedBool("A card is saved."),
			},
		},
		read: func(_ context.Context, c *client.Client, m *topupDSModel, diags *diagsT) {
			t, err := c.GetAutoTopup()
			if err != nil {
				diags.AddError("Failed to read auto top-up", err.Error())
				return
			}
			var tm topupModel
			tm.fill(t)
			*m = topupDSModel(tm)
		},
	}
}

// ---------------------------------------------------------------------------
// porkbun_site_shares
// ---------------------------------------------------------------------------

type shareInfo struct {
	ID          types.String `tfsdk:"id"`
	Domain      types.String `tfsdk:"domain"`
	SharedWith  types.String `tfsdk:"shared_with"`
	Status      types.String `tfsdk:"status"`
	Expires     types.String `tfsdk:"expires"`
	AccessUntil types.String `tfsdk:"access_until"`
}

type sharesDSModel struct {
	ID     types.String `tfsdk:"id"`
	Shares []shareInfo  `tfsdk:"shares"`
}

// NewSiteSharesDataSource returns porkbun_site_shares.
func NewSiteSharesDataSource() datasource.DataSource {
	return &simpleDS[sharesDSModel]{
		name: "site_shares",
		schema: schema.Schema{
			Description: "Every site share in the account (links are not shown here; see porkbun_site_share).",
			Attributes: map[string]schema.Attribute{
				"id": computedStr("Always \"shares\"."),
				"shares": schema.ListNestedAttribute{Computed: true, Description: "Shares.", NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id": computedStr("Share id."), "domain": computedStr("Domain."), "shared_with": computedStr("Who it is for."),
					"status": computedStr("Status."), "expires": computedStr("Expiry."), "access_until": computedStr("Access ends."),
				}}},
			},
		},
		read: func(_ context.Context, c *client.Client, m *sharesDSModel, diags *diagsT) {
			all, err := c.ListShares()
			if err != nil {
				diags.AddError("Failed to read site shares", err.Error())
				return
			}
			m.ID = types.StringValue("shares")
			m.Shares = []shareInfo{}
			for _, s := range all {
				m.Shares = append(m.Shares, shareInfo{
					ID: types.StringValue(string(s.ID)), Domain: types.StringValue(s.Domain), SharedWith: types.StringValue(s.SharedWith),
					Status: types.StringValue(s.Status), Expires: types.StringValue(s.Expires), AccessUntil: types.StringValue(s.AccessUntil),
				})
			}
		},
	}
}
