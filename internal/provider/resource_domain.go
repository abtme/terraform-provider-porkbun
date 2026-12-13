package provider

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/abtme/terraform-provider-porkbun/internal/client"
)

func idAttr(desc string) schema.StringAttribute {
	return schema.StringAttribute{
		Computed: true, Description: desc,
		PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
	}
}

func domainAttr() schema.StringAttribute {
	return schema.StringAttribute{
		Required: true, Description: "The domain, e.g. \"example.com\".",
		PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
	}
}

// ---------------------------------------------------------------------------
// porkbun_domain_nameservers
// ---------------------------------------------------------------------------

var (
	_ resource.Resource                = &nameserversResource{}
	_ resource.ResourceWithImportState = &nameserversResource{}
)

type nameserversResource struct{ baseResource }

type nameserversModel struct {
	ID          types.String `tfsdk:"id"`
	Domain      types.String `tfsdk:"domain"`
	Nameservers types.Set    `tfsdk:"nameservers"`
}

// NewDomainNameserversResource returns the porkbun_domain_nameservers resource.
func NewDomainNameserversResource() resource.Resource { return &nameserversResource{} }

func (r *nameserversResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_domain_nameservers"
}

func (r *nameserversResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "The nameservers of a domain at the registry. Destroying this resource leaves the nameservers as they are.",
		Attributes: map[string]schema.Attribute{
			"id":     idAttr("The domain."),
			"domain": domainAttr(),
			"nameservers": schema.SetAttribute{
				Required: true, ElementType: types.StringType,
				Description: "Nameserver host names. Order does not matter.",
			},
		},
	}
}

func (r *nameserversResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (r *nameserversResource) set(ctx context.Context, plan *nameserversModel, diags *diagsT) {
	ns := setToStrings(ctx, plan.Nameservers, diags)
	if diags.HasError() {
		return
	}
	warns, err := r.client.UpdateNameservers(plan.Domain.ValueString(), ns)
	if err != nil {
		diags.AddError("Failed to set nameservers", err.Error())
		return
	}
	addWarnings(diags, "nameservers", warns)
	plan.ID = plan.Domain
}

func (r *nameserversResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan nameserversModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.set(ctx, &plan, &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	}
}

func (r *nameserversResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var st nameserversModel
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	ns, err := r.client.GetNameservers(st.Domain.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Failed to read nameservers", err.Error())
		return
	}
	if !sameNameSet(setToStrings(ctx, st.Nameservers, &resp.Diagnostics), ns) {
		st.Nameservers = stringsToSet(ns)
	}
	st.ID = st.Domain
	resp.Diagnostics.Append(resp.State.Set(ctx, &st)...)
}

func (r *nameserversResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan nameserversModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.set(ctx, &plan, &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	}
}

func (r *nameserversResource) Delete(_ context.Context, _ resource.DeleteRequest, _ *resource.DeleteResponse) {
}

func (r *nameserversResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("domain"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("nameservers"), types.SetNull(types.StringType))...)
}

// ---------------------------------------------------------------------------
// porkbun_domain_auto_renew
// ---------------------------------------------------------------------------

var (
	_ resource.Resource                = &autoRenewResource{}
	_ resource.ResourceWithImportState = &autoRenewResource{}
)

type autoRenewResource struct{ baseResource }

type autoRenewModel struct {
	ID         types.String `tfsdk:"id"`
	Domain     types.String `tfsdk:"domain"`
	Enabled    types.Bool   `tfsdk:"enabled"`
	ExpireDate types.String `tfsdk:"expire_date"`
}

// NewDomainAutoRenewResource returns the porkbun_domain_auto_renew resource.
func NewDomainAutoRenewResource() resource.Resource { return &autoRenewResource{} }

func (r *autoRenewResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_domain_auto_renew"
}

func (r *autoRenewResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Whether a domain renews automatically. Turning it on needs a key with the `purchase` scope. " +
			"Destroying this resource leaves the setting as it is.",
		Attributes: map[string]schema.Attribute{
			"id":          idAttr("The domain."),
			"domain":      domainAttr(),
			"enabled":     schema.BoolAttribute{Required: true, Description: "true to renew automatically."},
			"expire_date": schema.StringAttribute{Computed: true, Description: "The domain's expiry date (UTC)."},
		},
	}
}

func (r *autoRenewResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (r *autoRenewResource) apply(ctx context.Context, plan *autoRenewModel, diags *diagsT) {
	d := plan.Domain.ValueString()
	if err := r.client.UpdateDomainAutoRenew(d, plan.Enabled.ValueBool()); err != nil {
		diags.AddError("Failed to set auto-renew", err.Error())
		return
	}
	dom, err := r.client.GetDomain(d)
	if err != nil {
		diags.AddError("Failed to read domain", err.Error())
		return
	}
	plan.ID = plan.Domain
	plan.ExpireDate = types.StringValue(dom.ExpireDate)
}

func (r *autoRenewResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan autoRenewModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.apply(ctx, &plan, &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	}
}

func (r *autoRenewResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var st autoRenewModel
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	dom, err := r.client.GetDomain(st.Domain.ValueString())
	if err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Failed to read domain", err.Error())
		return
	}
	st.ID = st.Domain
	st.Enabled = types.BoolValue(bool(dom.AutoRenew))
	st.ExpireDate = types.StringValue(dom.ExpireDate)
	resp.Diagnostics.Append(resp.State.Set(ctx, &st)...)
}

func (r *autoRenewResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan autoRenewModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.apply(ctx, &plan, &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	}
}

func (r *autoRenewResource) Delete(_ context.Context, _ resource.DeleteRequest, _ *resource.DeleteResponse) {
}

func (r *autoRenewResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("domain"), req.ID)...)
}

// ---------------------------------------------------------------------------
// porkbun_glue_record
// ---------------------------------------------------------------------------

var (
	_ resource.Resource                = &glueResource{}
	_ resource.ResourceWithImportState = &glueResource{}
)

type glueResource struct{ baseResource }

type glueModel struct {
	ID        types.String `tfsdk:"id"`
	Domain    types.String `tfsdk:"domain"`
	Subdomain types.String `tfsdk:"subdomain"`
	IPs       types.Set    `tfsdk:"ips"`
	Host      types.String `tfsdk:"host"`
}

// NewGlueRecordResource returns the porkbun_glue_record resource.
func NewGlueRecordResource() resource.Resource { return &glueResource{} }

func (r *glueResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_glue_record"
}

func (r *glueResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "A glue record (registry host object), e.g. ns1.example.com, for running your own nameservers under the domain.",
		Attributes: map[string]schema.Attribute{
			"id":     idAttr("<domain>/<subdomain>."),
			"domain": domainAttr(),
			"subdomain": schema.StringAttribute{
				Required: true, Description: "Host label only, e.g. \"ns1\".",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"ips": schema.SetAttribute{
				Required: true, ElementType: types.StringType,
				Description: "IPv4 and/or IPv6 addresses of the host.",
			},
			"host": idAttr("Full host name."),
		},
	}
}

func (r *glueResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (r *glueResource) find(m *glueModel) (*client.GlueRecord, error) {
	recs, err := r.client.ListGlue(m.Domain.ValueString())
	if err != nil {
		return nil, err
	}
	want := normName(m.Subdomain.ValueString() + "." + m.Domain.ValueString())
	for i := range recs {
		if normName(recs[i].Host) == want {
			return &recs[i], nil
		}
	}
	return nil, nil
}

func (r *glueResource) fill(ctx context.Context, m *glueModel, g *client.GlueRecord, diags *diagsT) {
	ips := append(append([]string{}, g.V4...), g.V6...)
	if !sameNameSet(setToStrings(ctx, m.IPs, diags), ips) {
		m.IPs = stringsToSet(ips)
	}
	m.Host = types.StringValue(g.Host)
	m.ID = types.StringValue(m.Domain.ValueString() + "/" + m.Subdomain.ValueString())
}

func (r *glueResource) write(ctx context.Context, plan *glueModel, create bool, diags *diagsT) {
	ips := setToStrings(ctx, plan.IPs, diags)
	if diags.HasError() {
		return
	}
	d, s := plan.Domain.ValueString(), plan.Subdomain.ValueString()
	var warns []string
	var err error
	if create {
		warns, err = r.client.CreateGlue(d, s, ips)
	} else {
		warns, err = r.client.UpdateGlue(d, s, ips)
	}
	if err != nil {
		diags.AddError("Failed to write glue record", err.Error())
		return
	}
	addWarnings(diags, "glue record", warns)
	g, err := r.find(plan)
	if err != nil || g == nil {
		diags.AddError("Failed to read glue record after write", fmt.Sprintf("%v", err))
		return
	}
	r.fill(ctx, plan, g, diags)
}

func (r *glueResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan glueModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.write(ctx, &plan, true, &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	}
}

func (r *glueResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var st glueModel
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	g, err := r.find(&st)
	if err != nil {
		resp.Diagnostics.AddError("Failed to read glue records", err.Error())
		return
	}
	if g == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	r.fill(ctx, &st, g, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &st)...)
}

func (r *glueResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan glueModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.write(ctx, &plan, false, &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	}
}

func (r *glueResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var st glueModel
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteGlue(st.Domain.ValueString(), st.Subdomain.ValueString()); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Failed to delete glue record", err.Error())
	}
}

func (r *glueResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	p := splitID(req.ID, 2, "<domain>/<subdomain>", &resp.Diagnostics)
	if p == nil {
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("domain"), p[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("subdomain"), p[1])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("ips"), types.SetNull(types.StringType))...)
}

// ---------------------------------------------------------------------------
// porkbun_url_forward
// ---------------------------------------------------------------------------

var (
	_ resource.Resource                = &urlForwardResource{}
	_ resource.ResourceWithImportState = &urlForwardResource{}
)

type urlForwardResource struct{ baseResource }

type urlForwardModel struct {
	ID           types.String `tfsdk:"id"`
	ForwardID    types.String `tfsdk:"forward_id"`
	Domain       types.String `tfsdk:"domain"`
	Subdomain    types.String `tfsdk:"subdomain"`
	Location     types.String `tfsdk:"location"`
	Type         types.String `tfsdk:"type"`
	RedirectType types.String `tfsdk:"redirect_type"`
	IncludePath  types.Bool   `tfsdk:"include_path"`
	Wildcard     types.Bool   `tfsdk:"wildcard"`
}

// NewURLForwardResource returns the porkbun_url_forward resource.
func NewURLForwardResource() resource.Resource { return &urlForwardResource{} }

func (r *urlForwardResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_url_forward"
}

func (r *urlForwardResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	rs := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	rb := []planmodifier.Bool{boolplanmodifier.RequiresReplace()}
	resp.Schema = schema.Schema{
		Description: "A URL forward (web redirect) on a domain or subdomain. Porkbun cannot edit forwards, so any change replaces it.",
		Attributes: map[string]schema.Attribute{
			"id":         idAttr("<domain>/<forward id>."),
			"forward_id": idAttr("Porkbun's id for the forward."),
			"domain":     domainAttr(),
			"subdomain": schema.StringAttribute{
				Optional: true, Computed: true, Default: stringdefault.StaticString(""),
				Description: "Subdomain to forward; empty for the domain itself.", PlanModifiers: rs,
			},
			"location": schema.StringAttribute{Required: true, Description: "Where to send visitors, e.g. \"https://example.net\".", PlanModifiers: rs},
			"type": schema.StringAttribute{
				Optional: true, Computed: true, Default: stringdefault.StaticString("temporary"),
				Description:   "\"temporary\" (302), \"permanent\" (301) or \"masked\" (frame).",
				Validators:    []validator.String{stringvalidator.OneOf("temporary", "permanent", "masked")},
				PlanModifiers: rs,
			},
			"redirect_type": schema.StringAttribute{
				Optional: true, Computed: true,
				Description:   "Exact redirect: \"301\", \"302\", \"307\" or \"masked\". Takes precedence over type when set.",
				Validators:    []validator.String{stringvalidator.OneOf("301", "302", "307", "masked")},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplaceIfConfigured(), stringplanmodifier.UseStateForUnknown()},
			},
			"include_path": schema.BoolAttribute{
				Optional: true, Computed: true, Default: booldefault.StaticBool(false),
				Description: "Append the requested path to the destination.", PlanModifiers: rb,
			},
			"wildcard": schema.BoolAttribute{
				Optional: true, Computed: true, Default: booldefault.StaticBool(false),
				Description: "Also forward every subdomain of this name.", PlanModifiers: rb,
			},
		},
	}
}

func (r *urlForwardResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (m *urlForwardModel) fill(f client.URLForward) {
	m.ForwardID = types.StringValue(string(f.ID))
	m.ID = types.StringValue(m.Domain.ValueString() + "/" + string(f.ID))
	m.Subdomain = keepIfEqualFold(m.Subdomain, f.Subdomain)
	if m.Location.IsNull() || strings.TrimSuffix(m.Location.ValueString(), "/") != strings.TrimSuffix(f.Location, "/") {
		m.Location = types.StringValue(f.Location)
	}
	if f.Type != "" {
		m.Type = types.StringValue(f.Type)
	}
	m.RedirectType = types.StringValue(string(f.RedirectType))
	m.IncludePath = types.BoolValue(bool(f.IncludePath))
	m.Wildcard = types.BoolValue(bool(f.Wildcard))
}

func (r *urlForwardResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan urlForwardModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	d := plan.Domain.ValueString()
	before, err := r.client.ListURLForwards(d)
	if err != nil {
		resp.Diagnostics.AddError("Failed to list URL forwards", err.Error())
		return
	}
	seen := map[string]bool{}
	for _, f := range before {
		seen[string(f.ID)] = true
	}
	in := client.URLForward{
		Subdomain:   plan.Subdomain.ValueString(),
		Location:    plan.Location.ValueString(),
		Type:        plan.Type.ValueString(),
		IncludePath: client.FlexBool(plan.IncludePath.ValueBool()),
		Wildcard:    client.FlexBool(plan.Wildcard.ValueBool()),
	}
	if !plan.RedirectType.IsNull() && !plan.RedirectType.IsUnknown() {
		in.RedirectType = client.FlexString(plan.RedirectType.ValueString())
	}
	warns, err := r.client.AddURLForward(d, in)
	if err != nil {
		resp.Diagnostics.AddError("Failed to add URL forward", err.Error())
		return
	}
	addWarnings(&resp.Diagnostics, "URL forward", warns)
	after, err := r.client.ListURLForwards(d)
	if err != nil {
		resp.Diagnostics.AddError("Failed to list URL forwards", err.Error())
		return
	}
	var found *client.URLForward
	for i := range after {
		f := after[i]
		if !seen[string(f.ID)] && strings.EqualFold(f.Subdomain, in.Subdomain) {
			found = &f
		}
	}
	if found == nil {
		resp.Diagnostics.AddError("URL forward not found after create",
			"Porkbun accepted the forward but it is not in the list; check the domain in the Porkbun UI.")
		return
	}
	plan.fill(*found)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *urlForwardResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var st urlForwardModel
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	all, err := r.client.ListURLForwards(st.Domain.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Failed to list URL forwards", err.Error())
		return
	}
	for _, f := range all {
		if string(f.ID) == st.ForwardID.ValueString() {
			st.fill(f)
			resp.Diagnostics.Append(resp.State.Set(ctx, &st)...)
			return
		}
	}
	resp.State.RemoveResource(ctx)
}

func (r *urlForwardResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan urlForwardModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *urlForwardResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var st urlForwardModel
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteURLForward(st.Domain.ValueString(), st.ForwardID.ValueString()); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Failed to delete URL forward", err.Error())
	}
}

func (r *urlForwardResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	p := splitID(req.ID, 2, "<domain>/<forward id>", &resp.Diagnostics)
	if p == nil {
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("domain"), p[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("forward_id"), p[1])...)
}

// ---------------------------------------------------------------------------
// porkbun_domain_contacts
// ---------------------------------------------------------------------------

var (
	_ resource.Resource                = &contactsResource{}
	_ resource.ResourceWithImportState = &contactsResource{}
)

type contactsResource struct{ baseResource }

type contactModel struct {
	FirstName        types.String `tfsdk:"first_name"`
	LastName         types.String `tfsdk:"last_name"`
	Organization     types.String `tfsdk:"organization"`
	Address1         types.String `tfsdk:"address1"`
	Address2         types.String `tfsdk:"address2"`
	Address3         types.String `tfsdk:"address3"`
	City             types.String `tfsdk:"city"`
	State            types.String `tfsdk:"state"`
	PostalCode       types.String `tfsdk:"postal_code"`
	Country          types.String `tfsdk:"country"`
	Phone            types.String `tfsdk:"phone"`
	PhoneCountryCode types.String `tfsdk:"phone_country_code"`
	Fax              types.String `tfsdk:"fax"`
	Email            types.String `tfsdk:"email"`
}

type contactsModel struct {
	ID                types.String  `tfsdk:"id"`
	Domain            types.String  `tfsdk:"domain"`
	Registrant        *contactModel `tfsdk:"registrant"`
	Admin             *contactModel `tfsdk:"admin"`
	Tech              *contactModel `tfsdk:"tech"`
	Billing           *contactModel `tfsdk:"billing"`
	AddressValidation types.String  `tfsdk:"address_validation"`
}

// NewDomainContactsResource returns the porkbun_domain_contacts resource.
func NewDomainContactsResource() resource.Resource { return &contactsResource{} }

func (r *contactsResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_domain_contacts"
}

func contactFieldNames() []string {
	return []string{"first_name", "last_name", "organization", "address1", "address2", "address3", "city", "state",
		"postal_code", "country", "phone", "phone_country_code", "fax", "email"}
}

func contactResourceAttrs(desc string) schema.SingleNestedAttribute {
	attrs := map[string]schema.Attribute{}
	for _, n := range contactFieldNames() {
		a := schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString("")}
		switch n {
		case "first_name", "last_name", "address1", "city", "postal_code", "country", "phone", "email":
			a = schema.StringAttribute{Required: true}
		}
		switch n {
		case "country":
			a.Description = "Two-letter country code, e.g. \"GB\"."
		case "phone":
			a.Description = "Phone number without the country code."
		case "phone_country_code":
			a.Description = "Phone country code without +, e.g. \"44\"."
		case "state":
			a.Description = "State or county. Porkbun stores the official name (\"NJ\" becomes \"New Jersey\"), so write the full name to avoid diffs."
		}
		attrs[n] = a
	}
	return schema.SingleNestedAttribute{Optional: true, Description: desc, Attributes: attrs}
}

func (r *contactsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "The WHOIS contacts of a domain. Only the roles you set are managed; the others keep their values. " +
			"A registrant name, organization or email change triggers Porkbun's owner-change notice. Destroying this resource leaves the contacts as they are.",
		Attributes: map[string]schema.Attribute{
			"id":         idAttr("The domain."),
			"domain":     domainAttr(),
			"registrant": contactResourceAttrs("Registrant (owner) contact."),
			"admin":      contactResourceAttrs("Administrative contact."),
			"tech":       contactResourceAttrs("Technical contact."),
			"billing":    contactResourceAttrs("Billing contact."),
			"address_validation": schema.StringAttribute{
				Optional:    true,
				Description: "What to do when Porkbun suggests a corrected address: \"use_as_entered\" or \"accept_suggestion\".",
				Validators:  []validator.String{stringvalidator.OneOf("use_as_entered", "accept_suggestion")},
			},
		},
	}
}

func (r *contactsResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (c *contactModel) toAPI() client.Contact {
	return client.Contact{
		FirstName: c.FirstName.ValueString(), LastName: c.LastName.ValueString(), Organization: c.Organization.ValueString(),
		Address1: c.Address1.ValueString(), Address2: c.Address2.ValueString(), Address3: c.Address3.ValueString(),
		City: c.City.ValueString(), State: c.State.ValueString(), PostalCode: c.PostalCode.ValueString(),
		Country: c.Country.ValueString(), Phone: c.Phone.ValueString(), PhoneCountryCode: c.PhoneCountryCode.ValueString(),
		Fax: c.Fax.ValueString(), Email: c.Email.ValueString(),
	}
}

func contactFromAPI(prior *contactModel, a client.Contact) *contactModel {
	if prior == nil {
		prior = &contactModel{}
	}
	k := keepIfEqualFold
	return &contactModel{
		FirstName: k(prior.FirstName, a.FirstName), LastName: k(prior.LastName, a.LastName),
		Organization: k(prior.Organization, a.Organization), Address1: k(prior.Address1, a.Address1),
		Address2: k(prior.Address2, a.Address2), Address3: k(prior.Address3, a.Address3), City: k(prior.City, a.City),
		State: k(prior.State, a.State), PostalCode: k(prior.PostalCode, a.PostalCode), Country: k(prior.Country, a.Country),
		Phone: k(prior.Phone, a.Phone), PhoneCountryCode: k(prior.PhoneCountryCode, a.PhoneCountryCode),
		Fax: k(prior.Fax, a.Fax), Email: k(prior.Email, a.Email),
	}
}

func (r *contactsResource) write(plan *contactsModel, diags *diagsT) {
	d := plan.Domain.ValueString()
	cur, err := r.client.GetContacts(d)
	if err != nil {
		diags.AddError("Failed to read contacts", err.Error())
		return
	}
	ct := *cur
	if plan.Registrant != nil {
		ct.Registrant = plan.Registrant.toAPI()
	}
	if plan.Admin != nil {
		ct.Admin = plan.Admin.toAPI()
	}
	if plan.Tech != nil {
		ct.Tech = plan.Tech.toAPI()
	}
	if plan.Billing != nil {
		ct.Billing = plan.Billing.toAPI()
	}
	warns, err := r.client.UpdateContacts(d, ct, plan.AddressValidation.ValueString())
	if err != nil {
		diags.AddError("Failed to update contacts", err.Error())
		return
	}
	addWarnings(diags, "contacts", warns)
	plan.ID = plan.Domain
}

func (r *contactsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan contactsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.write(&plan, &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	}
}

func (r *contactsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var st contactsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	cur, err := r.client.GetContacts(st.Domain.ValueString())
	if err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Failed to read contacts", err.Error())
		return
	}
	if st.Registrant != nil {
		st.Registrant = contactFromAPI(st.Registrant, cur.Registrant)
	}
	if st.Admin != nil {
		st.Admin = contactFromAPI(st.Admin, cur.Admin)
	}
	if st.Tech != nil {
		st.Tech = contactFromAPI(st.Tech, cur.Tech)
	}
	if st.Billing != nil {
		st.Billing = contactFromAPI(st.Billing, cur.Billing)
	}
	st.ID = st.Domain
	resp.Diagnostics.Append(resp.State.Set(ctx, &st)...)
}

func (r *contactsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan contactsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.write(&plan, &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	}
}

func (r *contactsResource) Delete(_ context.Context, _ resource.DeleteRequest, _ *resource.DeleteResponse) {
}

func (r *contactsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	cur, err := r.client.GetContacts(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Failed to read contacts", err.Error())
		return
	}
	st := contactsModel{
		ID: types.StringValue(req.ID), Domain: types.StringValue(req.ID),
		Registrant: contactFromAPI(nil, cur.Registrant), Admin: contactFromAPI(nil, cur.Admin),
		Tech: contactFromAPI(nil, cur.Tech), Billing: contactFromAPI(nil, cur.Billing),
		AddressValidation: types.StringNull(),
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &st)...)
}
