package provider

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/abtme/terraform-provider-porkbun/internal/client"
)

// ---------------------------------------------------------------------------
// porkbun_dns_record
// ---------------------------------------------------------------------------

var (
	_ resource.Resource                = &dnsRecordResource{}
	_ resource.ResourceWithImportState = &dnsRecordResource{}
)

type dnsRecordResource struct{ baseResource }

type dnsRecordModel struct {
	ID      types.String `tfsdk:"id"`
	Domain  types.String `tfsdk:"domain"`
	Name    types.String `tfsdk:"name"`
	Type    types.String `tfsdk:"type"`
	Content types.String `tfsdk:"content"`
	TTL     types.Int64  `tfsdk:"ttl"`
	Prio    types.Int64  `tfsdk:"prio"`
	Notes   types.String `tfsdk:"notes"`
	FQDN    types.String `tfsdk:"fqdn"`
}

// NewDNSRecordResource returns the porkbun_dns_record resource.
func NewDNSRecordResource() resource.Resource { return &dnsRecordResource{} }

func (r *dnsRecordResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_dns_record"
}

func (r *dnsRecordResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "A DNS record in a domain's Porkbun-hosted zone. Changes only take effect in DNS when the domain uses Porkbun's nameservers.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed: true, Description: "Porkbun's record id.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"domain": schema.StringAttribute{
				Required: true, Description: "The domain, e.g. \"example.com\".",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"name": schema.StringAttribute{
				Optional: true, Computed: true, Default: stringdefault.StaticString(""),
				Description: "Subdomain only (\"www\", \"*\" for a wildcard). Empty or unset means the apex.",
			},
			"type": schema.StringAttribute{
				Required:      true,
				Description:   "Record type: A, AAAA, MX, CNAME, ALIAS, TXT, NS, SRV, TLSA, CAA, SSHFP, HTTPS, SVCB, DS, SMIMEA or OPENPGPKEY.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"content": schema.StringAttribute{Required: true, Description: "Record content (answer)."},
			"ttl": schema.Int64Attribute{
				Optional: true, Computed: true,
				Description:   "TTL in seconds. Defaults to the account minimum (usually 600).",
				PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"prio": schema.Int64Attribute{
				Optional: true, Computed: true,
				Description:   "Priority, for MX and SRV records.",
				PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"notes": schema.StringAttribute{
				Optional: true, Computed: true, Default: stringdefault.StaticString(""),
				Description: "A note kept with the record at Porkbun (not served in DNS).",
			},
			"fqdn": schema.StringAttribute{Computed: true, Description: "Full name of the record."},
		},
	}
}

func (r *dnsRecordResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (m *dnsRecordModel) input() client.DNSRecordInput {
	in := client.DNSRecordInput{
		Name:    m.Name.ValueString(),
		Type:    strings.ToUpper(m.Type.ValueString()),
		Content: m.Content.ValueString(),
		Notes:   m.Notes.ValueString(),
	}
	if !m.TTL.IsNull() && !m.TTL.IsUnknown() {
		in.TTL = m.TTL.ValueInt64()
	}
	if !m.Prio.IsNull() && !m.Prio.IsUnknown() {
		in.Prio = m.Prio.ValueInt64()
	}
	return in
}

// contentSame reports whether two record contents mean the same thing.
func contentSame(rtype, a, b string) bool {
	if a == b {
		return true
	}
	switch strings.ToUpper(rtype) {
	case "TXT", "SSHFP", "TLSA", "SMIMEA", "OPENPGPKEY":
		return strings.Trim(a, `"`) == strings.Trim(b, `"`)
	case "AAAA":
		return strings.EqualFold(a, b)
	default:
		return normName(a) == normName(b)
	}
}

// refresh copies the live record into m. It returns false if it is gone.
func (r *dnsRecordResource) refresh(m *dnsRecordModel) (bool, error) {
	domain := m.Domain.ValueString()
	rec, err := r.client.GetDNSRecord(domain, m.ID.ValueString())
	if err != nil || rec == nil {
		return false, err
	}
	m.Name = keepIfEqualFold(m.Name, client.Subdomain(rec.Name, domain))
	if m.Type.IsNull() || !strings.EqualFold(m.Type.ValueString(), rec.Type) {
		m.Type = types.StringValue(rec.Type)
	}
	if m.Content.IsNull() || !contentSame(rec.Type, m.Content.ValueString(), rec.Content) {
		m.Content = types.StringValue(rec.Content)
	}
	m.TTL = types.Int64Value(rec.TTL.Int64())
	m.Prio = types.Int64Value(rec.Prio.Int64())
	m.Notes = types.StringValue(string(rec.Notes))
	m.FQDN = types.StringValue(rec.Name)
	return true, nil
}

func (r *dnsRecordResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan dnsRecordModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, warns, err := r.client.CreateDNSRecord(plan.Domain.ValueString(), plan.input())
	if err != nil {
		resp.Diagnostics.AddError("Failed to create DNS record", err.Error())
		return
	}
	addWarnings(&resp.Diagnostics, "DNS record", warns)
	plan.ID = types.StringValue(id)
	found, err := r.refresh(&plan)
	if err != nil || !found {
		resp.Diagnostics.AddError("Failed to read DNS record after create", fmt.Sprintf("record %s: %v", id, err))
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *dnsRecordResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var st dnsRecordModel
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	found, err := r.refresh(&st)
	if err != nil {
		resp.Diagnostics.AddError("Failed to read DNS record", err.Error())
		return
	}
	if !found {
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &st)...)
}

func (r *dnsRecordResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, st dnsRecordModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = st.ID
	warns, err := r.client.EditDNSRecord(plan.Domain.ValueString(), plan.ID.ValueString(), plan.input())
	if err != nil {
		resp.Diagnostics.AddError("Failed to update DNS record", err.Error())
		return
	}
	addWarnings(&resp.Diagnostics, "DNS record", warns)
	if found, err := r.refresh(&plan); err != nil || !found {
		resp.Diagnostics.AddError("Failed to read DNS record after update", fmt.Sprintf("%v", err))
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *dnsRecordResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var st dnsRecordModel
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteDNSRecord(st.Domain.ValueString(), st.ID.ValueString()); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Failed to delete DNS record", err.Error())
	}
}

func (r *dnsRecordResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	p := splitID(req.ID, 2, "<domain>/<record id>", &resp.Diagnostics)
	if p == nil {
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("domain"), p[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), p[1])...)
}

// ---------------------------------------------------------------------------
// porkbun_dnssec_record
// ---------------------------------------------------------------------------

var (
	_ resource.Resource                = &dnssecRecordResource{}
	_ resource.ResourceWithImportState = &dnssecRecordResource{}
)

type dnssecRecordResource struct{ baseResource }

type dnssecRecordModel struct {
	ID              types.String `tfsdk:"id"`
	Domain          types.String `tfsdk:"domain"`
	KeyTag          types.String `tfsdk:"key_tag"`
	Alg             types.String `tfsdk:"alg"`
	DigestType      types.String `tfsdk:"digest_type"`
	Digest          types.String `tfsdk:"digest"`
	MaxSigLife      types.String `tfsdk:"max_sig_life"`
	KeyDataFlags    types.String `tfsdk:"key_data_flags"`
	KeyDataProtocol types.String `tfsdk:"key_data_protocol"`
	KeyDataAlgo     types.String `tfsdk:"key_data_algo"`
	KeyDataPubKey   types.String `tfsdk:"key_data_pub_key"`
}

// NewDNSSECRecordResource returns the porkbun_dnssec_record resource.
func NewDNSSECRecordResource() resource.Resource { return &dnssecRecordResource{} }

func (r *dnssecRecordResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_dnssec_record"
}

func (r *dnssecRecordResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	opt := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{Optional: true, Description: desc, PlanModifiers: replace}
	}
	resp.Schema = schema.Schema{
		Description: "A DNSSEC DS record held at the registry for a domain. Porkbun cannot edit these, so every change replaces the record.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed: true, Description: "<domain>/<key tag>.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"domain":            schema.StringAttribute{Required: true, Description: "The domain.", PlanModifiers: replace},
			"key_tag":           schema.StringAttribute{Required: true, Description: "Key tag, e.g. \"2371\".", PlanModifiers: replace},
			"alg":               schema.StringAttribute{Required: true, Description: "DNSSEC algorithm number, e.g. \"13\".", PlanModifiers: replace},
			"digest_type":       schema.StringAttribute{Required: true, Description: "Digest type, e.g. \"2\" (SHA-256).", PlanModifiers: replace},
			"digest":            schema.StringAttribute{Required: true, Description: "Digest, hex.", PlanModifiers: replace},
			"max_sig_life":      opt("Maximum signature life (only some registries use it)."),
			"key_data_flags":    opt("Key data flags (only some registries use key data)."),
			"key_data_protocol": opt("Key data protocol."),
			"key_data_algo":     opt("Key data algorithm."),
			"key_data_pub_key":  opt("Key data public key."),
		},
	}
}

func (r *dnssecRecordResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (r *dnssecRecordResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan dnssecRecordModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	rec := client.DNSSECRecord{
		KeyTag:          client.FlexString(plan.KeyTag.ValueString()),
		Alg:             client.FlexString(plan.Alg.ValueString()),
		DigestType:      client.FlexString(plan.DigestType.ValueString()),
		Digest:          plan.Digest.ValueString(),
		MaxSigLife:      client.FlexString(plan.MaxSigLife.ValueString()),
		KeyDataFlags:    client.FlexString(plan.KeyDataFlags.ValueString()),
		KeyDataProtocol: client.FlexString(plan.KeyDataProtocol.ValueString()),
		KeyDataAlgo:     client.FlexString(plan.KeyDataAlgo.ValueString()),
		KeyDataPubKey:   plan.KeyDataPubKey.ValueString(),
	}
	warns, err := r.client.CreateDNSSECRecord(plan.Domain.ValueString(), rec)
	if err != nil {
		resp.Diagnostics.AddError("Failed to create DNSSEC record", err.Error())
		return
	}
	addWarnings(&resp.Diagnostics, "DNSSEC record", warns)
	plan.ID = types.StringValue(plan.Domain.ValueString() + "/" + plan.KeyTag.ValueString())
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *dnssecRecordResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var st dnssecRecordModel
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	recs, err := r.client.ListDNSSECRecords(st.Domain.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Failed to read DNSSEC records", err.Error())
		return
	}
	rec, ok := recs[st.KeyTag.ValueString()]
	if !ok {
		resp.State.RemoveResource(ctx)
		return
	}
	st.Alg = keepIfEqualFold(st.Alg, string(rec.Alg))
	st.DigestType = keepIfEqualFold(st.DigestType, string(rec.DigestType))
	st.Digest = keepIfEqualFold(st.Digest, rec.Digest)
	st.ID = types.StringValue(st.Domain.ValueString() + "/" + st.KeyTag.ValueString())
	resp.Diagnostics.Append(resp.State.Set(ctx, &st)...)
}

func (r *dnssecRecordResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	// Every attribute forces replacement; nothing to do in place.
	var plan dnssecRecordModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *dnssecRecordResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var st dnssecRecordModel
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteDNSSECRecord(st.Domain.ValueString(), st.KeyTag.ValueString()); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Failed to delete DNSSEC record", err.Error())
	}
}

func (r *dnssecRecordResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	p := splitID(req.ID, 2, "<domain>/<key tag>", &resp.Diagnostics)
	if p == nil {
		return
	}
	recs, err := r.client.ListDNSSECRecords(p[0])
	if err != nil {
		resp.Diagnostics.AddError("Failed to read DNSSEC records", err.Error())
		return
	}
	rec, ok := recs[p[1]]
	if !ok {
		resp.Diagnostics.AddError("DNSSEC record not found", fmt.Sprintf("No DS record with key tag %s on %s.", p[1], p[0]))
		return
	}
	st := dnssecRecordModel{
		ID: types.StringValue(req.ID), Domain: types.StringValue(p[0]), KeyTag: types.StringValue(p[1]),
		Alg: types.StringValue(string(rec.Alg)), DigestType: types.StringValue(string(rec.DigestType)),
		Digest:     types.StringValue(rec.Digest),
		MaxSigLife: types.StringNull(), KeyDataFlags: types.StringNull(), KeyDataProtocol: types.StringNull(),
		KeyDataAlgo: types.StringNull(), KeyDataPubKey: types.StringNull(),
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &st)...)
}
