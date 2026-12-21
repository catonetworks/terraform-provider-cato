package connectionslasitesettings

import (
	"context"

	models "github.com/catonetworks/cato-go-sdk/models"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/catoclient"
	nc "github.com/catonetworks/terraform-provider-cato/internal/provider/shared/networkconfig"
)

type siteSettingsResource struct {
	client    *catoclient.Service
	apiClient ResourceClient
}

// NewConnectionSLASiteSettingsResource returns the site override resource.
func NewConnectionSLASiteSettingsResource() resource.Resource { return &siteSettingsResource{} }

func (r *siteSettingsResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_connection_sla_site_settings"
}

func (r *siteSettingsResource) Configure(_ context.Context, req resource.ConfigureRequest, _ *resource.ConfigureResponse) {
	if req.ProviderData != nil {
		r.client = req.ProviderData.(*catoclient.Service)
	}
}

func (r *siteSettingsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !checkSiteID(req.ID, &resp.Diagnostics) {
		return
	}
	current, exists := r.readSite(ctx, req.ID, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	if !exists || !hasOverrides(current) {
		resp.Diagnostics.AddError("Site has no overrides", "Import requires a site with at least one saved Connection SLA override.")
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, r.model(req.ID, current))...)
}

func (r *siteSettingsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state siteSettingsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.checkIdentity(state, &resp.Diagnostics) {
		return
	}
	current, exists := r.readSite(ctx, state.SiteID.ValueString(), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	current = projectGroups(current, state.SLAGroups)
	if !exists || !hasOverrides(current) {
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, r.model(state.SiteID.ValueString(), current))...)
}

func (r *siteSettingsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	r.apply(ctx, req.Config, req.Plan, nc.SLAObjects(nil), &resp.State, &resp.Diagnostics)
}

func (r *siteSettingsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var state siteSettingsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.checkIdentity(state, &resp.Diagnostics) {
		return
	}
	var plan siteSettingsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if plan.SiteID != state.SiteID {
		resp.Diagnostics.AddAttributeError(path.Root("site_id"), "Site mismatch", "Changing site identity requires replacement.")
		return
	}
	r.apply(ctx, req.Config, req.Plan, state.SLAGroups, &resp.State, &resp.Diagnostics)
}

func (r *siteSettingsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state siteSettingsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.checkIdentity(state, &resp.Diagnostics) {
		return
	}
	siteID := state.SiteID.ValueString()
	current, exists := r.readSite(ctx, siteID, &resp.Diagnostics)
	if resp.Diagnostics.HasError() || !exists {
		return
	}
	empty := nc.SLAObjects(nil)
	input, changed := buildSitePatch(siteID, empty, state.SLAGroups, current)
	if changed {
		r.writeSite(ctx, siteID, input, empty, state.SLAGroups, &resp.Diagnostics)
	}
}

func (r *siteSettingsResource) checkIdentity(state siteSettingsModel, diags *diag.Diagnostics) bool {
	return nc.CheckAccount(r.client.AccountId, state.AccountID, diags) && checkSiteID(state.SiteID.ValueString(), diags)
}

func (r *siteSettingsResource) model(siteID string, settings nc.SLAGroups) siteSettingsModel {
	id := types.StringValue(siteID)
	return siteSettingsModel{ID: id, SiteID: id, AccountID: types.StringValue(r.client.AccountId), SLAGroups: settings}
}

func (r *siteSettingsResource) readSite(ctx context.Context, siteID string, diags *diag.Diagnostics) (nc.SLAGroups, bool) {
	empty := nc.SLAObjects(nil)
	ref := models.SiteRefInput{By: models.ObjectRefByID, Input: siteID}
	result, err := r.resourceAPI().NetworkConfigConnectionSLASiteSettings(ctx, r.client.AccountId,
		models.NetworkConfigConnectionSLASiteSettingsInput{Site: &ref})
	if err != nil {
		absent, lookupErr := nc.ConfirmSiteParentAbsent(ctx, r.resourceAPI(), r.client.AccountId, siteID, "siteSettings", err)
		if !absent {
			nc.APIError(diags, "connectionSla.siteSettings", lookupErr)
		}
		return empty, false
	}
	if !nc.RequirePayload(result != nil && result.NetworkConfig != nil, diags) {
		return empty, false
	}
	item := result.NetworkConfig.ConnectionSLA.SiteSettings
	if item == nil {
		return empty, true
	}
	if !nc.RequirePayload(item.Site.ID == siteID, diags) {
		return empty, false
	}
	return readGroups(item), true
}

func (r *siteSettingsResource) apply(
	ctx context.Context, config tfsdk.Config, plan tfsdk.Plan,
	previous nc.SLAGroups, state *tfsdk.State, diags *diag.Diagnostics,
) {
	var configured, planned siteSettingsModel
	diags.Append(config.Get(ctx, &configured)...)
	diags.Append(plan.Get(ctx, &planned)...)
	if diags.HasError() || !checkSiteID(planned.SiteID.ValueString(), diags) {
		return
	}
	groups := nc.ResolveSLAConfig(configured.SLAGroups, planned.SLAGroups, diags)
	nc.ValidateSLAConfig(groups, true, diags)
	if diags.HasError() {
		return
	}
	siteID := planned.SiteID.ValueString()
	current, exists := r.readSite(ctx, siteID, diags)
	if diags.HasError() {
		return
	}
	if !exists {
		diags.AddError("Site does not exist", "The selected site no longer exists in the provider account.")
		return
	}
	checkExistingOverrides(groups, previous, current, diags)
	if diags.HasError() {
		return
	}
	input, changed := buildSitePatch(siteID, groups, previous, current)
	if changed {
		current = r.writeSite(ctx, siteID, input, groups, previous, diags)
	}
	if diags.HasError() {
		return
	}
	// Record the confirmed ownership even if the mode derived by the API differs from the request.
	diags.Append(state.Set(ctx, r.model(siteID, projectGroups(current, groups)))...)
	nc.CheckSLAMode(groups, current, diags)
}

func (r *siteSettingsResource) writeSite(
	ctx context.Context, siteID string, input models.NetworkConfigConnectionSLAUpdateSiteSettingsInput,
	configured, previous nc.SLAGroups, diags *diag.Diagnostics,
) nc.SLAGroups {
	result, err := r.resourceAPI().NetworkConfigConnectionSLAUpdateSiteSettings(ctx, r.client.AccountId, input)
	if err != nil {
		// Preserve state. A subsequent operation will read before it attempts another write.
		nc.APIError(diags, "connectionSla.updateSiteSettings", err)
		return nc.SLAObjects(nil)
	}
	payload := result.GetNetworkConfig().GetConnectionSLA().GetUpdateSiteSettings()
	if payload == nil || payload.SiteSettings == nil || len(payload.SiteSettings) > 1 ||
		(len(payload.SiteSettings) == 1 && (payload.SiteSettings[0] == nil || payload.SiteSettings[0].Site.ID != siteID)) {
		nc.RequirePayload(false, diags)
		return nc.SLAObjects(nil)
	}
	current, exists := r.readSite(ctx, siteID, diags)
	if !exists && hasOverrides(configured) && !diags.HasError() {
		diags.AddError("Site missing after update", "The site disappeared while applying the Connection SLA settings.")
		return current
	}
	if !diags.HasError() {
		checkOverridesWritten(configured, previous, current, diags)
	}
	return current
}
