package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/abtme/terraform-provider-porkbun/internal/client"
)

// pollInterval is how long to wait between checks of slow operations; tests
// shorten it.
var pollInterval = 15 * time.Second

func rr() []planmodifier.String { return []planmodifier.String{stringplanmodifier.RequiresReplace()} }

// retryWhile calls f until it succeeds, returns an error whose code is not
// one of codes, or timeout passes.
func retryWhile(timeout time.Duration, codes []string, f func() error) error {
	deadline := time.Now().Add(timeout)
	for {
		err := f()
		if err == nil {
			return nil
		}
		retry := false
		if ae, ok := err.(*client.APIError); ok {
			for _, c := range codes {
				if ae.Code == c {
					retry = true
				}
			}
		}
		if !retry || time.Now().After(deadline) {
			return err
		}
		time.Sleep(pollInterval)
	}
}

// ---------------------------------------------------------------------------
// porkbun_linkinbio_link_order
// ---------------------------------------------------------------------------

var (
	_ resource.Resource                = &linkOrderResource{}
	_ resource.ResourceWithImportState = &linkOrderResource{}
)

type linkOrderResource struct{ baseResource }

type linkOrderModel struct {
	ID      types.String `tfsdk:"id"`
	Domain  types.String `tfsdk:"domain"`
	LinkIDs types.List   `tfsdk:"link_ids"`
}

// NewLinkInBioLinkOrderResource returns porkbun_linkinbio_link_order.
func NewLinkInBioLinkOrderResource() resource.Resource { return &linkOrderResource{} }

func (r *linkOrderResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_linkinbio_link_order"
}

func (r *linkOrderResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "The order of links on a Link in Bio page. Links listed here come first, in this order; any others follow in their current order. " +
			"Destroying this resource leaves the order as it is.",
		Attributes: map[string]schema.Attribute{
			"id":     idAttr("The domain."),
			"domain": domainAttr(),
			"link_ids": schema.ListAttribute{
				Required: true, ElementType: types.StringType,
				Description: "Link ids in display order, e.g. [porkbun_linkinbio_link.shop.link_id, ...].",
			},
		},
	}
}

func (r *linkOrderResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (r *linkOrderResource) apply(ctx context.Context, plan *linkOrderModel, diags *diagsT) {
	d := plan.Domain.ValueString()
	want := listToStrings(ctx, plan.LinkIDs, diags)
	page, err := r.client.GetLinkInBio(d)
	if err != nil {
		diags.AddError("Failed to read Link in Bio page", err.Error())
		return
	}
	listed := map[string]bool{}
	var ids []int64
	for _, w := range want {
		n, err := strconv.ParseInt(w, 10, 64)
		if err != nil {
			diags.AddError("Invalid link id", fmt.Sprintf("%q is not a number", w))
			return
		}
		listed[w] = true
		ids = append(ids, n)
	}
	for _, l := range page.Links {
		if !listed[string(l.ID)] {
			ids = append(ids, l.ID.Int64())
		}
	}
	if err := r.client.ReorderLinkInBioLinks(d, ids); err != nil {
		diags.AddError("Failed to reorder links", err.Error())
		return
	}
	plan.ID = plan.Domain
}

func (r *linkOrderResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan linkOrderModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	r.apply(ctx, &plan, &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	}
}

func (r *linkOrderResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var st linkOrderModel
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	page, err := r.client.GetLinkInBio(st.Domain.ValueString())
	if err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Failed to read Link in Bio page", err.Error())
		return
	}
	mine := map[string]bool{}
	for _, id := range listToStrings(ctx, st.LinkIDs, &resp.Diagnostics) {
		mine[id] = true
	}
	var order []string
	for _, l := range page.Links {
		if mine[string(l.ID)] || len(mine) == 0 {
			order = append(order, string(l.ID))
		}
	}
	st.LinkIDs = stringsToList(order)
	st.ID = st.Domain
	resp.Diagnostics.Append(resp.State.Set(ctx, &st)...)
}

func (r *linkOrderResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan linkOrderModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	r.apply(ctx, &plan, &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	}
}

func (r *linkOrderResource) Delete(_ context.Context, _ resource.DeleteRequest, _ *resource.DeleteResponse) {
}

func (r *linkOrderResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("domain"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("link_ids"), types.ListNull(types.StringType))...)
}

// ---------------------------------------------------------------------------
// porkbun_hosting_staging
// ---------------------------------------------------------------------------

var _ resource.Resource = &stagingResource{}

type stagingResource struct{ baseResource }

type stagingModel struct {
	ID               types.String `tfsdk:"id"`
	Domain           types.String `tfsdk:"domain"`
	FromFilesBackup  types.String `tfsdk:"from_files_backup_id"`
	FromDBBackup     types.String `tfsdk:"from_database_backup_id"`
	PasswordProtect  types.Bool   `tfsdk:"password_protection"`
	Password         types.String `tfsdk:"password"`
	BlockEmail       types.Bool   `tfsdk:"block_email"`
	BlockAPIRequests types.Bool   `tfsdk:"block_api_requests"`
	Environment      types.String `tfsdk:"environment"`
	URL              types.String `tfsdk:"url"`
	Status           types.String `tfsdk:"status"`
}

// NewHostingStagingResource returns porkbun_hosting_staging.
func NewHostingStagingResource() resource.Resource { return &stagingResource{} }

func (r *stagingResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_hosting_staging"
}

func (r *stagingResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	ob := func(desc string) schema.BoolAttribute {
		return schema.BoolAttribute{Optional: true, Computed: true, Description: desc,
			PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}}
	}
	resp.Schema = schema.Schema{
		Description: "The staging copy of a Cloud for WordPress site (one per site, on a *.stagebun.com address). " +
			"Destroying it deletes the staging site. Publishing staging to live and resetting it are left to the Porkbun UI or porkbun_api_request is read-only, so use the API directly for those.",
		Attributes: map[string]schema.Attribute{
			"id":                      idAttr("The domain."),
			"domain":                  domainAttr(),
			"from_files_backup_id":    schema.StringAttribute{Optional: true, Description: "Build from this files backup (with from_database_backup_id) instead of the live site.", PlanModifiers: rr()},
			"from_database_backup_id": schema.StringAttribute{Optional: true, Description: "Build from this database backup.", PlanModifiers: rr()},
			"password_protection":     ob("Password page in front of the staging site (on when created)."),
			"password": schema.StringAttribute{
				Optional: true, Computed: true, Sensitive: true, Description: "Staging password (4-64 characters). Porkbun generates one when unset.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"block_email":        ob("Block outgoing email from staging (on when created)."),
			"block_api_requests": ob("Block outgoing API calls from staging."),
			"environment": schema.StringAttribute{
				Optional: true, Computed: true, Description: "WordPress environment type: staging or production.",
				Validators:    []validator.String{stringvalidator.OneOf("staging", "production")},
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"url":    idAttr("Staging site URL."),
			"status": schema.StringAttribute{Computed: true, Description: "Staging status."},
		},
	}
}

func (r *stagingResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientFrom(req.ProviderData, &resp.Diagnostics)
}

var notReady = []string{"STAGING_NOT_READY", "OPERATION_IN_PROGRESS", "STAGING_BUSY"}

func (r *stagingResource) settings(plan, prior *stagingModel, diags *diagsT) {
	d := plan.Domain.ValueString()
	var pv stagingModel
	if prior != nil {
		pv = *prior
	}
	call := func(op string, body client.Obj) bool {
		err := retryWhile(20*time.Minute, notReady, func() error { return r.client.HostingPost(d, op, body) })
		if err != nil {
			diags.AddError("Failed to "+op, err.Error())
			return false
		}
		return true
	}
	if (known(plan.PasswordProtect) && !plan.PasswordProtect.Equal(pv.PasswordProtect)) || (known(plan.Password) && !plan.Password.Equal(pv.Password)) {
		b := client.Obj{}
		if known(plan.PasswordProtect) {
			b["enabled"] = plan.PasswordProtect.ValueBool()
		}
		if known(plan.Password) {
			b["password"] = plan.Password.ValueString()
		}
		if !call("setStagingGate", b) {
			return
		}
	}
	if (known(plan.BlockEmail) && !plan.BlockEmail.Equal(pv.BlockEmail)) || (known(plan.BlockAPIRequests) && !plan.BlockAPIRequests.Equal(pv.BlockAPIRequests)) {
		b := client.Obj{}
		if known(plan.BlockEmail) {
			b["blockEmail"] = plan.BlockEmail.ValueBool()
		}
		if known(plan.BlockAPIRequests) {
			b["blockApiRequests"] = plan.BlockAPIRequests.ValueBool()
		}
		if !call("setStagingGuard", b) {
			return
		}
	}
	if known(plan.Environment) && !plan.Environment.Equal(pv.Environment) {
		call("setStagingEnvironment", client.Obj{"type": plan.Environment.ValueString()})
	}
}

func (m *stagingModel) fill(s *client.Staging) {
	m.ID = m.Domain
	m.URL = types.StringValue(s.URL)
	m.Status = types.StringValue(s.Status)
	m.PasswordProtect = types.BoolValue(bool(s.PasswordProtection.Enabled))
	if s.PasswordProtection.Password != "" {
		m.Password = types.StringValue(s.PasswordProtection.Password)
	} else if !known(m.Password) {
		m.Password = types.StringValue("")
	}
	m.BlockEmail = types.BoolValue(bool(s.Outbound.BlockEmail))
	m.BlockAPIRequests = types.BoolValue(bool(s.Outbound.BlockAPIRequests))
	m.Environment = types.StringValue(s.Environment)
}

func (r *stagingResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan stagingModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	d := plan.Domain.ValueString()
	if _, err := r.client.CreateStaging(d, plan.FromFilesBackup.ValueString(), plan.FromDBBackup.ValueString()); err != nil {
		resp.Diagnostics.AddError("Failed to create staging site", err.Error())
		return
	}
	cur, err := r.client.GetStaging(d)
	if err != nil {
		resp.Diagnostics.AddError("Failed to read staging site", err.Error())
		return
	}
	var prior stagingModel
	prior.Domain = plan.Domain
	prior.fill(cur)
	r.settings(&plan, &prior, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	if cur, err = r.client.GetStaging(d); err != nil {
		resp.Diagnostics.AddError("Failed to read staging site", err.Error())
		return
	}
	plan.fill(cur)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *stagingResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var st stagingModel
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	cur, err := r.client.GetStaging(st.Domain.ValueString())
	if err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Failed to read staging site", err.Error())
		return
	}
	st.fill(cur)
	resp.Diagnostics.Append(resp.State.Set(ctx, &st)...)
}

func (r *stagingResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, st stagingModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.settings(&plan, &st, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	cur, err := r.client.GetStaging(plan.Domain.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Failed to read staging site", err.Error())
		return
	}
	plan.fill(cur)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *stagingResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var st stagingModel
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := retryWhile(20*time.Minute, notReady, func() error { return r.client.HostingPost(st.Domain.ValueString(), "deleteStaging", nil) })
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Failed to delete staging site", err.Error())
	}
}

// ---------------------------------------------------------------------------
// porkbun_hosting_backup
// ---------------------------------------------------------------------------

var _ resource.Resource = &backupResource{}

type backupResource struct{ baseResource }

type backupModel struct {
	ID         types.String `tfsdk:"id"`
	Domain     types.String `tfsdk:"domain"`
	Staging    types.Bool   `tfsdk:"staging"`
	Triggers   types.Map    `tfsdk:"triggers"`
	FilesID    types.String `tfsdk:"files_backup_id"`
	DatabaseID types.String `tfsdk:"database_backup_id"`
	CreatedAt  types.String `tfsdk:"created_at"`
}

// NewHostingBackupResource returns porkbun_hosting_backup.
func NewHostingBackupResource() resource.Resource { return &backupResource{} }

func (r *backupResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_hosting_backup"
}

func (r *backupResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "An on-demand backup (files + database) of a Cloud for WordPress site or its staging site. Only one on-demand backup of each type can exist, " +
			"so this replaces any older on-demand pair it created. Creating waits until both parts appear (usually a few minutes). Destroying deletes the backup. " +
			"Restoring is not done by Terraform; use the ids with the Porkbun UI, or with porkbun_hosting_staging's from_*_backup_id.",
		Attributes: map[string]schema.Attribute{
			"id":     idAttr("<domain>/<files id>/<database id>."),
			"domain": domainAttr(),
			"staging": schema.BoolAttribute{
				Optional: true, Computed: true, Default: booldefault.StaticBool(false),
				Description: "Back up the staging site instead of the live one.", PlanModifiers: []planmodifier.Bool{boolplanmodifier.RequiresReplace()},
			},
			"triggers": schema.MapAttribute{
				Optional: true, ElementType: types.StringType,
				Description:   "Any change here takes a new backup (and deletes this one).",
				PlanModifiers: []planmodifier.Map{mapplanmodifier.RequiresReplace()},
			},
			"files_backup_id":    idAttr("Id of the files backup."),
			"database_backup_id": idAttr("Id of the database backup."),
			"created_at":         idAttr("When the backup was taken."),
		},
	}
}

func (r *backupResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (r *backupResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan backupModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	d, stg := plan.Domain.ValueString(), plan.Staging.ValueBool()
	before, err := r.client.ListBackups(d, stg)
	if err != nil {
		resp.Diagnostics.AddError("Failed to list backups", err.Error())
		return
	}
	seen := map[string]bool{}
	for _, b := range before {
		seen[b.ID] = true
	}
	if err := r.client.HostingPost(d, "createBackup", client.Obj{"staging": stg}); err != nil {
		resp.Diagnostics.AddError("Failed to start backup", err.Error())
		return
	}
	deadline := time.Now().Add(30 * time.Minute)
	for {
		all, err := r.client.ListBackups(d, stg)
		if err != nil {
			resp.Diagnostics.AddError("Failed to list backups", err.Error())
			return
		}
		for _, b := range all {
			if seen[b.ID] || !bool(b.OnDemand) {
				continue
			}
			switch b.Type {
			case "files":
				plan.FilesID = types.StringValue(b.ID)
			case "database":
				plan.DatabaseID = types.StringValue(b.ID)
			}
			plan.CreatedAt = types.StringValue(b.CreatedAt)
		}
		if known(plan.FilesID) && known(plan.DatabaseID) {
			break
		}
		if time.Now().After(deadline) {
			resp.Diagnostics.AddError("Backup did not finish", "No new on-demand files and database backups after 30 minutes; check the Porkbun UI.")
			return
		}
		time.Sleep(pollInterval)
	}
	plan.ID = types.StringValue(d + "/" + plan.FilesID.ValueString() + "/" + plan.DatabaseID.ValueString())
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *backupResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var st backupModel
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	all, err := r.client.ListBackups(st.Domain.ValueString(), st.Staging.ValueBool())
	if err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Failed to list backups", err.Error())
		return
	}
	found := 0
	for _, b := range all {
		if b.ID == st.FilesID.ValueString() || b.ID == st.DatabaseID.ValueString() {
			found++
		}
	}
	if found == 0 {
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &st)...)
}

func (r *backupResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan backupModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *backupResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var st backupModel
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	for _, id := range []string{st.FilesID.ValueString(), st.DatabaseID.ValueString()} {
		if id == "" {
			continue
		}
		err := r.client.HostingPost(st.Domain.ValueString(), "deleteBackup", client.Obj{"id": id, "staging": st.Staging.ValueBool()})
		if err != nil && !client.IsNotFound(err) {
			resp.Diagnostics.AddError("Failed to delete backup "+id, err.Error())
		}
	}
}

// ---------------------------------------------------------------------------
// porkbun_hosting_directory
// ---------------------------------------------------------------------------

var (
	_ resource.Resource                = &dirResource{}
	_ resource.ResourceWithImportState = &dirResource{}
)

type dirResource struct{ baseResource }

type dirModel struct {
	ID     types.String `tfsdk:"id"`
	Domain types.String `tfsdk:"domain"`
	Path   types.String `tfsdk:"path"`
}

// NewHostingDirectoryResource returns porkbun_hosting_directory.
func NewHostingDirectoryResource() resource.Resource { return &dirResource{} }

func (r *dirResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_hosting_directory"
}

func (r *dirResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "An empty directory on Secure Static Hosting (porkbun_hosting_file creates parent directories by itself; this is for directories you want to exist empty). " +
			"Destroying it removes the directory only if it is empty.",
		Attributes: map[string]schema.Attribute{
			"id":     idAttr("<domain>/<path>."),
			"domain": domainAttr(),
			"path":   schema.StringAttribute{Required: true, Description: "Directory path, e.g. \"assets/img\".", PlanModifiers: rr()},
		},
	}
}

func (r *dirResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (r *dirResource) exists(domain, p string) (bool, error) {
	p = strings.Trim(p, "/")
	parent, name := "", p
	if i := strings.LastIndex(p, "/"); i >= 0 {
		parent, name = p[:i], p[i+1:]
	}
	names, err := r.client.ListHostingFiles(domain, parent)
	if err != nil {
		return false, err
	}
	for _, n := range names {
		n = strings.Trim(n, "/")
		if n == name || n == p {
			return true, nil
		}
	}
	return false, nil
}

func (r *dirResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan dirModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.HostingPost(plan.Domain.ValueString(), "makeDir", client.Obj{"path": plan.Path.ValueString()}); err != nil {
		resp.Diagnostics.AddError("Failed to create directory", err.Error())
		return
	}
	plan.ID = types.StringValue(plan.Domain.ValueString() + "/" + plan.Path.ValueString())
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *dirResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var st dirModel
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	ok, err := r.exists(st.Domain.ValueString(), st.Path.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Failed to list files", err.Error())
		return
	}
	if !ok {
		resp.State.RemoveResource(ctx)
		return
	}
	st.ID = types.StringValue(st.Domain.ValueString() + "/" + st.Path.ValueString())
	resp.Diagnostics.Append(resp.State.Set(ctx, &st)...)
}

func (r *dirResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan dirModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *dirResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var st dirModel
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteHostingFile(st.Domain.ValueString(), st.Path.ValueString()); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Failed to remove directory", err.Error())
	}
}

func (r *dirResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	p := splitID(req.ID, 2, "<domain>/<path>", &resp.Diagnostics)
	if p == nil {
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("domain"), p[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("path"), p[1])...)
}

// ---------------------------------------------------------------------------
// porkbun_email_password
// ---------------------------------------------------------------------------

var _ resource.Resource = &emailPasswordResource{}

type emailPasswordResource struct{ baseResource }

type emailPasswordModel struct {
	ID       types.String `tfsdk:"id"`
	Address  types.String `tfsdk:"address"`
	Password types.String `tfsdk:"password"`
}

// NewEmailPasswordResource returns porkbun_email_password.
func NewEmailPasswordResource() resource.Resource { return &emailPasswordResource{} }

func (r *emailPasswordResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_email_password"
}

func (r *emailPasswordResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "The password of an email hosting mailbox. Write-only: Porkbun cannot show it, so a change made elsewhere is not detected. " +
			"The password is kept (sensitive) in Terraform state. Destroying this resource leaves the password as it is.",
		Attributes: map[string]schema.Attribute{
			"id":       idAttr("The address."),
			"address":  schema.StringAttribute{Required: true, Description: "Mailbox address, e.g. \"me@example.com\".", PlanModifiers: rr()},
			"password": schema.StringAttribute{Required: true, Sensitive: true, Description: "New password."},
		},
	}
}

func (r *emailPasswordResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (r *emailPasswordResource) set(plan *emailPasswordModel, diags *diagsT) {
	warns, err := r.client.SetEmailPassword(plan.Address.ValueString(), plan.Password.ValueString())
	if err != nil {
		diags.AddError("Failed to set email password", err.Error())
		return
	}
	addWarnings(diags, "email password", warns)
	plan.ID = plan.Address
}

func (r *emailPasswordResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan emailPasswordModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	r.set(&plan, &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	}
}

func (r *emailPasswordResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var st emailPasswordModel
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &st)...)
}

func (r *emailPasswordResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan emailPasswordModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	r.set(&plan, &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	}
}

func (r *emailPasswordResource) Delete(_ context.Context, _ resource.DeleteRequest, _ *resource.DeleteResponse) {
}

// ---------------------------------------------------------------------------
// porkbun_site_share
// ---------------------------------------------------------------------------

var _ resource.Resource = &shareResource{}

type shareResource struct{ baseResource }

type shareModel struct {
	ID          types.String `tfsdk:"id"`
	Domain      types.String `tfsdk:"domain"`
	SharedWith  types.String `tfsdk:"shared_with"`
	ClaimHours  types.Int64  `tfsdk:"claim_hours"`
	AccessHours types.Int64  `tfsdk:"access_hours"`
	ApproveURL  types.String `tfsdk:"approve_url"`
	Status      types.String `tfsdk:"status"`
	ShareURL    types.String `tfsdk:"share_url"`
	ShareCode   types.String `tfsdk:"share_code"`
	Expires     types.String `tfsdk:"expires"`
}

// NewSiteShareResource returns porkbun_site_share.
func NewSiteShareResource() resource.Resource { return &shareResource{} }

func (r *shareResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_site_share"
}

func (r *shareResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	ri := []planmodifier.Int64{int64planmodifier.RequiresReplace()}
	resp.Schema = schema.Schema{
		Description: "Shares one domain's website with another person (and their AI agent) without giving them the account. Nothing is granted until the account holder " +
			"opens approve_url on porkbun.com and approves; after that share_url is filled in on the next refresh. Destroying it revokes the share.",
		Attributes: map[string]schema.Attribute{
			"id":           idAttr("Share id."),
			"domain":       domainAttr(),
			"shared_with":  schema.StringAttribute{Required: true, Description: "Who it is for (a name or email, shown on the approval page).", PlanModifiers: rr()},
			"claim_hours":  schema.Int64Attribute{Optional: true, Description: "Hours the other person has to claim it after approval.", PlanModifiers: ri},
			"access_hours": schema.Int64Attribute{Optional: true, Description: "Hours the access lasts once claimed.", PlanModifiers: ri},
			"approve_url":  idAttr("Page where the account holder approves the share."),
			"status":       schema.StringAttribute{Computed: true, Description: "PENDING, ACTIVE, CLAIMED, REVOKED or EXPIRED."},
			"share_url":    schema.StringAttribute{Computed: true, Sensitive: true, Description: "Link to send the other person (after approval)."},
			"share_code":   schema.StringAttribute{Computed: true, Sensitive: true, Description: "Share code (after approval)."},
			"expires":      schema.StringAttribute{Computed: true, Description: "When the share expires."},
		},
	}
}

func (r *shareResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (m *shareModel) fill(s client.Share) {
	m.Status = types.StringValue(s.Status)
	m.ShareURL = types.StringValue(s.ShareURL)
	m.ShareCode = types.StringValue(s.ShareCode)
	m.Expires = types.StringValue(s.Expires)
}

func (r *shareResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan shareModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, approve, err := r.client.CreateShare(plan.Domain.ValueString(), plan.SharedWith.ValueString(), plan.ClaimHours.ValueInt64(), plan.AccessHours.ValueInt64())
	if err != nil {
		resp.Diagnostics.AddError("Failed to create site share", err.Error())
		return
	}
	plan.ID = types.StringValue(id)
	plan.ApproveURL = types.StringValue(approve)
	plan.fill(client.Share{Status: "PENDING"})
	if all, err := r.client.ListShares(); err == nil {
		for _, s := range all {
			if string(s.ID) == id {
				plan.fill(s)
			}
		}
	}
	resp.Diagnostics.AddWarning("Approve the site share", "Open approve_url on porkbun.com, logged in as the account holder, to grant the share.")
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *shareResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var st shareModel
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	all, err := r.client.ListShares()
	if err != nil {
		resp.Diagnostics.AddError("Failed to list site shares", err.Error())
		return
	}
	for _, s := range all {
		if string(s.ID) == st.ID.ValueString() {
			if s.Status == "REVOKED" || s.Status == "EXPIRED" {
				break
			}
			st.fill(s)
			resp.Diagnostics.Append(resp.State.Set(ctx, &st)...)
			return
		}
	}
	resp.State.RemoveResource(ctx)
}

func (r *shareResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan shareModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *shareResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var st shareModel
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.RevokeShare(st.ID.ValueString()); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Failed to revoke site share", err.Error())
	}
}

// ---------------------------------------------------------------------------
// porkbun_ans_agent
// ---------------------------------------------------------------------------

var _ resource.Resource = &ansResource{}

type ansResource struct{ baseResource }

type ansModel struct {
	ID              types.String `tfsdk:"id"`
	EndpointURL     types.String `tfsdk:"endpoint_url"`
	IdentityCSRPEM  types.String `tfsdk:"identity_csr_pem"`
	Version         types.String `tfsdk:"version"`
	Protocol        types.String `tfsdk:"protocol"`
	DisplayName     types.String `tfsdk:"display_name"`
	Description     types.String `tfsdk:"description"`
	Capabilities    types.String `tfsdk:"capabilities"`
	MetadataURL     types.String `tfsdk:"metadata_url"`
	Transports      types.List   `tfsdk:"transports"`
	AgentHost       types.String `tfsdk:"agent_host"`
	ServerCertPEM   types.String `tfsdk:"server_certificate_pem"`
	WaitForActive   types.Bool   `tfsdk:"wait_for_active"`
	EnableDNSSEC    types.Bool   `tfsdk:"enable_dnssec"`
	RevokeReason    types.String `tfsdk:"revoke_reason"`
	ANSName         types.String `tfsdk:"ans_name"`
	Status          types.String `tfsdk:"status"`
	CertExpires     types.String `tfsdk:"cert_expires"`
	AgentHostResult types.String `tfsdk:"host"`
}

// NewANSAgentResource returns porkbun_ans_agent.
func NewANSAgentResource() resource.Resource { return &ansResource{} }

func (r *ansResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_ans_agent"
}

func (r *ansResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	opt := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{Optional: true, Description: desc, PlanModifiers: rr()}
	}
	resp.Schema = schema.Schema{
		Description: "EXPERIMENTAL Porkbun feature. Registers an AI agent name (ans://...) tied to a domain registered at Porkbun in this account. " +
			"PUBLIC AND PERMANENT: the agent is listed in Porkbun's public directory and transparency log; destroying it revokes the agent (marks it untrusted) but the record stays.",
		Attributes: map[string]schema.Attribute{
			"id":                     idAttr("Agent id."),
			"endpoint_url":           schema.StringAttribute{Required: true, Description: "Agent endpoint, e.g. \"https://agent.example.com/mcp\".", PlanModifiers: rr()},
			"identity_csr_pem":       schema.StringAttribute{Required: true, Description: "PEM certificate signing request for the agent's identity certificate.", PlanModifiers: rr()},
			"version":                opt("Agent version, e.g. \"1.0.0\"."),
			"protocol":               schema.StringAttribute{Optional: true, Description: "MCP, A2A or HTTP-API.", Validators: []validator.String{stringvalidator.OneOf("MCP", "A2A", "HTTP-API")}, PlanModifiers: rr()},
			"display_name":           opt("Name shown in the directory."),
			"description":            opt("Description shown in the directory."),
			"capabilities":           opt("Capabilities as JSON (a list or string), e.g. jsonencode([\"search\"])."),
			"metadata_url":           opt("URL of the agent's metadata document."),
			"transports":             schema.ListAttribute{Optional: true, ElementType: types.StringType, Description: "Transports, e.g. [\"streamable-http\"].", PlanModifiers: []planmodifier.List{listplanmodifier.RequiresReplace()}},
			"agent_host":             opt("Host name, when different from the endpoint's."),
			"server_certificate_pem": opt("PEM server certificate of the endpoint."),
			"wait_for_active": schema.BoolAttribute{
				Optional: true, Computed: true, Default: booldefault.StaticBool(true),
				Description: "Run validation rounds (up to 10 minutes) until the agent is ACTIVE.",
			},
			"enable_dnssec": schema.BoolAttribute{Optional: true, Description: "Turn on DNSSEC for the agent's domain after registering.", PlanModifiers: []planmodifier.Bool{boolplanmodifier.RequiresReplace()}},
			"revoke_reason": schema.StringAttribute{
				Optional: true, Computed: true, Default: stringdefault.StaticString("CESSATION_OF_OPERATION"),
				Description: "Reason sent when destroying: CESSATION_OF_OPERATION, KEY_COMPROMISE, AFFILIATION_CHANGED, SUPERSEDED or PRIVILEGE_WITHDRAWN.",
				Validators:  []validator.String{stringvalidator.OneOf("CESSATION_OF_OPERATION", "KEY_COMPROMISE", "AFFILIATION_CHANGED", "SUPERSEDED", "PRIVILEGE_WITHDRAWN")},
			},
			"ans_name":     idAttr("The ans:// name."),
			"status":       schema.StringAttribute{Computed: true, Description: "PENDING_VALIDATION, PENDING_DNS, PENDING_CERTS, ACTIVE or REVOKED."},
			"cert_expires": schema.StringAttribute{Computed: true, Description: "Identity certificate expiry."},
			"host":         idAttr("Agent host."),
		},
	}
}

func (r *ansResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (m *ansModel) fill(a *client.Agent) {
	m.Status = types.StringValue(a.Status)
	m.CertExpires = types.StringValue(a.CertExpires)
	if a.ANSName != "" {
		m.ANSName = types.StringValue(a.ANSName)
	}
	m.AgentHostResult = types.StringValue(a.Host)
}

func (r *ansResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan ansModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	b := client.Obj{"endpointUrl": plan.EndpointURL.ValueString(), "identityCsrPEM": plan.IdentityCSRPEM.ValueString()}
	for k, v := range map[string]types.String{
		"version": plan.Version, "protocol": plan.Protocol, "displayName": plan.DisplayName, "description": plan.Description,
		"metaDataUrl": plan.MetadataURL, "agentHost": plan.AgentHost, "serverCertificatePEM": plan.ServerCertPEM,
	} {
		if known(v) {
			b[k] = v.ValueString()
		}
	}
	if known(plan.Capabilities) {
		var c interface{}
		if err := json.Unmarshal([]byte(plan.Capabilities.ValueString()), &c); err != nil {
			c = plan.Capabilities.ValueString()
		}
		b["capabilities"] = c
	}
	if t := listToStrings(ctx, plan.Transports, &resp.Diagnostics); len(t) > 0 {
		b["transports"] = t
	}
	id, status, name, err := r.client.RegisterAgent(b)
	if err != nil {
		resp.Diagnostics.AddError("Failed to register agent", err.Error())
		return
	}
	plan.ID = types.StringValue(id)
	plan.ANSName = types.StringValue(name)
	plan.Status = types.StringValue(status)
	// Save now: the agent exists even if validation below fails.
	plan.CertExpires = types.StringValue("")
	plan.AgentHostResult = types.StringValue("")
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)

	if plan.WaitForActive.ValueBool() {
		deadline := time.Now().Add(10 * time.Minute)
		for status != "ACTIVE" {
			s, err := r.client.AdvanceAgent(id)
			if err != nil {
				if ae, ok := err.(*client.APIError); !ok || ae.Code != "ANS_DNS_PENDING" {
					resp.Diagnostics.AddError("Agent validation failed", err.Error())
					return
				}
			} else {
				status = s
			}
			if status == "ACTIVE" {
				break
			}
			if time.Now().After(deadline) {
				resp.Diagnostics.AddWarning("Agent not active yet", "Still "+status+" after 10 minutes; the next apply carries on.")
				break
			}
			time.Sleep(2 * pollInterval)
		}
	}
	if plan.EnableDNSSEC.ValueBool() {
		if err := r.client.EnableAgentDNSSEC(id); err != nil {
			resp.Diagnostics.AddError("Failed to enable DNSSEC for the agent's domain", err.Error())
		}
	}
	if a, err := r.client.GetAgent(id); err == nil {
		plan.fill(a)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ansResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var st ansModel
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	a, err := r.client.GetAgent(st.ID.ValueString())
	if err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Failed to read agent", err.Error())
		return
	}
	if a.Status == "REVOKED" {
		resp.State.RemoveResource(ctx)
		return
	}
	st.fill(a)
	resp.Diagnostics.Append(resp.State.Set(ctx, &st)...)
}

func (r *ansResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, st ansModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID, plan.ANSName, plan.Status, plan.CertExpires, plan.AgentHostResult = st.ID, st.ANSName, st.Status, st.CertExpires, st.AgentHostResult
	if plan.WaitForActive.ValueBool() && st.Status.ValueString() != "ACTIVE" {
		if s, err := r.client.AdvanceAgent(st.ID.ValueString()); err == nil {
			plan.Status = types.StringValue(s)
		}
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ansResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var st ansModel
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.RevokeAgent(st.ID.ValueString(), st.RevokeReason.ValueString()); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Failed to revoke agent", err.Error())
	}
}
