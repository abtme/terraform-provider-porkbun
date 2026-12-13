package provider

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/abtme/terraform-provider-porkbun/internal/client"
)

const paidNote = " COSTS MONEY: the provider must have allow_purchases = true, or the plan fails. cost_cents must be the exact price " +
	"(see the porkbun_pricing, porkbun_domain_availability and porkbun_hosting_plans data sources); a dry run checks it before anything is charged."

func newIdemKey() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return "tf-" + hex.EncodeToString(b)
}

// purchaseGate fails the plan when a resource that spends money is about to
// be created (or re-bought) while allow_purchases is off.
func purchaseGate(c *client.Client, what string, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse, buys bool) {
	if req.Plan.Raw.IsNull() || !buys {
		return
	}
	if c != nil && c.AllowPurchases {
		return
	}
	resp.Diagnostics.AddError("Purchases are turned off",
		what+" spends money. Set allow_purchases = true in the provider block (or PORKBUN_ALLOW_PURCHASES=true) to allow it.")
}

func costAttr() schema.Int64Attribute {
	return schema.Int64Attribute{
		Required: true, Description: "Exact price in US cents, e.g. 1099 for $10.99.",
		PlanModifiers: []planmodifier.Int64{int64planmodifier.RequiresReplace()},
	}
}

func boolRR(desc string, def bool) schema.BoolAttribute {
	return schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(def), Description: desc,
		PlanModifiers: []planmodifier.Bool{boolplanmodifier.RequiresReplace()}}
}

// buy runs a dry run, then the purchase, with one idempotency key.
func buy(c *client.Client, endpoint string, body client.Obj, diags *diagsT) *client.Purchase {
	dr, _, _, err := c.Buy(endpoint, "", body, true)
	if err != nil {
		diags.AddError("Dry run refused the purchase", err.Error())
		return nil
	}
	if dr != nil && !bool(dr.WouldSucceed) && dr.Message != "" {
		diags.AddError("Dry run says the purchase would fail", dr.Message)
		return nil
	}
	_, p, warns, err := c.Buy(endpoint, newIdemKey(), body, false)
	if err != nil {
		diags.AddError("Purchase failed", err.Error())
		return nil
	}
	addWarnings(diags, endpoint, warns)
	return p
}

// ---------------------------------------------------------------------------
// porkbun_domain_registration
// ---------------------------------------------------------------------------

var (
	_ resource.ResourceWithModifyPlan  = &registrationResource{}
	_ resource.ResourceWithImportState = &registrationResource{}
)

type registrationResource struct{ baseResource }

type registrationModel struct {
	ID           types.String `tfsdk:"id"`
	Domain       types.String `tfsdk:"domain"`
	CostCents    types.Int64  `tfsdk:"cost_cents"`
	AgreeToTerms types.Bool   `tfsdk:"agree_to_terms"`
	WhoisPrivacy types.Bool   `tfsdk:"whois_privacy"`
	OrderID      types.String `tfsdk:"order_id"`
	ExpireDate   types.String `tfsdk:"expire_date"`
	Status       types.String `tfsdk:"status"`
}

// NewDomainRegistrationResource returns porkbun_domain_registration.
func NewDomainRegistrationResource() resource.Resource { return &registrationResource{} }

func (r *registrationResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_domain_registration"
}

func (r *registrationResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Registers a domain at Porkbun for the registry minimum term (usually a year)." + paidNote +
			" Destroying this resource only removes it from Terraform: the domain stays registered (there is no refund). Import an existing domain to track it.",
		Attributes: map[string]schema.Attribute{
			"id":         idAttr("The domain."),
			"domain":     domainAttr(),
			"cost_cents": costAttr(),
			"agree_to_terms": schema.BoolAttribute{
				Required: true, Description: "Must be true: you agree to Porkbun's Domain Name Registration Agreement and terms.",
			},
			"whois_privacy": schema.BoolAttribute{Optional: true, Description: "Override the account's WHOIS privacy default for this registration.",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.RequiresReplace()}},
			"order_id":    idAttr("Porkbun order id."),
			"expire_date": schema.StringAttribute{Computed: true, Description: "Expiry date."},
			"status":      schema.StringAttribute{Computed: true, Description: "Domain status."},
		},
	}
}

func (r *registrationResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (r *registrationResource) ModifyPlan(_ context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	purchaseGate(r.client, "porkbun_domain_registration", req, resp, req.State.Raw.IsNull())
}

func (r *registrationResource) read(m *registrationModel) (bool, error) {
	d, err := r.client.GetDomain(m.Domain.ValueString())
	if err != nil {
		if client.IsNotFound(err) {
			return false, nil
		}
		return false, err
	}
	m.ExpireDate = types.StringValue(d.ExpireDate)
	m.Status = types.StringValue(d.Status)
	return true, nil
}

func (r *registrationResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan registrationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !plan.AgreeToTerms.ValueBool() {
		resp.Diagnostics.AddError("agree_to_terms is false", "Porkbun only registers a domain when you agree to its terms.")
		return
	}
	body := client.Obj{"cost": plan.CostCents.ValueInt64(), "agreeToTerms": "yes"}
	if known(plan.WhoisPrivacy) {
		body["whoisPrivacy"] = plan.WhoisPrivacy.ValueBool()
	}
	p := buy(r.client, "domain/create/"+client.Escape(plan.Domain.ValueString()), body, &resp.Diagnostics)
	if p == nil {
		return
	}
	plan.ID = plan.Domain
	plan.OrderID = types.StringValue(string(p.OrderID))
	plan.ExpireDate = types.StringValue(p.ExpirationDate)
	plan.Status = types.StringValue("")
	if _, err := r.read(&plan); err != nil {
		resp.Diagnostics.AddWarning("Registered, but could not read the domain back", err.Error())
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *registrationResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var st registrationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	ok, err := r.read(&st)
	if err != nil {
		resp.Diagnostics.AddError("Failed to read domain", err.Error())
		return
	}
	if !ok {
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &st)...)
}

func (r *registrationResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, st registrationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	plan.ID, plan.OrderID, plan.ExpireDate, plan.Status = st.ID, st.OrderID, st.ExpireDate, st.Status
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *registrationResource) Delete(_ context.Context, _ resource.DeleteRequest, resp *resource.DeleteResponse) {
	resp.Diagnostics.AddWarning("Domain not cancelled", "The domain stays registered at Porkbun; it was only removed from Terraform.")
}

func (r *registrationResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("domain"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("order_id"), "")...)
}

// ---------------------------------------------------------------------------
// porkbun_domain_renewal
// ---------------------------------------------------------------------------

var _ resource.ResourceWithModifyPlan = &renewalResource{}

type renewalResource struct{ baseResource }

type renewalModel struct {
	ID         types.String `tfsdk:"id"`
	Domain     types.String `tfsdk:"domain"`
	CostCents  types.Int64  `tfsdk:"cost_cents"`
	Triggers   types.Map    `tfsdk:"triggers"`
	OrderID    types.String `tfsdk:"order_id"`
	ExpireDate types.String `tfsdk:"expire_date"`
}

// NewDomainRenewalResource returns porkbun_domain_renewal.
func NewDomainRenewalResource() resource.Resource { return &renewalResource{} }

func (r *renewalResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_domain_renewal"
}

func (r *renewalResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Renews a domain once, for the registry minimum term, when created; change triggers to renew again. Porkbun refuses a renewal within 30 days of the last one." +
			paidNote + " Destroying it does nothing at Porkbun. For automatic yearly renewal use porkbun_domain_auto_renew instead.",
		Attributes: map[string]schema.Attribute{
			"id":         idAttr("<domain>/<order id>."),
			"domain":     domainAttr(),
			"cost_cents": costAttr(),
			"triggers": schema.MapAttribute{
				Optional: true, ElementType: types.StringType, Description: "Any change renews again (e.g. { year = \"2027\" }).",
				PlanModifiers: []planmodifier.Map{mapplanmodifier.RequiresReplace()},
			},
			"order_id":    idAttr("Porkbun order id."),
			"expire_date": idAttr("Expiry date after the renewal."),
		},
	}
}

func (r *renewalResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (r *renewalResource) ModifyPlan(_ context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	purchaseGate(r.client, "porkbun_domain_renewal", req, resp, req.State.Raw.IsNull())
}

func (r *renewalResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan renewalModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	d := plan.Domain.ValueString()
	p := buy(r.client, "domain/renew/"+client.Escape(d), client.Obj{"cost": plan.CostCents.ValueInt64()}, &resp.Diagnostics)
	if p == nil {
		return
	}
	plan.OrderID = types.StringValue(string(p.OrderID))
	plan.ExpireDate = types.StringValue(p.ExpirationDate)
	plan.ID = types.StringValue(d + "/" + string(p.OrderID))
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *renewalResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var st renewalModel
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &st)...)
}

func (r *renewalResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, st renewalModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	plan.ID, plan.OrderID, plan.ExpireDate = st.ID, st.OrderID, st.ExpireDate
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *renewalResource) Delete(_ context.Context, _ resource.DeleteRequest, _ *resource.DeleteResponse) {
}

// ---------------------------------------------------------------------------
// porkbun_domain_transfer
// ---------------------------------------------------------------------------

var _ resource.ResourceWithModifyPlan = &transferResource{}

type transferResource struct{ baseResource }

type transferModel struct {
	ID              types.String `tfsdk:"id"`
	Domain          types.String `tfsdk:"domain"`
	AuthCode        types.String `tfsdk:"auth_code"`
	CostCents       types.Int64  `tfsdk:"cost_cents"`
	HoldForDNS      types.Bool   `tfsdk:"hold_for_dns_setup"`
	Release         types.Bool   `tfsdk:"release"`
	CancelOnDestroy types.Bool   `tfsdk:"cancel_on_destroy"`
	OrderID         types.String `tfsdk:"order_id"`
	TransferID      types.String `tfsdk:"transfer_id"`
	Status          types.String `tfsdk:"status"`
}

// NewDomainTransferResource returns porkbun_domain_transfer.
func NewDomainTransferResource() resource.Resource { return &transferResource{} }

func (r *transferResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_domain_transfer"
}

func (r *transferResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Transfers a domain in to Porkbun (takes 5-7 days; .uk is not supported over the API)." + paidNote +
			" With hold_for_dns_setup the transfer is paid but held so you can build the DNS zone first (add porkbun_dns_record resources), then set release = true.",
		Attributes: map[string]schema.Attribute{
			"id":                 idAttr("The domain."),
			"domain":             domainAttr(),
			"auth_code":          schema.StringAttribute{Required: true, Sensitive: true, Description: "EPP auth code from the current registrar. Changing it sends the new code to the running transfer."},
			"cost_cents":         costAttr(),
			"hold_for_dns_setup": boolRR("Pay now but hold the transfer until release = true.", false),
			"release": schema.BoolAttribute{
				Optional: true, Computed: true, Default: booldefault.StaticBool(false),
				Description: "With hold_for_dns_setup: set to true to send the held transfer to the registry (only once the zone has records).",
			},
			"cancel_on_destroy": schema.BoolAttribute{
				Optional: true, Computed: true, Default: booldefault.StaticBool(false),
				Description: "Cancel the transfer (refunded when still possible) when this resource is destroyed. Off by default: destroying only forgets it.",
			},
			"order_id":    idAttr("Porkbun order id."),
			"transfer_id": idAttr("Porkbun transfer id."),
			"status":      schema.StringAttribute{Computed: true, Description: "Transfer status."},
		},
	}
}

func (r *transferResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (r *transferResource) ModifyPlan(_ context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	purchaseGate(r.client, "porkbun_domain_transfer", req, resp, req.State.Raw.IsNull())
}

func (r *transferResource) status(m *transferModel) {
	if t, err := r.client.GetTransfer(m.Domain.ValueString()); err == nil && t.Status != "" {
		m.Status = types.StringValue(t.Status)
	} else if m.Status.IsNull() || m.Status.IsUnknown() {
		m.Status = types.StringValue("")
	}
}

func (r *transferResource) release(m *transferModel, diags *diagsT) {
	d := m.Domain.ValueString()
	if err := r.client.DomainPost(d, "prepareTransfer", nil); err != nil {
		diags.AddError("Failed to prepare transfer", err.Error())
		return
	}
	if err := r.client.DomainPost(d, "startTransfer", nil); err != nil {
		diags.AddError("Failed to start transfer", err.Error())
	}
}

func (r *transferResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan transferModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	d := plan.Domain.ValueString()
	body := client.Obj{"authCode": plan.AuthCode.ValueString(), "cost": plan.CostCents.ValueInt64()}
	if plan.HoldForDNS.ValueBool() {
		body["holdForDnsSetup"] = true
	}
	p := buy(r.client, "domain/transfer/"+client.Escape(d), body, &resp.Diagnostics)
	if p == nil {
		return
	}
	plan.ID = plan.Domain
	plan.OrderID = types.StringValue(string(p.OrderID))
	plan.TransferID = types.StringValue(string(p.TransferID))
	if plan.HoldForDNS.ValueBool() && plan.Release.ValueBool() {
		r.release(&plan, &resp.Diagnostics)
	}
	r.status(&plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *transferResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var st transferModel
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.status(&st)
	resp.Diagnostics.Append(resp.State.Set(ctx, &st)...)
}

func (r *transferResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, st transferModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID, plan.OrderID, plan.TransferID, plan.Status = st.ID, st.OrderID, st.TransferID, st.Status
	if !plan.AuthCode.Equal(st.AuthCode) {
		err := r.client.DomainPost(plan.Domain.ValueString(), "updateTransferAuthCode", client.Obj{"authCode": plan.AuthCode.ValueString()})
		if err != nil {
			resp.Diagnostics.AddError("Failed to update auth code", err.Error())
			return
		}
	}
	if plan.HoldForDNS.ValueBool() && plan.Release.ValueBool() && !st.Release.ValueBool() {
		r.release(&plan, &resp.Diagnostics)
		if resp.Diagnostics.HasError() {
			return
		}
	}
	r.status(&plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *transferResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var st transferModel
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() || !st.CancelOnDestroy.ValueBool() {
		return
	}
	s := strings.ToUpper(st.Status.ValueString())
	if s == "COMPLETED" || s == "COMPLETE" || s == "SUCCESS" {
		return
	}
	if err := r.client.DomainPost(st.Domain.ValueString(), "cancelTransfer", nil); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Failed to cancel transfer", err.Error())
	}
}

// ---------------------------------------------------------------------------
// porkbun_hosting_plan
// ---------------------------------------------------------------------------

var (
	_ resource.ResourceWithModifyPlan  = &hostingPlanResource{}
	_ resource.ResourceWithImportState = &hostingPlanResource{}
)

type hostingPlanResource struct{ baseResource }

type hostingPlanModel struct {
	ID              types.String `tfsdk:"id"`
	Domain          types.String `tfsdk:"domain"`
	SKU             types.String `tfsdk:"sku"`
	CostCents       types.Int64  `tfsdk:"cost_cents"`
	AgreeNSChange   types.Bool   `tfsdk:"agree_to_nameserver_change"`
	CancelOnDestroy types.Bool   `tfsdk:"cancel_on_destroy"`
	Product         types.String `tfsdk:"product"`
	Status          types.String `tfsdk:"status"`
	ExpireDate      types.String `tfsdk:"expire_date"`
	Trial           types.Bool   `tfsdk:"trial"`
}

// NewHostingPlanResource returns porkbun_hosting_plan.
func NewHostingPlanResource() resource.Resource { return &hostingPlanResource{} }

func (r *hostingPlanResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_hosting_plan"
}

func (r *hostingPlanResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Buys a hosting plan (Secure Static Hosting, Cloud for WordPress or paid Link in Bio) for a domain. The first plan of a product on a domain starts with a 15-day free trial, then auto-renews at the plan price." +
			paidNote + " cost_cents is the plan's price from porkbun_hosting_plans. By default destroying only forgets the plan; set cancel_on_destroy to take the site down.",
		Attributes: map[string]schema.Attribute{
			"id":     idAttr("The domain."),
			"domain": domainAttr(),
			"sku": schema.StringAttribute{Required: true, Description: "Plan SKU from porkbun_hosting_plans, e.g. PIXIESECURESTATICM2.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}},
			"cost_cents":                 costAttr(),
			"agree_to_nameserver_change": boolRR("Allow Porkbun to switch the domain to its nameservers (needed when it is not on them).", false),
			"cancel_on_destroy": schema.BoolAttribute{
				Optional: true, Computed: true, Default: booldefault.StaticBool(false),
				Description: "Cancel the hosting (site taken down, no trial next time) when this resource is destroyed.",
			},
			"product":     schema.StringAttribute{Computed: true, Description: "Hosting product."},
			"status":      schema.StringAttribute{Computed: true, Description: "PENDING, ACTIVE..."},
			"expire_date": schema.StringAttribute{Computed: true, Description: "When the current term ends."},
			"trial":       schema.BoolAttribute{Computed: true, Description: "Still in the free trial."},
		},
	}
}

func (r *hostingPlanResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (r *hostingPlanResource) ModifyPlan(_ context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	purchaseGate(r.client, "porkbun_hosting_plan", req, resp, req.State.Raw.IsNull())
}

func (r *hostingPlanResource) read(m *hostingPlanModel) (bool, error) {
	h, err := r.client.GetHosting(m.Domain.ValueString())
	if err != nil {
		if client.IsNotFound(err) {
			return false, nil
		}
		return false, err
	}
	if h.Product == "" && h.Status == "" {
		return false, nil
	}
	m.Product = types.StringValue(h.Product)
	m.Status = types.StringValue(h.Status)
	m.ExpireDate = types.StringValue(h.ExpireDate)
	m.Trial = types.BoolValue(bool(h.IsTrial))
	return true, nil
}

func (r *hostingPlanResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan hostingPlanModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body := client.Obj{"sku": plan.SKU.ValueString(), "acknowledgedCost": plan.CostCents.ValueInt64(), "agreeToTerms": "yes"}
	if plan.AgreeNSChange.ValueBool() {
		body["agreeToNameserverChange"] = true
	}
	if buy(r.client, "hosting/create/"+client.Escape(plan.Domain.ValueString()), body, &resp.Diagnostics) == nil {
		return
	}
	plan.ID = plan.Domain
	if ok, err := r.read(&plan); err != nil || !ok {
		plan.Product, plan.Status, plan.ExpireDate, plan.Trial = types.StringValue(""), types.StringValue("PENDING"), types.StringValue(""), types.BoolValue(false)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *hostingPlanResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var st hostingPlanModel
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	ok, err := r.read(&st)
	if err != nil {
		resp.Diagnostics.AddError("Failed to read hosting", err.Error())
		return
	}
	if !ok {
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &st)...)
}

func (r *hostingPlanResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, st hostingPlanModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	plan.ID, plan.Product, plan.Status, plan.ExpireDate, plan.Trial = st.ID, st.Product, st.Status, st.ExpireDate, st.Trial
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *hostingPlanResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var st hostingPlanModel
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !st.CancelOnDestroy.ValueBool() {
		resp.Diagnostics.AddWarning("Hosting not cancelled", "The plan keeps running and renewing; it was only removed from Terraform.")
		return
	}
	d := st.Domain.ValueString()
	if err := r.client.HostingPost(d, "delete", client.Obj{"confirm": d}); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Failed to cancel hosting", err.Error())
	}
}

func (r *hostingPlanResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	p := splitID(req.ID, 3, "<domain>/<sku>/<cost cents>", &resp.Diagnostics)
	if p == nil {
		return
	}
	var cents int64
	if _, err := fmt.Sscan(p[2], &cents); err != nil {
		resp.Diagnostics.AddError("Invalid cost", p[2])
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("domain"), p[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), p[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("sku"), p[1])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("cost_cents"), cents)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("agree_to_nameserver_change"), false)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("cancel_on_destroy"), false)...)
}

// ---------------------------------------------------------------------------
// porkbun_mailbox
// ---------------------------------------------------------------------------

var _ resource.ResourceWithModifyPlan = &mailboxResource{}

type mailboxResource struct{ baseResource }

type mailboxModel struct {
	ID                types.String `tfsdk:"id"`
	Domain            types.String `tfsdk:"domain"`
	Address           types.String `tfsdk:"address"`
	MailboxID         types.Int64  `tfsdk:"mailbox_id"`
	CostCents         types.Int64  `tfsdk:"cost_cents"`
	Password          types.String `tfsdk:"password"`
	ConfirmDNSChanges types.Bool   `tfsdk:"confirm_dns_changes"`
	Status            types.String `tfsdk:"status"`
	Expires           types.String `tfsdk:"expires"`
	Trial             types.Bool   `tfsdk:"trial"`
}

// NewMailboxResource returns porkbun_mailbox.
func NewMailboxResource() resource.Resource { return &mailboxResource{} }

func (r *mailboxResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_mailbox"
}

func (r *mailboxResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "An email hosting mailbox. Without cost_cents it sets up a mailbox that is already paid for, or the free trial mailbox that comes with a registration (free). " +
			"With cost_cents it buys a new one ($36 a year, auto-renewing)." + paidNote +
			" Porkbun puts its MX and SPF records in place. The API cannot delete a mailbox: destroying only forgets it. To change the password later use porkbun_email_password.",
		Attributes: map[string]schema.Attribute{
			"id":     idAttr("The full address."),
			"domain": domainAttr(),
			"address": schema.StringAttribute{Required: true, Description: "Local part (\"me\") or the full address.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}},
			"mailbox_id": schema.Int64Attribute{Optional: true, Description: "Which waiting (paid or trial) mailbox to set up; the first one when unset.",
				PlanModifiers: []planmodifier.Int64{int64planmodifier.RequiresReplace()}},
			"cost_cents": schema.Int64Attribute{Optional: true, Description: "Set to buy a new mailbox: its exact price in cents (3600).",
				PlanModifiers: []planmodifier.Int64{int64planmodifier.RequiresReplace()}},
			"password": schema.StringAttribute{
				Optional: true, Computed: true, Sensitive: true,
				Description:   "Initial password (12-72 bytes, upper and lower case, a number and a symbol). Generated and stored here when unset.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplaceIfConfigured(), stringplanmodifier.UseStateForUnknown()},
			},
			"confirm_dns_changes": boolRR("Allow replacing another mail service's MX or rewriting SPF.", false),
			"status":              schema.StringAttribute{Computed: true, Description: "Mailbox status."},
			"expires":             schema.StringAttribute{Computed: true, Description: "Paid until."},
			"trial":               schema.BoolAttribute{Computed: true, Description: "Free trial mailbox."},
		},
	}
}

func (r *mailboxResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (r *mailboxResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if !req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	var cost types.Int64
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("cost_cents"), &cost)...)
	purchaseGate(r.client, "porkbun_mailbox with cost_cents", req, resp, !cost.IsNull())
}

func fullAddress(addr, domain string) string {
	if strings.Contains(addr, "@") {
		return strings.ToLower(addr)
	}
	return strings.ToLower(addr + "@" + domain)
}

func (r *mailboxResource) read(m *mailboxModel) (bool, error) {
	all, err := r.client.ListMailboxes(m.Domain.ValueString())
	if err != nil {
		return false, err
	}
	want := fullAddress(m.Address.ValueString(), m.Domain.ValueString())
	for _, mb := range all {
		if strings.EqualFold(mb.Address, want) {
			m.Status = types.StringValue(mb.Status)
			m.Expires = types.StringValue(mb.Expires)
			m.Trial = types.BoolValue(bool(mb.Trial))
			return true, nil
		}
	}
	return false, nil
}

func (r *mailboxResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan mailboxModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	d := plan.Domain.ValueString()
	body := client.Obj{"address": plan.Address.ValueString()}
	if known(plan.Password) {
		body["password"] = plan.Password.ValueString()
	}
	if plan.ConfirmDNSChanges.ValueBool() {
		body["confirmDnsChanges"] = true
	}
	var p *client.Purchase
	if known(plan.CostCents) {
		body["cost"] = plan.CostCents.ValueInt64()
		body["agreeToTerms"] = "yes"
		p = buy(r.client, "email/createMailbox/"+client.Escape(d), body, &resp.Diagnostics)
	} else {
		if known(plan.MailboxID) {
			body["mailboxId"] = plan.MailboxID.ValueInt64()
		}
		var got client.Purchase
		warns, err := r.client.Post("email/setupMailbox/"+client.Escape(d), body, &got)
		if err != nil {
			resp.Diagnostics.AddError("Failed to set up mailbox", err.Error())
			return
		}
		addWarnings(&resp.Diagnostics, "mailbox", warns)
		p = &got
	}
	if p == nil {
		return
	}
	if !known(plan.Password) {
		plan.Password = types.StringValue(p.Password)
	}
	plan.ID = types.StringValue(fullAddress(plan.Address.ValueString(), d))
	plan.Status, plan.Expires, plan.Trial = types.StringValue(""), types.StringValue(""), types.BoolValue(false)
	if _, err := r.read(&plan); err != nil {
		resp.Diagnostics.AddWarning("Mailbox made, but could not read it back", err.Error())
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *mailboxResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var st mailboxModel
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	ok, err := r.read(&st)
	if err != nil {
		resp.Diagnostics.AddError("Failed to list mailboxes", err.Error())
		return
	}
	if !ok {
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &st)...)
}

func (r *mailboxResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, st mailboxModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	plan.ID, plan.Status, plan.Expires, plan.Trial = st.ID, st.Status, st.Expires, st.Trial
	if !known(plan.Password) {
		plan.Password = st.Password
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *mailboxResource) Delete(_ context.Context, _ resource.DeleteRequest, resp *resource.DeleteResponse) {
	resp.Diagnostics.AddWarning("Mailbox not deleted", "Porkbun's API cannot delete a mailbox; it was only removed from Terraform.")
}

// ---------------------------------------------------------------------------
// porkbun_closeout_purchase
// ---------------------------------------------------------------------------

var _ resource.ResourceWithModifyPlan = &closeoutResource{}

type closeoutResource struct{ baseResource }

type closeoutModel struct {
	ID        types.String `tfsdk:"id"`
	Domain    types.String `tfsdk:"domain"`
	CostCents types.Int64  `tfsdk:"cost_cents"`
	OrderID   types.String `tfsdk:"order_id"`
}

// NewCloseoutPurchaseResource returns porkbun_closeout_purchase.
func NewCloseoutPurchaseResource() resource.Resource { return &closeoutResource{} }

func (r *closeoutResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_closeout_purchase"
}

func (r *closeoutResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Buys an expired domain from Porkbun's closeout list (price includes the first renewal)." + paidNote +
			" cost_cents is the totalPrice porkbun_api_request shows for closeout/get/<domain>. Destroying only forgets it; manage the domain with the other resources.",
		Attributes: map[string]schema.Attribute{
			"id":         idAttr("The domain."),
			"domain":     domainAttr(),
			"cost_cents": costAttr(),
			"order_id":   idAttr("Porkbun order id."),
		},
	}
}

func (r *closeoutResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (r *closeoutResource) ModifyPlan(_ context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	purchaseGate(r.client, "porkbun_closeout_purchase", req, resp, req.State.Raw.IsNull())
}

func (r *closeoutResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan closeoutModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	p := buy(r.client, "closeout/buy/"+client.Escape(plan.Domain.ValueString()), client.Obj{"cost": plan.CostCents.ValueInt64()}, &resp.Diagnostics)
	if p == nil {
		return
	}
	plan.ID = plan.Domain
	plan.OrderID = types.StringValue(string(p.OrderID))
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *closeoutResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var st closeoutModel
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &st)...)
}

func (r *closeoutResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, st closeoutModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	plan.ID, plan.OrderID = st.ID, st.OrderID
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *closeoutResource) Delete(_ context.Context, _ resource.DeleteRequest, _ *resource.DeleteResponse) {
}

// ---------------------------------------------------------------------------
// porkbun_account_auto_topup
// ---------------------------------------------------------------------------

var (
	_ resource.ResourceWithModifyPlan  = &topupResource{}
	_ resource.ResourceWithImportState = &topupResource{}
)

type topupResource struct{ baseResource }

type topupModel struct {
	ID             types.String `tfsdk:"id"`
	Enabled        types.Bool   `tfsdk:"enabled"`
	ThresholdCents types.Int64  `tfsdk:"threshold_cents"`
	AmountCents    types.Int64  `tfsdk:"amount_cents"`
	EffectiveCents types.Int64  `tfsdk:"effective_amount_cents"`
	CardOnFile     types.Bool   `tfsdk:"payment_method_on_file"`
}

// NewAccountAutoTopupResource returns porkbun_account_auto_topup.
func NewAccountAutoTopupResource() resource.Resource { return &topupResource{} }

func (r *topupResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_account_auto_topup"
}

func (r *topupResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	ci := func(desc string) schema.Int64Attribute {
		return schema.Int64Attribute{Optional: true, Computed: true, Description: desc,
			PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()}}
	}
	resp.Schema = schema.Schema{
		Description: "The account's auto top-up: when credit falls below the threshold, Porkbun charges the saved card. One per account. " +
			"Turning it on needs allow_purchases = true. Destroying this resource leaves the setting as it is.",
		Attributes: map[string]schema.Attribute{
			"id":                     idAttr("Always \"account\"."),
			"enabled":                schema.BoolAttribute{Required: true, Description: "Charge the card automatically."},
			"threshold_cents":        ci("Top up when credit falls below this many cents."),
			"amount_cents":           ci("Cents to add each time."),
			"effective_amount_cents": schema.Int64Attribute{Computed: true, Description: "What a top-up actually adds."},
			"payment_method_on_file": schema.BoolAttribute{Computed: true, Description: "A card is saved."},
		},
	}
}

func (r *topupResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (r *topupResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return
	}
	var on, was types.Bool
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("enabled"), &on)...)
	if !req.State.Raw.IsNull() {
		resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("enabled"), &was)...)
	}
	purchaseGate(r.client, "Turning on auto top-up", req, resp, on.ValueBool() && !was.ValueBool())
}

func (m *topupModel) fill(t *client.AutoTopup) {
	m.ID = types.StringValue("account")
	m.Enabled = types.BoolValue(bool(t.Enabled))
	m.ThresholdCents = types.Int64Value(t.Threshold.Int64())
	m.AmountCents = types.Int64Value(t.Amount.Int64())
	m.EffectiveCents = types.Int64Value(t.EffectiveAmount.Int64())
	m.CardOnFile = types.BoolValue(bool(t.PaymentMethodOnFile))
}

func (r *topupResource) apply(ctx context.Context, plan *topupModel, diags *diagsT) {
	t, warns, err := r.client.SetAutoTopup(plan.Enabled.ValueBool(), plan.ThresholdCents.ValueInt64(), plan.AmountCents.ValueInt64())
	if err != nil {
		diags.AddError("Failed to set auto top-up", err.Error())
		return
	}
	addWarnings(diags, "auto top-up", warns)
	if t.Threshold == "" {
		if t, err = r.client.GetAutoTopup(); err != nil {
			diags.AddError("Failed to read auto top-up", err.Error())
			return
		}
	}
	plan.fill(t)
}

func (r *topupResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan topupModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	r.apply(ctx, &plan, &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	}
}

func (r *topupResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var st topupModel
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	t, err := r.client.GetAutoTopup()
	if err != nil {
		resp.Diagnostics.AddError("Failed to read auto top-up", err.Error())
		return
	}
	st.fill(t)
	resp.Diagnostics.Append(resp.State.Set(ctx, &st)...)
}

func (r *topupResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan topupModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	r.apply(ctx, &plan, &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	}
}

func (r *topupResource) Delete(_ context.Context, _ resource.DeleteRequest, _ *resource.DeleteResponse) {
}

func (r *topupResource) ImportState(ctx context.Context, _ resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), "account")...)
}
