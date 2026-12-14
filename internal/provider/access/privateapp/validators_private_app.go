package privateapp

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/utils"
)

// An unpublished application has no generated domain. Leaving its omitted
// Optional+Computed domain unknown otherwise schedules an update on every plan.
type unpublishedDomainModifier struct{}

func (unpublishedDomainModifier) Description(context.Context) string {
	return "An omitted domain remains null when the application is unpublished."
}
func (m unpublishedDomainModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}
func (unpublishedDomainModifier) PlanModifyObject(ctx context.Context, req planmodifier.ObjectRequest, resp *planmodifier.ObjectResponse) {
	if !req.ConfigValue.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	var published types.Bool
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("published"), &published)...)
	if resp.Diagnostics.HasError() || published.IsNull() || published.IsUnknown() || published.ValueBool() {
		return
	}
	resp.PlanValue = types.ObjectNull(PublishedAppDomainTypes)
}

// A server-managed probe may be replaced or removed by an application update.
// Preserve it (including null) only when configured inputs are unchanged.
type probingDefaultsModifier struct{}

func (probingDefaultsModifier) Description(context.Context) string {
	return "Preserve unconfigured probing defaults only on an unchanged application."
}
func (m probingDefaultsModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}
func (probingDefaultsModifier) PlanModifyObject(ctx context.Context, req planmodifier.ObjectRequest, resp *planmodifier.ObjectResponse) {
	if !req.ConfigValue.IsNull() || !req.PlanValue.IsUnknown() || req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	var plan, state, config Model
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if privateAppConfiguredInputsEqual(plan, state, config) {
		resp.PlanValue = req.StateValue
	}
}

func privateAppConfiguredInputsEqual(plan, state, config Model) bool {
	pairs := [][2]attr.Value{
		{plan.Name, state.Name}, {plan.Description, state.Description},
		{plan.InternalAppAddress, state.InternalAppAddress}, {plan.AllowIcmpProtocol, state.AllowIcmpProtocol},
		{plan.ProbingEnabled, state.ProbingEnabled}, {plan.Published, state.Published},
	}
	for _, pair := range pairs {
		if !pair[0].Equal(pair[1]) {
			return false
		}
	}
	if !config.ProtocolPorts.IsNull() && !plan.ProtocolPorts.Equal(state.ProtocolPorts) {
		return false
	}
	if !config.PublishedAppDomain.IsNull() {
		if !utils.HasValue(plan.PublishedAppDomain) || !utils.HasValue(state.PublishedAppDomain) {
			return false
		}
		planned, prior := plan.PublishedAppDomain.Attributes(), state.PublishedAppDomain.Attributes()
		for _, name := range []string{"connector_group_name", "published_app_domain"} {
			if !planned[name].Equal(prior[name]) {
				return false
			}
		}
	}
	return true
}
