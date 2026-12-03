package planmodifiers

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"

	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/idname"
	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/utils"
)

// IDNamePlanModifier returns a plan modifier for ID/Name reference objects
func IDNamePlanModifier(optional ...bool) planmodifier.Object {
	return idNamePlanModifier{optional: false}
}
func IDNamePlanModifierOptional() planmodifier.Object {
	return idNamePlanModifier{optional: true}
}

// idNamePlanModifier implements the plan modifier.
type idNamePlanModifier struct{ optional bool }

// Description returns a human-readable description of the plan modifier.
func (m idNamePlanModifier) Description(_ context.Context) string {
	return "Once set, the value of this attribute in state will not change."
}

// MarkdownDescription returns a markdown description of the plan modifier.
func (m idNamePlanModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

// PlanModifyString implements the plan modification logic.
//
//nolint:gocyclo
func (m idNamePlanModifier) PlanModifyObject(ctx context.Context, req planmodifier.ObjectRequest, resp *planmodifier.ObjectResponse) {
	var cfg, state *idname.Ref
	var plan idname.Ref

	// Do nothing if there is an unknown configuration value, otherwise interpolation gets messed up.
	if req.ConfigValue.IsUnknown() {
		return
	}
	if utils.CheckErr(&resp.Diagnostics, req.ConfigValue.As(ctx, &cfg, basetypes.ObjectAsOptions{})) {
		return
	}
	if cfg == nil { // removed from the config
		if req.StateValue.IsNull() {
			return
		}
		resp.PlanValue = types.ObjectNull(idname.RefAttrTypes)
		return
	}

	// Ensure there is exactly one name or id in the config
	if cfg.Name.IsNull() && cfg.ID.IsNull() {
		if m.optional {
			return
		}
		resp.Diagnostics.AddError("idName reference error in "+req.Path.String(),
			"'name' or 'id' must be defined in the config "+req.Path.String())
	}
	// When BOTH id and name are present, prefer id and treat name as derived.
	// A fully-hydrated reference (id+name) legitimately reaches here from a
	// state-sourced value (e.g. lifecycle ignore_changes) or a passthrough
	// config; hard-failing broke those cases. The id is the stable key, so we
	// drop the name and resolve as id-keyed below (name becomes authoritative
	// from the API on apply).
	if !cfg.Name.IsNull() && !cfg.ID.IsNull() {
		cfg.Name = types.StringNull()
	}

	// Do nothing if there is no state value.
	if req.StateValue.IsNull() {
		return
	}

	if utils.CheckErr(&resp.Diagnostics, req.StateValue.As(ctx, &state, basetypes.ObjectAsOptions{})) {
		return
	}

	// Name is configured
	if !cfg.Name.IsNull() {
		// if Name is in the state and it is the same, use the known ID value (if available)
		if state != nil && utils.HasValue(state.Name) && state.Name.ValueString() == cfg.Name.ValueString() {
			resp.PlanValue = req.StateValue
			return
		}
		// Name is different -> set ID as unknown
		plan.Name = cfg.Name
		plan.ID = types.StringUnknown()
		planObj, diag := types.ObjectValueFrom(ctx, idname.RefAttrTypes, plan)
		if utils.CheckErr(&resp.Diagnostics, diag) {
			return
		}
		resp.PlanValue = planObj
		return
	}

	// ID is configured
	// if ID is in the state and it is the same, use the known Name value (if available)
	if state != nil && utils.HasValue(state.ID) && state.ID.ValueString() == cfg.ID.ValueString() {
		resp.PlanValue = req.StateValue
		return
	}
	// ID is different -> set Name as unknown
	plan.Name = types.StringUnknown()
	plan.ID = cfg.ID
	planObj, diag := types.ObjectValueFrom(ctx, idname.RefAttrTypes, plan)
	if utils.CheckErr(&resp.Diagnostics, diag) {
		return
	}
	resp.PlanValue = planObj
}
