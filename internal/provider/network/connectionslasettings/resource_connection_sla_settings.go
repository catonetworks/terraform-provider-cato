package connectionslasettings

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/catoclient"
	nc "github.com/catonetworks/terraform-provider-cato/internal/provider/shared/networkconfig"
)

type settingsResource struct {
	client    *catoclient.Service
	apiClient ResourceClient
}

// NewConnectionSLASettingsResource returns the account Connection SLA resource.
func NewConnectionSLASettingsResource() resource.Resource { return &settingsResource{} }

func (r *settingsResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_connection_sla_settings"
}

func (r *settingsResource) Configure(_ context.Context, req resource.ConfigureRequest, _ *resource.ConfigureResponse) {
	if req.ProviderData != nil {
		r.client = req.ProviderData.(*catoclient.Service)
	}
}

func (r *settingsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	nc.ImportAccount(ctx, r.client.AccountId, req, resp)
}

func (r *settingsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state settingsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !nc.CheckAccount(r.client.AccountId, state.ID, &resp.Diagnostics) {
		return
	}
	if value := r.readSettings(ctx, &resp.Diagnostics); !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, &value)...)
	}
}

func (r *settingsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	r.apply(ctx, req.Config, req.Plan, &resp.State, &resp.Diagnostics)
}

func (r *settingsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var state settingsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !nc.CheckAccount(r.client.AccountId, state.ID, &resp.Diagnostics) {
		return
	}
	r.apply(ctx, req.Config, req.Plan, &resp.State, &resp.Diagnostics)
}

func (r *settingsResource) Delete(context.Context, resource.DeleteRequest, *resource.DeleteResponse) {
	// The account settings persist when Terraform relinquishes management.
}

func (r *settingsResource) readSettings(ctx context.Context, diags *diag.Diagnostics) settingsModel {
	result, err := r.resourceAPI().NetworkConfigConnectionSLASettings(ctx, r.client.AccountId)
	if err != nil {
		nc.APIError(diags, "connectionSla.settings", err)
		return settingsModel{}
	}
	item := result.GetNetworkConfig().GetConnectionSLA().GetSettings()
	if !nc.RequirePayload(item != nil && item.ID != "", diags) {
		return settingsModel{}
	}
	return settingsModel{ID: types.StringValue(r.client.AccountId), SettingsID: types.StringValue(item.ID), SLAGroups: readGroups(item)}
}

func (r *settingsResource) apply(ctx context.Context, config tfsdk.Config, plan tfsdk.Plan, state *tfsdk.State, diags *diag.Diagnostics) {
	var configured, planned settingsModel
	diags.Append(config.Get(ctx, &configured)...)
	diags.Append(plan.Get(ctx, &planned)...)
	if diags.HasError() {
		return
	}
	groups := nc.ResolveSLAConfig(configured.SLAGroups, planned.SLAGroups, diags)
	nc.ValidateSLAConfig(groups, false, diags)
	if diags.HasError() {
		return
	}
	current := r.readSettings(ctx, diags)
	if diags.HasError() {
		return
	}
	input, changed := buildSettingsPatch(groups, current.SLAGroups)
	if changed {
		result, err := r.resourceAPI().NetworkConfigConnectionSLAUpdateSettings(ctx, r.client.AccountId, input)
		if err != nil {
			nc.APIError(diags, "connectionSla.updateSettings", err)
			return
		}
		saved := result.GetNetworkConfig().GetConnectionSLA().GetUpdateSettings()
		if !nc.RequirePayload(saved != nil && saved.Settings.ID == current.SettingsID.ValueString(), diags) {
			return
		}
		readback := r.readSettings(ctx, diags)
		if diags.HasError() || !nc.RequirePayload(readback.SettingsID == current.SettingsID, diags) {
			return
		}
		current = readback
	}
	nc.CheckSLAMode(groups, current.SLAGroups, diags)
	if !diags.HasError() {
		diags.Append(state.Set(ctx, &current)...)
	}
}
