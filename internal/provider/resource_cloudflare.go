package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/abtme/terraform-provider-porkbun/internal/client"
)

const cfNote = " Only for domains Porkbun has moved to your Cloudflare account (Porkbun's Cloudflare connect); there the Cloudflare zone, not Porkbun's, answers DNS."

// cfFQDN turns "@", "" or a label into the full name under domain.
func cfFQDN(name, domain string) string {
	n := normName(name)
	d := normName(domain)
	if n == "" || n == "@" || n == d {
		return d
	}
	if strings.HasSuffix(n, "."+d) {
		return n
	}
	return n + "." + d
}

// ---------------------------------------------------------------------------
// porkbun_cloudflare_record
// ---------------------------------------------------------------------------

var (
	_ resource.Resource                = &cfRecordResource{}
	_ resource.ResourceWithImportState = &cfRecordResource{}
)

type cfRecordResource struct{ baseResource }

type cfRecordModel struct {
	ID       types.String `tfsdk:"id"`
	Domain   types.String `tfsdk:"domain"`
	Name     types.String `tfsdk:"name"`
	Type     types.String `tfsdk:"type"`
	Content  types.String `tfsdk:"content"`
	Data     types.String `tfsdk:"data"`
	TTL      types.Int64  `tfsdk:"ttl"`
	Priority types.Int64  `tfsdk:"priority"`
	Proxied  types.Bool   `tfsdk:"proxied"`
	Comment  types.String `tfsdk:"comment"`
	FQDN     types.String `tfsdk:"fqdn"`
}

// NewCloudflareRecordResource returns porkbun_cloudflare_record.
func NewCloudflareRecordResource() resource.Resource { return &cfRecordResource{} }

func (r *cfRecordResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_cloudflare_record"
}

func (r *cfRecordResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "A DNS record in the domain's Cloudflare zone, managed through Porkbun." + cfNote,
		Attributes: map[string]schema.Attribute{
			"id":     idAttr("Cloudflare record id."),
			"domain": domainAttr(),
			"name": schema.StringAttribute{
				Optional: true, Computed: true, Default: stringdefault.StaticString("@"),
				Description: "\"@\" for the apex (default), a label such as \"www\", or a full host name.",
			},
			"type": schema.StringAttribute{
				Required: true, Description: "A, AAAA, CNAME, TXT, MX, NS, PTR or SPF with content; SRV, CAA, TLSA and other structured types with data.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"content": schema.StringAttribute{Optional: true, Description: "Record value (for plain types)."},
			"data":    schema.StringAttribute{Optional: true, Description: "Structured value as a JSON object, e.g. jsonencode({ service = \"_sip\", ... }), for SRV, CAA, TLSA..."},
			"ttl": schema.Int64Attribute{
				Optional: true, Computed: true, Default: int64default.StaticInt64(1),
				Description: "1 = automatic (default), otherwise 60-86400 seconds.",
			},
			"priority": schema.Int64Attribute{Optional: true, Description: "Priority; required for MX."},
			"proxied": schema.BoolAttribute{
				Optional: true, Computed: true, Default: booldefault.StaticBool(false),
				Description: "Orange cloud (A, AAAA and CNAME only).",
			},
			"comment": schema.StringAttribute{
				Optional: true, Computed: true, Default: stringdefault.StaticString(""),
				Description: "Note kept on the record (100 characters).",
			},
			"fqdn": schema.StringAttribute{Computed: true, Description: "Full record name."},
		},
	}
}

func (r *cfRecordResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (m *cfRecordModel) input(diags *diagsT) client.CFRecordInput {
	in := client.CFRecordInput{
		Type: strings.ToUpper(m.Type.ValueString()), Name: m.Name.ValueString(), Content: m.Content.ValueString(),
		TTL: m.TTL.ValueInt64(), Comment: m.Comment.ValueString(),
	}
	if known(m.Priority) {
		p := m.Priority.ValueInt64()
		in.Priority = &p
	}
	if known(m.Proxied) {
		p := m.Proxied.ValueBool()
		in.Proxied = &p
	}
	if known(m.Data) && m.Data.ValueString() != "" {
		if err := json.Unmarshal([]byte(m.Data.ValueString()), &in.Data); err != nil {
			diags.AddError("data is not a JSON object", err.Error())
		}
	}
	return in
}

func sameJSON(a string, b client.Obj) bool {
	var x interface{}
	if json.Unmarshal([]byte(a), &x) != nil {
		return false
	}
	y, _ := json.Marshal(b)
	var z interface{}
	_ = json.Unmarshal(y, &z)
	return reflect.DeepEqual(x, z)
}

func (m *cfRecordModel) fill(rec client.CFRecord) {
	d := m.Domain.ValueString()
	m.ID = types.StringValue(rec.ID)
	m.FQDN = types.StringValue(rec.Name)
	if m.Name.IsNull() || cfFQDN(m.Name.ValueString(), d) != normName(rec.Name) {
		sub := client.Subdomain(rec.Name, d)
		if sub == "" {
			sub = "@"
		}
		m.Name = types.StringValue(sub)
	}
	if m.Type.IsNull() || !strings.EqualFold(m.Type.ValueString(), rec.Type) {
		m.Type = types.StringValue(rec.Type)
	}
	if rec.Content != "" || known(m.Content) {
		if !known(m.Content) || !contentSame(rec.Type, m.Content.ValueString(), rec.Content) {
			m.Content = types.StringValue(rec.Content)
		}
	}
	if rec.Data != nil && !(known(m.Data) && sameJSON(m.Data.ValueString(), rec.Data)) {
		b, _ := json.Marshal(rec.Data)
		m.Data = types.StringValue(string(b))
	}
	m.TTL = types.Int64Value(rec.TTL)
	if rec.Priority != 0 || known(m.Priority) {
		m.Priority = types.Int64Value(rec.Priority)
	}
	m.Proxied = types.BoolValue(rec.Proxied)
	m.Comment = types.StringValue(rec.Comment)
}

func (r *cfRecordResource) find(domain, id string) (*client.CFRecord, error) {
	recs, err := r.client.ListCFRecords(domain)
	if err != nil {
		return nil, err
	}
	for i := range recs {
		if recs[i].ID == id {
			return &recs[i], nil
		}
	}
	return nil, nil
}

func (r *cfRecordResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan cfRecordModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	in := plan.input(&resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	d := plan.Domain.ValueString()
	before, err := r.client.ListCFRecords(d)
	if err != nil {
		resp.Diagnostics.AddError("Failed to list Cloudflare records", err.Error())
		return
	}
	rec, warns, err := r.client.CreateCFRecord(d, in)
	if err != nil {
		resp.Diagnostics.AddError("Failed to create Cloudflare record", err.Error())
		return
	}
	addWarnings(&resp.Diagnostics, "Cloudflare record", warns)
	id := rec.ID
	if id == "" { // answer had no id: find the new record
		seen := map[string]bool{}
		for _, x := range before {
			seen[x.ID] = true
		}
		after, err := r.client.ListCFRecords(d)
		if err != nil {
			resp.Diagnostics.AddError("Failed to list Cloudflare records", err.Error())
			return
		}
		for _, x := range after {
			if !seen[x.ID] && strings.EqualFold(x.Type, in.Type) && normName(x.Name) == cfFQDN(in.Name, d) {
				id = x.ID
			}
		}
	}
	got, err := r.find(d, id)
	if err != nil || got == nil {
		resp.Diagnostics.AddError("Cloudflare record not found after create", fmt.Sprintf("id %q: %v", id, err))
		return
	}
	plan.fill(*got)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *cfRecordResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var st cfRecordModel
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	rec, err := r.find(st.Domain.ValueString(), st.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Failed to read Cloudflare records", err.Error())
		return
	}
	if rec == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	st.fill(*rec)
	resp.Diagnostics.Append(resp.State.Set(ctx, &st)...)
}

func (r *cfRecordResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, st cfRecordModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	in := plan.input(&resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = st.ID
	warns, err := r.client.EditCFRecord(plan.Domain.ValueString(), plan.ID.ValueString(), in)
	if err != nil {
		resp.Diagnostics.AddError("Failed to update Cloudflare record", err.Error())
		return
	}
	addWarnings(&resp.Diagnostics, "Cloudflare record", warns)
	got, err := r.find(plan.Domain.ValueString(), plan.ID.ValueString())
	if err != nil || got == nil {
		resp.Diagnostics.AddError("Cloudflare record not found after update", fmt.Sprintf("%v", err))
		return
	}
	plan.fill(*got)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *cfRecordResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var st cfRecordModel
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteCFRecord(st.Domain.ValueString(), st.ID.ValueString()); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Failed to delete Cloudflare record", err.Error())
	}
}

func (r *cfRecordResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	p := splitID(req.ID, 2, "<domain>/<Cloudflare record id>", &resp.Diagnostics)
	if p == nil {
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("domain"), p[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), p[1])...)
}

// ---------------------------------------------------------------------------
// porkbun_cloudflare_proxy
// ---------------------------------------------------------------------------

var (
	_ resource.Resource                = &cfProxyResource{}
	_ resource.ResourceWithImportState = &cfProxyResource{}
)

type cfProxyResource struct{ baseResource }

type cfProxyModel struct {
	ID      types.String `tfsdk:"id"`
	Domain  types.String `tfsdk:"domain"`
	Enabled types.Bool   `tfsdk:"enabled"`
	Records types.Set    `tfsdk:"records"`
}

// NewCloudflareProxyResource returns porkbun_cloudflare_proxy.
func NewCloudflareProxyResource() resource.Resource { return &cfProxyResource{} }

func (r *cfProxyResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_cloudflare_proxy"
}

func (r *cfProxyResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Turns Cloudflare's proxy (orange cloud) on or off for a domain's proxiable records (A, AAAA, CNAME)." + cfNote +
			" Do not also set proxied on porkbun_cloudflare_record for the same names. Destroying this resource leaves the records as they are.",
		Attributes: map[string]schema.Attribute{
			"id":      idAttr("The domain."),
			"domain":  domainAttr(),
			"enabled": schema.BoolAttribute{Required: true, Description: "true = proxied (orange), false = DNS only (grey)."},
			"records": schema.SetAttribute{
				Optional: true, ElementType: types.StringType,
				Description: "Names to apply it to (\"@\" for the apex, labels like \"www\"). Every proxiable record when unset.",
			},
		},
	}
}

func (r *cfProxyResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (r *cfProxyResource) apply(ctx context.Context, plan *cfProxyModel, diags *diagsT) {
	warns, err := r.client.SetCFProxy(plan.Domain.ValueString(), plan.Enabled.ValueBool(), setToStrings(ctx, plan.Records, diags))
	if err != nil {
		diags.AddError("Failed to set Cloudflare proxy", err.Error())
		return
	}
	addWarnings(diags, "Cloudflare proxy", warns)
	plan.ID = plan.Domain
}

func (r *cfProxyResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan cfProxyModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	r.apply(ctx, &plan, &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	}
}

func (r *cfProxyResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var st cfProxyModel
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	d := st.Domain.ValueString()
	recs, err := r.client.ListCFRecords(d)
	if err != nil {
		resp.Diagnostics.AddError("Failed to read Cloudflare records", err.Error())
		return
	}
	want := map[string]bool{}
	for _, n := range setToStrings(ctx, st.Records, &resp.Diagnostics) {
		want[cfFQDN(n, d)] = true
	}
	target := st.Enabled.ValueBool()
	for _, rec := range recs {
		t := strings.ToUpper(rec.Type)
		if t != "A" && t != "AAAA" && t != "CNAME" {
			continue
		}
		if len(want) > 0 && !want[normName(rec.Name)] {
			continue
		}
		if rec.Proxied != target {
			st.Enabled = types.BoolValue(rec.Proxied)
			break
		}
	}
	st.ID = st.Domain
	resp.Diagnostics.Append(resp.State.Set(ctx, &st)...)
}

func (r *cfProxyResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan cfProxyModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	r.apply(ctx, &plan, &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	}
}

func (r *cfProxyResource) Delete(_ context.Context, _ resource.DeleteRequest, _ *resource.DeleteResponse) {
}

func (r *cfProxyResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("domain"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("enabled"), true)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("records"), types.SetNull(types.StringType))...)
}

// ---------------------------------------------------------------------------
// porkbun_cloudflare_zone_settings
// ---------------------------------------------------------------------------

var (
	_ resource.Resource                = &cfZoneResource{}
	_ resource.ResourceWithImportState = &cfZoneResource{}
)

type cfZoneResource struct{ baseResource }

type cfZoneModel struct {
	ID                     types.String `tfsdk:"id"`
	Domain                 types.String `tfsdk:"domain"`
	SSL                    types.String `tfsdk:"ssl"`
	AlwaysUseHTTPS         types.String `tfsdk:"always_use_https"`
	AutomaticHTTPSRewrites types.String `tfsdk:"automatic_https_rewrites"`
	MinTLSVersion          types.String `tfsdk:"min_tls_version"`
	DevelopmentMode        types.String `tfsdk:"development_mode"`
	CacheLevel             types.String `tfsdk:"cache_level"`
}

func (m *cfZoneModel) fields() map[string]*types.String {
	return map[string]*types.String{
		"ssl": &m.SSL, "always_use_https": &m.AlwaysUseHTTPS, "automatic_https_rewrites": &m.AutomaticHTTPSRewrites,
		"min_tls_version": &m.MinTLSVersion, "development_mode": &m.DevelopmentMode, "cache_level": &m.CacheLevel,
	}
}

// NewCloudflareZoneSettingsResource returns porkbun_cloudflare_zone_settings.
func NewCloudflareZoneSettingsResource() resource.Resource { return &cfZoneResource{} }

func (r *cfZoneResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_cloudflare_zone_settings"
}

func (r *cfZoneResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	opt := func(desc string, vals ...string) schema.StringAttribute {
		return schema.StringAttribute{Optional: true, Description: desc, Validators: []validator.String{stringvalidator.OneOf(vals...)}}
	}
	resp.Schema = schema.Schema{
		Description: "The Cloudflare zone settings Porkbun lets you change. Only the settings you set are managed." + cfNote +
			" Destroying this resource leaves the settings as they are.",
		Attributes: map[string]schema.Attribute{
			"id":                       idAttr("The domain."),
			"domain":                   domainAttr(),
			"ssl":                      opt("off, flexible, full or strict. Prefer full or strict: flexible fetches your origin over plain HTTP.", "off", "flexible", "full", "strict"),
			"always_use_https":         opt("on or off.", "on", "off"),
			"automatic_https_rewrites": opt("on or off.", "on", "off"),
			"min_tls_version":          opt("1.0, 1.1, 1.2 or 1.3.", "1.0", "1.1", "1.2", "1.3"),
			"development_mode":         opt("on or off.", "on", "off"),
			"cache_level":              opt("aggressive, basic or simplified.", "aggressive", "basic", "simplified"),
		},
	}
}

func (r *cfZoneResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (r *cfZoneResource) apply(plan *cfZoneModel, diags *diagsT) {
	set := map[string]string{}
	for k, v := range plan.fields() {
		if known(*v) {
			set[k] = v.ValueString()
		}
	}
	if len(set) > 0 {
		warns, err := r.client.SetCFZoneSettings(plan.Domain.ValueString(), set)
		if err != nil {
			diags.AddError("Failed to set Cloudflare zone settings", err.Error())
			return
		}
		addWarnings(diags, "Cloudflare zone settings", warns)
	}
	plan.ID = plan.Domain
}

func (r *cfZoneResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan cfZoneModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	r.apply(&plan, &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	}
}

func (r *cfZoneResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var st cfZoneModel
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	cur, err := r.client.GetCFZoneSettings(st.Domain.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Failed to read Cloudflare zone settings", err.Error())
		return
	}
	for k, v := range st.fields() {
		if !v.IsNull() {
			if val, ok := cur[k]; ok {
				*v = keepIfEqualFold(*v, val)
			}
		}
	}
	st.ID = st.Domain
	resp.Diagnostics.Append(resp.State.Set(ctx, &st)...)
}

func (r *cfZoneResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan cfZoneModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	r.apply(&plan, &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	}
}

func (r *cfZoneResource) Delete(_ context.Context, _ resource.DeleteRequest, _ *resource.DeleteResponse) {
}

func (r *cfZoneResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	cur, err := r.client.GetCFZoneSettings(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Failed to read Cloudflare zone settings", err.Error())
		return
	}
	st := cfZoneModel{ID: types.StringValue(req.ID), Domain: types.StringValue(req.ID)}
	for k, v := range st.fields() {
		if val, ok := cur[k]; ok {
			*v = types.StringValue(val)
		} else {
			*v = types.StringNull()
		}
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &st)...)
}
