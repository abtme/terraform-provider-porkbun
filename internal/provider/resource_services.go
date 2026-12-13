package provider

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/abtme/terraform-provider-porkbun/internal/client"
)

func known(v attr.Value) bool { return !v.IsNull() && !v.IsUnknown() }

// ---------------------------------------------------------------------------
// porkbun_email_forward
// ---------------------------------------------------------------------------

var (
	_ resource.Resource                = &emailForwardResource{}
	_ resource.ResourceWithImportState = &emailForwardResource{}
)

type emailForwardResource struct{ baseResource }

type emailForwardModel struct {
	ID                types.String `tfsdk:"id"`
	Domain            types.String `tfsdk:"domain"`
	Address           types.String `tfsdk:"address"`
	ForwardTo         types.String `tfsdk:"forward_to"`
	ConfirmDNSChanges types.Bool   `tfsdk:"confirm_dns_changes"`
	Email             types.String `tfsdk:"email"`
}

// NewEmailForwardResource returns the porkbun_email_forward resource.
func NewEmailForwardResource() resource.Resource { return &emailForwardResource{} }

func (r *emailForwardResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_email_forward"
}

func (r *emailForwardResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	rs := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	resp.Schema = schema.Schema{
		Description: "Free email forwarding of one address at the domain to another mailbox. Porkbun adds its MX records and SPF include at the apex.",
		Attributes: map[string]schema.Attribute{
			"id":         idAttr("<domain>/<local part>/<forward_to>."),
			"domain":     domainAttr(),
			"address":    schema.StringAttribute{Required: true, Description: "Local part, e.g. \"info\" for info@example.com.", PlanModifiers: rs},
			"forward_to": schema.StringAttribute{Required: true, Description: "Destination address.", PlanModifiers: rs},
			"confirm_dns_changes": schema.BoolAttribute{
				Optional: true, Computed: true, Default: booldefault.StaticBool(false),
				Description:   "Allow Porkbun to delete other apex MX records or rewrite the SPF record. Without it, such a change is refused.",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"email": idAttr("Full forwarded address."),
		},
	}
}

func (r *emailForwardResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func localPart(a string) string {
	if i := strings.Index(a, "@"); i >= 0 {
		return a[:i]
	}
	return a
}

func (r *emailForwardResource) find(m *emailForwardModel) (*client.EmailForward, error) {
	all, err := r.client.ListEmailForwards(m.Domain.ValueString())
	if err != nil {
		return nil, err
	}
	for i := range all {
		if strings.EqualFold(localPart(all[i].Address), localPart(m.Address.ValueString())) &&
			strings.EqualFold(all[i].ForwardTo, m.ForwardTo.ValueString()) {
			return &all[i], nil
		}
	}
	return nil, nil
}

func (m *emailForwardModel) setIDs() {
	m.ID = types.StringValue(m.Domain.ValueString() + "/" + localPart(m.Address.ValueString()) + "/" + m.ForwardTo.ValueString())
	m.Email = types.StringValue(localPart(m.Address.ValueString()) + "@" + m.Domain.ValueString())
}

func (r *emailForwardResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan emailForwardModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	warns, err := r.client.AddEmailForward(plan.Domain.ValueString(), localPart(plan.Address.ValueString()),
		plan.ForwardTo.ValueString(), plan.ConfirmDNSChanges.ValueBool())
	if err != nil {
		resp.Diagnostics.AddError("Failed to add email forward", err.Error())
		return
	}
	addWarnings(&resp.Diagnostics, "email forward", warns)
	plan.setIDs()
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *emailForwardResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var st emailForwardModel
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	f, err := r.find(&st)
	if err != nil {
		resp.Diagnostics.AddError("Failed to list email forwards", err.Error())
		return
	}
	if f == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	if st.ConfirmDNSChanges.IsNull() {
		st.ConfirmDNSChanges = types.BoolValue(false)
	}
	st.setIDs()
	resp.Diagnostics.Append(resp.State.Set(ctx, &st)...)
}

func (r *emailForwardResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan emailForwardModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *emailForwardResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var st emailForwardModel
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.DeleteEmailForward(st.Domain.ValueString(), localPart(st.Address.ValueString()), st.ForwardTo.ValueString())
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Failed to delete email forward", err.Error())
	}
}

func (r *emailForwardResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	p := splitID(req.ID, 3, "<domain>/<local part>/<forward_to>", &resp.Diagnostics)
	if p == nil {
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("domain"), p[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("address"), p[1])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("forward_to"), p[2])...)
}

// ---------------------------------------------------------------------------
// porkbun_webhook
// ---------------------------------------------------------------------------

var (
	_ resource.Resource                = &webhookResource{}
	_ resource.ResourceWithImportState = &webhookResource{}
)

type webhookResource struct{ baseResource }

type webhookModel struct {
	ID      types.String `tfsdk:"id"`
	URL     types.String `tfsdk:"url"`
	Events  types.Set    `tfsdk:"events"`
	Enabled types.Bool   `tfsdk:"enabled"`
	Secret  types.String `tfsdk:"secret"`
	Created types.String `tfsdk:"create_date"`
	Rotate  types.String `tfsdk:"rotate_secret_trigger"`
}

// NewWebhookResource returns the porkbun_webhook resource.
func NewWebhookResource() resource.Resource { return &webhookResource{} }

func (r *webhookResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_webhook"
}

func (r *webhookResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "A webhook endpoint that Porkbun calls on account events. Use the porkbun_webhook_event_types data source for event names.",
		Attributes: map[string]schema.Attribute{
			"id":  idAttr("Endpoint id."),
			"url": schema.StringAttribute{Required: true, Description: "HTTPS URL Porkbun posts events to."},
			"events": schema.SetAttribute{
				Optional: true, Computed: true, ElementType: types.StringType,
				Description:   "Event types to send. Unset means every event.",
				PlanModifiers: []planmodifier.Set{setplanmodifier.UseStateForUnknown()},
			},
			"enabled": schema.BoolAttribute{
				Optional: true, Computed: true, Default: booldefault.StaticBool(true),
				Description: "false disables the endpoint (status DISABLED) without deleting it.",
			},
			"secret": schema.StringAttribute{
				Computed: true, Sensitive: true, Description: "Signing secret for verifying deliveries.",
				PlanModifiers: []planmodifier.String{secretPlan{}},
			},
			"create_date": idAttr("When the endpoint was created."),
			"rotate_secret_trigger": schema.StringAttribute{
				Optional:    true,
				Description: "Change this value (e.g. to a date) to have Porkbun generate a new signing secret. Deliveries are signed with the new secret at once.",
			},
		},
	}
}

func (r *webhookResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (m *webhookModel) fill(w *client.Webhook) {
	m.ID = types.StringValue(string(w.ID))
	m.URL = types.StringValue(w.URL)
	m.Events = stringsToSet(w.Events)
	m.Enabled = types.BoolValue(!strings.EqualFold(w.Status, "DISABLED"))
	if w.Secret != "" {
		m.Secret = types.StringValue(w.Secret)
	} else if m.Secret.IsUnknown() || m.Secret.IsNull() {
		m.Secret = types.StringValue("")
	}
	m.Created = types.StringValue(w.CreateDate)
}

func status(enabled bool) string {
	if enabled {
		return "ACTIVE"
	}
	return "DISABLED"
}

func (r *webhookResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan webhookModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	w, err := r.client.CreateWebhook(plan.URL.ValueString(), setToStrings(ctx, plan.Events, &resp.Diagnostics))
	if err != nil {
		resp.Diagnostics.AddError("Failed to create webhook", err.Error())
		return
	}
	if !plan.Enabled.ValueBool() {
		secret := w.Secret
		if w, err = r.client.UpdateWebhook(string(w.ID), w.URL, w.Events, "DISABLED"); err != nil {
			resp.Diagnostics.AddError("Failed to disable webhook", err.Error())
			return
		}
		if w.Secret == "" {
			w.Secret = secret
		}
	}
	plan.fill(w)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *webhookResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var st webhookModel
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	w, err := r.client.GetWebhook(st.ID.ValueString())
	if err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Failed to read webhook", err.Error())
		return
	}
	st.fill(w)
	resp.Diagnostics.Append(resp.State.Set(ctx, &st)...)
}

func (r *webhookResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, st webhookModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	events := setToStrings(ctx, plan.Events, &resp.Diagnostics)
	if events == nil {
		events = []string{}
	}
	w, err := r.client.UpdateWebhook(st.ID.ValueString(), plan.URL.ValueString(), events, status(plan.Enabled.ValueBool()))
	if err != nil {
		resp.Diagnostics.AddError("Failed to update webhook", err.Error())
		return
	}
	plan.Secret = st.Secret
	plan.fill(w)
	if !plan.Rotate.Equal(st.Rotate) && known(plan.Rotate) {
		rw, err := r.client.RotateWebhookSecret(st.ID.ValueString())
		if err != nil {
			resp.Diagnostics.AddError("Failed to rotate webhook secret", err.Error())
			return
		}
		plan.Secret = types.StringValue(rw.Secret)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *webhookResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var st webhookModel
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteWebhook(st.ID.ValueString()); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Failed to delete webhook", err.Error())
	}
}

func (r *webhookResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// ---------------------------------------------------------------------------
// porkbun_linkinbio_page
// ---------------------------------------------------------------------------

var (
	_ resource.Resource                = &linkInBioPageResource{}
	_ resource.ResourceWithImportState = &linkInBioPageResource{}
)

type linkInBioPageResource struct{ baseResource }

type linkInBioPageModel struct {
	ID                      types.String `tfsdk:"id"`
	Domain                  types.String `tfsdk:"domain"`
	AgreeToNameserverChange types.Bool   `tfsdk:"agree_to_nameserver_change"`
	Title                   types.String `tfsdk:"title"`
	Bio                     types.String `tfsdk:"bio"`
	AvatarBase64            types.String `tfsdk:"avatar_base64"`
	AvatarURL               types.String `tfsdk:"avatar_url"`
	SocialsLocation         types.String `tfsdk:"socials_location"`
	Socials                 types.Map    `tfsdk:"socials"`
	Preset                  types.String `tfsdk:"preset"`
	FontFamily              types.String `tfsdk:"font_family"`
	ButtonStyle             types.String `tfsdk:"button_style"`
	Radius                  types.Int64  `tfsdk:"radius"`
	PageBackgroundMode      types.String `tfsdk:"page_background_mode"`
	TextAlign               types.String `tfsdk:"text_align"`
	PageBackgroundColor     types.String `tfsdk:"page_background_color"`
	PageBackgroundColor2    types.String `tfsdk:"page_background_color2"`
	PageColor               types.String `tfsdk:"page_color"`
	BoxBackgroundColor      types.String `tfsdk:"box_background_color"`
	BorderColor             types.String `tfsdk:"border_color"`
	SensitiveContent        types.String `tfsdk:"sensitive_content"`
	Analytics               types.Map    `tfsdk:"analytics"`
	URL                     types.String `tfsdk:"url"`
	Status                  types.String `tfsdk:"status"`
}

// NewLinkInBioPageResource returns the porkbun_linkinbio_page resource.
func NewLinkInBioPageResource() resource.Resource { return &linkInBioPageResource{} }

func (r *linkInBioPageResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_linkinbio_page"
}

func (r *linkInBioPageResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	str := func(desc string, valid ...string) schema.StringAttribute {
		a := schema.StringAttribute{
			Optional: true, Computed: true, Description: desc,
			PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		}
		if len(valid) > 0 {
			a.Validators = []validator.String{stringvalidator.OneOf(valid...)}
		}
		return a
	}
	mp := func(desc string) schema.MapAttribute {
		return schema.MapAttribute{
			Optional: true, Computed: true, ElementType: types.StringType, Description: desc,
			PlanModifiers: []planmodifier.Map{mapplanmodifier.UseStateForUnknown()},
		}
	}
	resp.Schema = schema.Schema{
		Description: "A Link in Bio page served on the domain (the free plan, or a paid plan already bought). " +
			"Creating it turns the free page on if the domain has none, or adopts the existing page. " +
			"Porkbun has no API to turn a page off, so destroying this resource only stops managing it. Links are managed with porkbun_linkinbio_link.",
		Attributes: map[string]schema.Attribute{
			"id":     idAttr("The domain."),
			"domain": domainAttr(),
			"agree_to_nameserver_change": schema.BoolAttribute{
				Optional: true, Description: "Allow Porkbun to switch the domain to its nameservers when turning the page on.",
			},
			"title": str("Page title."),
			"bio":   str("Short bio under the title."),
			"avatar_base64": schema.StringAttribute{
				Optional: true, Description: "Avatar image, base64 JPEG or PNG (or a data: URL). Write-only: changes are sent, the image is not read back.",
			},
			"avatar_url":             schema.StringAttribute{Computed: true, Description: "URL of the current avatar."},
			"socials_location":       str("Where the social icons sit: \"top\" or \"bottom\".", "top", "bottom"),
			"socials":                mp("Social profiles by network (email, instagram, facebook, tiktok, youtube, twitter, linkedin): a handle or profile URL."),
			"preset":                 str("Theme preset: classic, ocean, midnight, paper, forest, sunset.", "classic", "ocean", "midnight", "paper", "forest", "sunset"),
			"font_family":            str("inter, poppins, lora, mono or serif.", "inter", "poppins", "lora", "mono", "serif"),
			"button_style":           str("classic, pill, floating or hardShadow.", "classic", "pill", "floating", "hardShadow"),
			"radius":                 schema.Int64Attribute{Optional: true, Computed: true, Description: "Button corner radius.", PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()}},
			"page_background_mode":   str("solid or gradient.", "solid", "gradient"),
			"text_align":             str("left, center or right.", "left", "center", "right"),
			"page_background_color":  str("Background colour, e.g. \"#ffffff\"."),
			"page_background_color2": str("Second background colour for gradients."),
			"page_color":             str("Text colour."),
			"box_background_color":   str("Button background colour."),
			"border_color":           str("Button border colour."),
			"sensitive_content":      str("Age gate: generic, 18, 21 or 25.", "generic", "18", "21", "25"),
			"analytics":              mp("Analytics ids (paid plans), e.g. googleAnalyticsId, facebookPixelId."),
			"url":                    schema.StringAttribute{Computed: true, Description: "Public URL of the page."},
			"status":                 schema.StringAttribute{Computed: true, Description: "Page status."},
		},
	}
}

func (r *linkInBioPageResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func nonEmpty(m map[string]string, skip ...string) map[string]string {
	out := map[string]string{}
	for k, v := range m {
		if v == "" {
			continue
		}
		drop := false
		for _, s := range skip {
			if k == s {
				drop = true
			}
		}
		if !drop {
			out[k] = v
		}
	}
	return out
}

func (m *linkInBioPageModel) fill(p *client.LinkInBio) {
	m.ID = m.Domain
	m.Title = types.StringValue(p.Profile.Title)
	m.Bio = types.StringValue(p.Profile.Bio)
	m.AvatarURL = types.StringValue(p.Profile.AvatarURL)
	loc := p.Socials["location"]
	m.SocialsLocation = types.StringValue(loc)
	m.Socials = stringMap(nonEmpty(p.Socials, "location"))
	a := p.Appearance
	m.Preset = types.StringValue(a.Preset)
	m.FontFamily = types.StringValue(a.FontFamily)
	m.ButtonStyle = types.StringValue(a.ButtonStyle)
	m.Radius = types.Int64Value(a.Radius.Int64())
	m.PageBackgroundMode = types.StringValue(a.PageBackgroundMode)
	m.TextAlign = types.StringValue(a.TextAlign)
	m.PageBackgroundColor = keepIfEqualFold(m.PageBackgroundColor, a.PageBackgroundColor)
	m.PageBackgroundColor2 = keepIfEqualFold(m.PageBackgroundColor2, a.PageBackgroundColor2)
	m.PageColor = keepIfEqualFold(m.PageColor, a.PageColor)
	m.BoxBackgroundColor = keepIfEqualFold(m.BoxBackgroundColor, a.BoxBackgroundColor)
	m.BorderColor = keepIfEqualFold(m.BorderColor, a.BorderColor)
	m.SensitiveContent = types.StringValue(string(p.Settings.SensitiveContent))
	m.Analytics = stringMap(nonEmpty(p.Settings.Analytics))
	m.URL = types.StringValue(p.URL)
	m.Status = types.StringValue(p.Status)
}

// push sends every setting that differs between plan and prior (prior may
// be nil on create, when every known plan value is sent).
func (r *linkInBioPageResource) push(ctx context.Context, plan, prior *linkInBioPageModel, diags *diagsT) {
	d := plan.Domain.ValueString()
	changed := func(a, b attr.Value) bool { return known(a) && (prior == nil || !a.Equal(b)) }
	var pv linkInBioPageModel
	if prior != nil {
		pv = *prior
	}

	profile := map[string]interface{}{}
	if changed(plan.Title, pv.Title) {
		profile["title"] = plan.Title.ValueString()
	}
	if changed(plan.Bio, pv.Bio) {
		profile["bio"] = plan.Bio.ValueString()
	}
	if changed(plan.AvatarBase64, pv.AvatarBase64) {
		profile["avatar"] = plan.AvatarBase64.ValueString()
	}
	if len(profile) > 0 {
		if err := r.client.LinkInBioUpdate(d, "updateProfile", profile); err != nil {
			diags.AddError("Failed to update Link in Bio profile", err.Error())
			return
		}
	}

	socials := map[string]interface{}{}
	if changed(plan.SocialsLocation, pv.SocialsLocation) {
		socials["location"] = plan.SocialsLocation.ValueString()
	}
	if changed(plan.Socials, pv.Socials) {
		want := map[string]string{}
		diags.Append(plan.Socials.ElementsAs(ctx, &want, false)...)
		s := map[string]interface{}{}
		if known(pv.Socials) {
			old := map[string]string{}
			diags.Append(pv.Socials.ElementsAs(ctx, &old, false)...)
			for k := range old {
				s[k] = ""
			}
		}
		for k, v := range want {
			s[k] = v
		}
		socials["socials"] = s
	}
	if len(socials) > 0 {
		if err := r.client.LinkInBioUpdate(d, "updateSocials", socials); err != nil {
			diags.AddError("Failed to update Link in Bio socials", err.Error())
			return
		}
	}

	app := map[string]interface{}{}
	for key, pair := range map[string][2]types.String{
		"preset": {plan.Preset, pv.Preset}, "fontFamily": {plan.FontFamily, pv.FontFamily},
		"buttonStyle": {plan.ButtonStyle, pv.ButtonStyle}, "pageBackgroundMode": {plan.PageBackgroundMode, pv.PageBackgroundMode},
		"textAlign": {plan.TextAlign, pv.TextAlign}, "pageBackgroundColor": {plan.PageBackgroundColor, pv.PageBackgroundColor},
		"pageBackgroundColor2": {plan.PageBackgroundColor2, pv.PageBackgroundColor2}, "pageColor": {plan.PageColor, pv.PageColor},
		"boxBackgroundColor": {plan.BoxBackgroundColor, pv.BoxBackgroundColor}, "borderColor": {plan.BorderColor, pv.BorderColor},
	} {
		if changed(pair[0], pair[1]) {
			app[key] = pair[0].ValueString()
		}
	}
	if changed(plan.Radius, pv.Radius) {
		app["radius"] = plan.Radius.ValueInt64()
	}
	if len(app) > 0 {
		if err := r.client.LinkInBioUpdate(d, "updateAppearance", app); err != nil {
			diags.AddError("Failed to update Link in Bio appearance", err.Error())
			return
		}
	}

	settings := map[string]interface{}{}
	if changed(plan.SensitiveContent, pv.SensitiveContent) {
		settings["sensitiveContent"] = plan.SensitiveContent.ValueString()
	}
	if changed(plan.Analytics, pv.Analytics) {
		want := map[string]string{}
		diags.Append(plan.Analytics.ElementsAs(ctx, &want, false)...)
		a := map[string]interface{}{}
		if known(pv.Analytics) {
			old := map[string]string{}
			diags.Append(pv.Analytics.ElementsAs(ctx, &old, false)...)
			for k := range old {
				a[k] = ""
			}
		}
		for k, v := range want {
			a[k] = v
		}
		settings["analytics"] = a
	}
	if len(settings) > 0 {
		if err := r.client.LinkInBioUpdate(d, "updateSettings", settings); err != nil {
			diags.AddError("Failed to update Link in Bio settings", err.Error())
		}
	}
}

func (r *linkInBioPageResource) finish(ctx context.Context, plan *linkInBioPageModel, diags *diagsT) {
	p, err := r.client.GetLinkInBio(plan.Domain.ValueString())
	if err != nil {
		diags.AddError("Failed to read Link in Bio page", err.Error())
		return
	}
	plan.fill(p)
}

func (r *linkInBioPageResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan linkInBioPageModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	d := plan.Domain.ValueString()
	if _, err := r.client.GetLinkInBio(d); err != nil {
		if _, err := r.client.CreateLinkInBio(d, plan.AgreeToNameserverChange.ValueBool()); err != nil {
			resp.Diagnostics.AddError("Failed to turn on Link in Bio page", err.Error())
			return
		}
	}
	r.push(ctx, &plan, nil, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	r.finish(ctx, &plan, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *linkInBioPageResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var st linkInBioPageModel
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	p, err := r.client.GetLinkInBio(st.Domain.ValueString())
	if err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Failed to read Link in Bio page", err.Error())
		return
	}
	st.fill(p)
	resp.Diagnostics.Append(resp.State.Set(ctx, &st)...)
}

func (r *linkInBioPageResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, st linkInBioPageModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.push(ctx, &plan, &st, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	r.finish(ctx, &plan, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *linkInBioPageResource) Delete(_ context.Context, _ resource.DeleteRequest, resp *resource.DeleteResponse) {
	resp.Diagnostics.AddWarning("Link in Bio page left in place",
		"Porkbun's API cannot turn a Link in Bio page off; it was removed from Terraform state only. Turn it off on porkbun.com if needed.")
}

func (r *linkInBioPageResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("domain"), req.ID)...)
}

// ---------------------------------------------------------------------------
// porkbun_linkinbio_link
// ---------------------------------------------------------------------------

var (
	_ resource.Resource                = &linkInBioLinkResource{}
	_ resource.ResourceWithImportState = &linkInBioLinkResource{}
)

type linkInBioLinkResource struct{ baseResource }

type protectionModel struct {
	Type        types.String `tfsdk:"type"`
	Value       types.String `tfsdk:"value"`
	Explanation types.String `tfsdk:"explanation"`
}

type linkInBioLinkModel struct {
	ID         types.String     `tfsdk:"id"`
	LinkID     types.String     `tfsdk:"link_id"`
	Domain     types.String     `tfsdk:"domain"`
	Type       types.String     `tfsdk:"type"`
	Title      types.String     `tfsdk:"title"`
	URL        types.String     `tfsdk:"url"`
	Enabled    types.Bool       `tfsdk:"enabled"`
	StartDate  types.String     `tfsdk:"start_date"`
	EndDate    types.String     `tfsdk:"end_date"`
	Animation  types.String     `tfsdk:"animation"`
	Protection *protectionModel `tfsdk:"protection"`
	AddAt      types.String     `tfsdk:"add_at"`
	Position   types.Int64      `tfsdk:"position"`
}

// NewLinkInBioLinkResource returns the porkbun_linkinbio_link resource.
func NewLinkInBioLinkResource() resource.Resource { return &linkInBioLinkResource{} }

func (r *linkInBioLinkResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_linkinbio_link"
}

func (r *linkInBioLinkResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	opt := func(desc string, valid ...string) schema.StringAttribute {
		a := schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString(""), Description: desc}
		if len(valid) > 0 {
			a.Validators = []validator.String{stringvalidator.OneOf(append(valid, "")...)}
		}
		return a
	}
	resp.Schema = schema.Schema{
		Description: "One link (or category heading) on a domain's Link in Bio page.",
		Attributes: map[string]schema.Attribute{
			"id":      idAttr("<domain>/<link id>."),
			"link_id": idAttr("Porkbun's id for the link."),
			"domain":  domainAttr(),
			"type": schema.StringAttribute{
				Optional: true, Computed: true, Default: stringdefault.StaticString("link"),
				Description: "link, featured or category.",
				Validators:  []validator.String{stringvalidator.OneOf("link", "featured", "category")},
			},
			"title": schema.StringAttribute{Required: true, Description: "Link text."},
			"url":   opt("Destination URL (not used for category headings)."),
			"enabled": schema.BoolAttribute{
				Optional: true, Computed: true, Default: booldefault.StaticBool(true), Description: "Show the link.",
			},
			"start_date": opt("Show from this date (paid plans)."),
			"end_date":   opt("Hide after this date (paid plans)."),
			"animation":  opt("pulse, bounce or shake (paid plans).", "pulse", "bounce", "shake"),
			"protection": schema.SingleNestedAttribute{
				Optional: true, Description: "Gate the link (paid plans).",
				Attributes: map[string]schema.Attribute{
					"type":        schema.StringAttribute{Required: true, Description: "code, birthday or sensitive.", Validators: []validator.String{stringvalidator.OneOf("code", "birthday", "sensitive")}},
					"value":       schema.StringAttribute{Optional: true, Sensitive: true, Description: "Passcode or minimum age."},
					"explanation": schema.StringAttribute{Optional: true, Description: "Text shown to visitors."},
				},
			},
			"add_at": schema.StringAttribute{
				Optional: true, Description: "Where a new link goes: \"bottom\" (default) or \"top\". Only used on create.",
				Validators: []validator.String{stringvalidator.OneOf("top", "bottom")},
			},
			"position": schema.Int64Attribute{Computed: true, Description: "Position on the page."},
		},
	}
}

func (r *linkInBioLinkResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (m *linkInBioLinkModel) body() map[string]interface{} {
	b := map[string]interface{}{
		"type": m.Type.ValueString(), "title": m.Title.ValueString(), "url": m.URL.ValueString(),
		"enabled": m.Enabled.ValueBool(), "startDate": m.StartDate.ValueString(), "endDate": m.EndDate.ValueString(),
	}
	if m.Animation.ValueString() != "" {
		b["animation"] = m.Animation.ValueString()
	}
	if m.Protection != nil {
		b["protection"] = map[string]interface{}{
			"type": m.Protection.Type.ValueString(), "value": m.Protection.Value.ValueString(),
			"explanation": m.Protection.Explanation.ValueString(),
		}
	}
	return b
}

func (m *linkInBioLinkModel) fill(l *client.LinkInBioLink) {
	m.LinkID = types.StringValue(string(l.ID))
	m.ID = types.StringValue(m.Domain.ValueString() + "/" + string(l.ID))
	if l.Type != "" {
		m.Type = types.StringValue(l.Type)
	}
	m.Title = types.StringValue(l.Title)
	if m.URL.IsNull() || strings.TrimSuffix(m.URL.ValueString(), "/") != strings.TrimSuffix(l.URL, "/") {
		m.URL = types.StringValue(l.URL)
	}
	m.Enabled = types.BoolValue(bool(l.Enabled))
	m.StartDate = types.StringValue(l.StartDate)
	m.EndDate = types.StringValue(l.EndDate)
	m.Animation = types.StringValue(l.Animation)
	m.Position = types.Int64Value(l.Position.Int64())
	if l.Protection != nil && l.Protection.Type != "" {
		val := types.StringNull()
		if m.Protection != nil {
			val = m.Protection.Value // not echoed reliably; keep configured value
		}
		exp := types.StringNull()
		if l.Protection.Explanation != "" {
			exp = types.StringValue(l.Protection.Explanation)
		}
		m.Protection = &protectionModel{Type: types.StringValue(l.Protection.Type), Value: val, Explanation: exp}
	} else {
		m.Protection = nil
	}
}

func (r *linkInBioLinkResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan linkInBioLinkModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	b := plan.body()
	if plan.AddAt.ValueString() != "" {
		b["position"] = plan.AddAt.ValueString()
	}
	l, err := r.client.AddLinkInBioLink(plan.Domain.ValueString(), b)
	if err != nil {
		resp.Diagnostics.AddError("Failed to add link", err.Error())
		return
	}
	plan.fill(l)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *linkInBioLinkResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var st linkInBioLinkModel
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	p, err := r.client.GetLinkInBio(st.Domain.ValueString())
	if err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Failed to read Link in Bio page", err.Error())
		return
	}
	for i := range p.Links {
		if string(p.Links[i].ID) == st.LinkID.ValueString() {
			st.fill(&p.Links[i])
			resp.Diagnostics.Append(resp.State.Set(ctx, &st)...)
			return
		}
	}
	resp.State.RemoveResource(ctx)
}

func (r *linkInBioLinkResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, st linkInBioLinkModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, _ := strconv.ParseInt(st.LinkID.ValueString(), 10, 64)
	b := plan.body()
	b["id"] = id
	l, err := r.client.EditLinkInBioLink(plan.Domain.ValueString(), b)
	if err != nil {
		resp.Diagnostics.AddError("Failed to edit link", err.Error())
		return
	}
	if l.ID == "" {
		l.ID = client.FlexString(st.LinkID.ValueString())
	}
	plan.fill(l)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *linkInBioLinkResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var st linkInBioLinkModel
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, _ := strconv.ParseInt(st.LinkID.ValueString(), 10, 64)
	if err := r.client.DeleteLinkInBioLink(st.Domain.ValueString(), id); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Failed to delete link", err.Error())
	}
}

func (r *linkInBioLinkResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	p := splitID(req.ID, 2, "<domain>/<link id>", &resp.Diagnostics)
	if p == nil {
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("domain"), p[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("link_id"), p[1])...)
}

// ---------------------------------------------------------------------------
// porkbun_hosting_settings
// ---------------------------------------------------------------------------

var (
	_ resource.Resource                = &hostingSettingsResource{}
	_ resource.ResourceWithImportState = &hostingSettingsResource{}
)

type hostingSettingsResource struct{ baseResource }

type hostingSettingsModel struct {
	ID               types.String `tfsdk:"id"`
	Domain           types.String `tfsdk:"domain"`
	AutoRenew        types.Bool   `tfsdk:"auto_renew"`
	PHPVersion       types.String `tfsdk:"php_version"`
	WordPressVersion types.String `tfsdk:"wordpress_version"`
	SearchVisible    types.Bool   `tfsdk:"search_visible"`
	Product          types.String `tfsdk:"product"`
	ExpireDate       types.String `tfsdk:"expire_date"`
}

// NewHostingSettingsResource returns the porkbun_hosting_settings resource.
func NewHostingSettingsResource() resource.Resource { return &hostingSettingsResource{} }

func (r *hostingSettingsResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_hosting_settings"
}

func (r *hostingSettingsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Settings of the hosting already on a domain (static, WordPress or Link in Bio). Only the settings you set are managed. " +
			"The PHP, WordPress and search settings apply to Cloud for WordPress only. Destroying this resource leaves the settings as they are.",
		Attributes: map[string]schema.Attribute{
			"id":                idAttr("The domain."),
			"domain":            domainAttr(),
			"auto_renew":        schema.BoolAttribute{Optional: true, Description: "Renew the hosting plan automatically."},
			"php_version":       schema.StringAttribute{Optional: true, Description: "PHP version, e.g. \"8.4\" (WordPress only)."},
			"wordpress_version": schema.StringAttribute{Optional: true, Description: "\"latest\" or \"previous\" (WordPress only).", Validators: []validator.String{stringvalidator.OneOf("latest", "previous")}},
			"search_visible":    schema.BoolAttribute{Optional: true, Description: "Let search engines index the site (WordPress only)."},
			"product":           schema.StringAttribute{Computed: true, Description: "Hosting product."},
			"expire_date":       schema.StringAttribute{Computed: true, Description: "Hosting expiry date."},
		},
	}
}

func (r *hostingSettingsResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (r *hostingSettingsResource) apply(plan, prior *hostingSettingsModel, diags *diagsT) {
	d := plan.Domain.ValueString()
	var pv hostingSettingsModel
	if prior != nil {
		pv = *prior
	}
	type step struct {
		ok   bool
		op   string
		body map[string]interface{}
	}
	steps := []step{
		{known(plan.AutoRenew) && !plan.AutoRenew.Equal(pv.AutoRenew), "updateAutoRenew", map[string]interface{}{"autoRenew": plan.AutoRenew.ValueBool()}},
		{known(plan.PHPVersion) && !plan.PHPVersion.Equal(pv.PHPVersion), "setPhpVersion", map[string]interface{}{"version": plan.PHPVersion.ValueString()}},
		{known(plan.WordPressVersion) && !plan.WordPressVersion.Equal(pv.WordPressVersion), "setWordPressVersion", map[string]interface{}{"version": plan.WordPressVersion.ValueString()}},
		{known(plan.SearchVisible) && !plan.SearchVisible.Equal(pv.SearchVisible), "setSearchVisibility", map[string]interface{}{"visible": plan.SearchVisible.ValueBool()}},
	}
	for _, s := range steps {
		if !s.ok {
			continue
		}
		if err := r.client.HostingSet(d, s.op, s.body); err != nil {
			diags.AddError("Failed to "+s.op, err.Error())
			return
		}
	}
	h, err := r.client.GetHosting(d)
	if err != nil {
		diags.AddError("Failed to read hosting", err.Error())
		return
	}
	plan.ID = plan.Domain
	plan.Product = types.StringValue(h.Product)
	plan.ExpireDate = types.StringValue(h.ExpireDate)
}

func (m *hostingSettingsModel) fill(h *client.Hosting) {
	m.ID = m.Domain
	m.Product = types.StringValue(h.Product)
	m.ExpireDate = types.StringValue(h.ExpireDate)
	if !m.AutoRenew.IsNull() {
		m.AutoRenew = types.BoolValue(bool(h.AutoRenew))
	}
	if h.WordPress == nil || h.WordPress.Site == nil {
		return
	}
	s := h.WordPress.Site
	if !m.PHPVersion.IsNull() && s.PHPVersion != "" {
		m.PHPVersion = types.StringValue(s.PHPVersion)
	}
	if !m.WordPressVersion.IsNull() && s.WordPressVersion != "" {
		m.WordPressVersion = types.StringValue(s.WordPressVersion)
	}
	if !m.SearchVisible.IsNull() && s.SearchVisibility != nil && s.SearchVisibility.Visible != nil {
		m.SearchVisible = types.BoolValue(*s.SearchVisibility.Visible)
	}
}

func (r *hostingSettingsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan hostingSettingsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.apply(&plan, nil, &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	}
}

func (r *hostingSettingsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var st hostingSettingsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	h, err := r.client.GetHosting(st.Domain.ValueString())
	if err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Failed to read hosting", err.Error())
		return
	}
	st.fill(h)
	resp.Diagnostics.Append(resp.State.Set(ctx, &st)...)
}

func (r *hostingSettingsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, st hostingSettingsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.apply(&plan, &st, &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	}
}

func (r *hostingSettingsResource) Delete(_ context.Context, _ resource.DeleteRequest, _ *resource.DeleteResponse) {
}

func (r *hostingSettingsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("domain"), req.ID)...)
}

// ---------------------------------------------------------------------------
// porkbun_hosting_file
// ---------------------------------------------------------------------------

var (
	_ resource.Resource                   = &hostingFileResource{}
	_ resource.ResourceWithImportState    = &hostingFileResource{}
	_ resource.ResourceWithValidateConfig = &hostingFileResource{}
)

type hostingFileResource struct{ baseResource }

type hostingFileModel struct {
	ID            types.String `tfsdk:"id"`
	Domain        types.String `tfsdk:"domain"`
	Path          types.String `tfsdk:"path"`
	Content       types.String `tfsdk:"content"`
	ContentBase64 types.String `tfsdk:"content_base64"`
}

// NewHostingFileResource returns the porkbun_hosting_file resource.
func NewHostingFileResource() resource.Resource { return &hostingFileResource{} }

func (r *hostingFileResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_hosting_file"
}

func (r *hostingFileResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "One file on a domain's Secure Static Hosting. Only static web file types are accepted (html, css, js, json, images, fonts, pdf...). " +
			"Set exactly one of content or content_base64.",
		Attributes: map[string]schema.Attribute{
			"id":     idAttr("<domain>/<path>."),
			"domain": domainAttr(),
			"path": schema.StringAttribute{
				Required: true, Description: "Path in the site, e.g. \"index.html\" or \"assets/site.css\".",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"content":        schema.StringAttribute{Optional: true, Description: "File content as text."},
			"content_base64": schema.StringAttribute{Optional: true, Description: "File content, base64 (for binary files, e.g. filebase64(\"logo.png\"))."},
		},
	}
}

func (r *hostingFileResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var m hostingFileModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() || m.Content.IsUnknown() || m.ContentBase64.IsUnknown() {
		return
	}
	if m.Content.IsNull() == m.ContentBase64.IsNull() {
		resp.Diagnostics.AddError("Invalid file content", "Set exactly one of content or content_base64.")
	}
}

func (r *hostingFileResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (m *hostingFileModel) bytes() ([]byte, error) {
	if !m.ContentBase64.IsNull() {
		return base64.StdEncoding.DecodeString(m.ContentBase64.ValueString())
	}
	return []byte(m.Content.ValueString()), nil
}

func (r *hostingFileResource) put(plan *hostingFileModel, diags *diagsT) {
	b, err := plan.bytes()
	if err != nil {
		diags.AddError("content_base64 is not valid base64", err.Error())
		return
	}
	if err := r.client.DeployHostingFile(plan.Domain.ValueString(), plan.Path.ValueString(), b); err != nil {
		diags.AddError("Failed to upload file", err.Error())
		return
	}
	plan.ID = types.StringValue(plan.Domain.ValueString() + "/" + plan.Path.ValueString())
}

func (r *hostingFileResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan hostingFileModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.put(&plan, &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	}
}

func (r *hostingFileResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var st hostingFileModel
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	f, err := r.client.GetHostingFile(st.Domain.ValueString(), st.Path.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Failed to read file", err.Error())
		return
	}
	if f == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	remote, err := f.Bytes()
	if err != nil {
		resp.Diagnostics.AddError("Failed to decode file", err.Error())
		return
	}
	local, _ := st.bytes()
	if !bytes.Equal(local, remote) || (st.Content.IsNull() && st.ContentBase64.IsNull()) {
		if st.ContentBase64.IsNull() && f.Text != nil {
			st.Content = types.StringValue(string(remote))
		} else {
			st.Content = types.StringNull()
			st.ContentBase64 = types.StringValue(base64.StdEncoding.EncodeToString(remote))
		}
	}
	st.ID = types.StringValue(st.Domain.ValueString() + "/" + st.Path.ValueString())
	resp.Diagnostics.Append(resp.State.Set(ctx, &st)...)
}

func (r *hostingFileResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan hostingFileModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.put(&plan, &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	}
}

func (r *hostingFileResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var st hostingFileModel
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteHostingFile(st.Domain.ValueString(), st.Path.ValueString()); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Failed to delete file", err.Error())
	}
}

func (r *hostingFileResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	p := splitID(req.ID, 2, "<domain>/<path>", &resp.Diagnostics)
	if p == nil {
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("domain"), p[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("path"), p[1])...)
}

// ---------------------------------------------------------------------------
// porkbun_hosting_wp_credentials
// ---------------------------------------------------------------------------

var _ resource.Resource = &wpCredentialsResource{}

type wpCredentialsResource struct{ baseResource }

type wpCredentialsModel struct {
	ID                  types.String `tfsdk:"id"`
	Domain              types.String `tfsdk:"domain"`
	Role                types.String `tfsdk:"role"`
	Name                types.String `tfsdk:"name"`
	Username            types.String `tfsdk:"username"`
	ApplicationPassword types.String `tfsdk:"application_password"`
	Authorization       types.String `tfsdk:"authorization"`
	RestURL             types.String `tfsdk:"rest_url"`
}

// NewHostingWPCredentialsResource returns the porkbun_hosting_wp_credentials resource.
func NewHostingWPCredentialsResource() resource.Resource { return &wpCredentialsResource{} }

func (r *wpCredentialsResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_hosting_wp_credentials"
}

func (r *wpCredentialsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	rs := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	resp.Schema = schema.Schema{
		Description: "A WordPress application password on a Cloud for WordPress site, for calling the WP REST API. " +
			"The password is only returned at creation and is kept (sensitive) in Terraform state. Destroying it revokes the password.",
		Attributes: map[string]schema.Attribute{
			"id":     idAttr("The application password's uuid (or name when Porkbun returns no uuid)."),
			"domain": domainAttr(),
			"role": schema.StringAttribute{
				Optional: true, Computed: true, Default: stringdefault.StaticString("editor"),
				Description: "\"editor\" (default) or \"administrator\" (full control, including installing plugins).",
				Validators:  []validator.String{stringvalidator.OneOf("editor", "administrator")}, PlanModifiers: rs,
			},
			"name":                 schema.StringAttribute{Optional: true, Computed: true, Description: "Label for the password.", PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace(), stringplanmodifier.UseStateForUnknown()}},
			"username":             idAttr("WordPress user that holds the password."),
			"application_password": schema.StringAttribute{Computed: true, Sensitive: true, Description: "The application password.", PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"authorization":        schema.StringAttribute{Computed: true, Sensitive: true, Description: "Ready-made HTTP Authorization header value.", PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"rest_url":             idAttr("WP REST API base URL."),
		},
	}
}

func (r *wpCredentialsResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientFrom(req.ProviderData, &resp.Diagnostics)
}

// findUUID looks the password up in the site's list; it returns its uuid,
// whether the list could be matched at all, and an error.
func (r *wpCredentialsResource) findUUID(m *wpCredentialsModel) (string, bool, error) {
	list, err := r.client.ListWPCredentials(m.Domain.ValueString())
	if err != nil {
		return "", false, err
	}
	for _, c := range list {
		uuid := fmt.Sprint(c["uuid"])
		if uuid == m.ID.ValueString() {
			return uuid, true, nil
		}
		if n, ok := c["name"].(string); ok && n == m.Name.ValueString() && n != "" {
			return uuid, true, nil
		}
	}
	return "", false, nil
}

func (r *wpCredentialsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan wpCredentialsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	c, err := r.client.CreateWPCredentials(plan.Domain.ValueString(), plan.Role.ValueString(), plan.Name.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Failed to create WordPress credentials", err.Error())
		return
	}
	plan.Name = types.StringValue(c.Name)
	plan.Username = types.StringValue(c.Username)
	plan.ApplicationPassword = types.StringValue(c.ApplicationPassword)
	plan.Authorization = types.StringValue(c.Authorization)
	plan.RestURL = types.StringValue(c.RestURL)
	plan.ID = types.StringValue(c.UUID)
	if c.UUID == "" {
		plan.ID = types.StringValue(c.Name)
		if uuid, ok, err := r.findUUID(&plan); err == nil && ok && uuid != "" && uuid != "<nil>" {
			plan.ID = types.StringValue(uuid)
		}
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *wpCredentialsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var st wpCredentialsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	_, ok, err := r.findUUID(&st)
	if err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Failed to list WordPress credentials", err.Error())
		return
	}
	if !ok {
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &st)...)
}

func (r *wpCredentialsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan wpCredentialsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *wpCredentialsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var st wpCredentialsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	uuid, ok, err := r.findUUID(&st)
	if err != nil {
		resp.Diagnostics.AddError("Failed to list WordPress credentials", err.Error())
		return
	}
	if !ok {
		return
	}
	if err := r.client.DeleteWPCredentials(st.Domain.ValueString(), uuid); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Failed to revoke WordPress credentials", err.Error())
	}
}

// secretPlan keeps the webhook secret in the plan unless the rotate trigger
// changes, in which case the new secret is unknown until apply.
type secretPlan struct{}

func (secretPlan) Description(context.Context) string {
	return "keeps the secret unless rotate_secret_trigger changes"
}
func (secretPlan) MarkdownDescription(context.Context) string {
	return "keeps the secret unless rotate_secret_trigger changes"
}
func (secretPlan) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() {
		return
	}
	var planT, stateT types.String
	req.Plan.GetAttribute(ctx, path.Root("rotate_secret_trigger"), &planT)
	req.State.GetAttribute(ctx, path.Root("rotate_secret_trigger"), &stateT)
	if planT.Equal(stateT) || !known(planT) {
		resp.PlanValue = req.StateValue
	}
}
