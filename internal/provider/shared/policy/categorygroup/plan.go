package categorygroup

import (
	"context"
	"slices"

	cato_models "github.com/catonetworks/cato-go-sdk/models"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/idname"
)

// KeepMappedGroupsOnNoOp runs after the schema's plan modifiers. Restore the
// refreshed mapping when it is the only difference from state. Updates leave
// the mapping unknown because the API can return a different mapping at apply.
func KeepMappedGroupsOnNoOp(req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	keepStateOnNoOp(resp.Plan.Raw, req.State.Raw, resp)
}

func keepStateOnNoOp(plan, state tftypes.Value, resp *resource.ModifyPlanResponse) {
	if plan.IsNull() || state.IsNull() || plan.Equal(state) {
		return
	}
	planned, err := withoutMappedGroups(plan)
	if err != nil {
		resp.Diagnostics.AddError("Cannot compare planned mapped groups", err.Error())
		return
	}
	prior, err := withoutMappedGroups(state)
	if err != nil {
		resp.Diagnostics.AddError("Cannot compare prior mapped groups", err.Error())
		return
	}
	if planned.Equal(prior) {
		resp.Plan.Raw = state
	}
}

// KeepWanExceptionNamesOnNoOp compares a plan with the API names for unchanged
// unnamed exceptions. Keep those names only if the whole rule is unchanged.
func KeepWanExceptionNamesOnNoOp(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	candidate := resp.Plan
	if candidate.Raw.IsNull() || req.State.Raw.IsNull() || candidate.Raw.Equal(req.State.Raw) {
		return
	}
	exceptionsPath := path.Root("rule").AtName("exceptions")
	var configured, planned, prior types.Set
	if !req.Config.GetAttribute(ctx, exceptionsPath, &configured).HasError() &&
		!candidate.GetAttribute(ctx, exceptionsPath, &planned).HasError() &&
		!req.State.GetAttribute(ctx, exceptionsPath, &prior).HasError() {
		exceptions, changed := withPriorExceptionNames(ctx, configured, planned, prior)
		if changed && candidate.SetAttribute(ctx, exceptionsPath, exceptions).HasError() {
			candidate = resp.Plan
		}
	}
	keepStateOnNoOp(candidate.Raw, req.State.Raw, resp)
}

func withPriorExceptionNames(ctx context.Context, configured, planned, prior types.Set) (types.Set, bool) {
	const field = "application"
	matchCriteria := func(next, old types.Object) bool {
		return sameExceptionSelectors(next, old, field) &&
			SameConfiguredCategories(exceptionCategories(next, field), exceptionCategories(old, field))
	}
	configuredMatches := matchExceptions(configured, planned, matchCriteria)
	priorMatches := matchExceptions(planned, prior, matchCriteria)
	configElements, planElements, priorElements := configured.Elements(), planned.Elements(), prior.Elements()
	changed := false
	for configIndex, planIndex := range configuredMatches {
		priorIndex, matched := priorMatches[planIndex]
		if !matched {
			continue
		}
		configName, _ := configElements[configIndex].(types.Object).Attributes()["name"].(types.String)
		exception := planElements[planIndex].(types.Object)
		attrs := exception.Attributes()
		name, _ := attrs["name"].(types.String)
		if !configName.IsNull() || !name.IsUnknown() {
			continue
		}
		attrs["name"] = priorElements[priorIndex].(types.Object).Attributes()["name"]
		value, diags := types.ObjectValue(exception.AttributeTypes(ctx), attrs)
		if diags.HasError() {
			return planned, false
		}
		planElements[planIndex], changed = value, true
	}
	if !changed {
		return planned, false
	}
	value, diags := types.SetValue(planned.ElementType(ctx), planElements)
	return value, !diags.HasError()
}

func withoutMappedGroups(value tftypes.Value) (tftypes.Value, error) {
	return tftypes.Transform(value, func(path *tftypes.AttributePath, value tftypes.Value) (tftypes.Value, error) {
		steps := path.Steps()
		if len(steps) != 0 && steps[len(steps)-1] == tftypes.AttributeName("mapped_groups") {
			return tftypes.NewValue(value.Type(), nil), nil
		}
		return value, nil
	})
}

func EmptyMappedGroups() types.Set {
	return types.SetValueMust(idname.RefObjectType, nil)
}

func EmptyMappedGroupsPlanModifier() planmodifier.Object {
	return emptyMappedGroupsModifier{}
}

type emptyMappedGroupsModifier struct{}

func (emptyMappedGroupsModifier) Description(context.Context) string {
	return "Plan an empty mapped group set when the criteria have no custom categories."
}

func (m emptyMappedGroupsModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (emptyMappedGroupsModifier) PlanModifyObject(ctx context.Context, req planmodifier.ObjectRequest, resp *planmodifier.ObjectResponse) {
	if req.PlanValue.IsNull() || req.PlanValue.IsUnknown() || req.ConfigValue.IsUnknown() {
		return
	}
	criteria := req.ConfigValue
	if criteria.IsNull() {
		criteria = req.PlanValue
	}
	categories, ok := criteria.Attributes()["custom_category"].(types.Set)
	if !ok || categories.IsUnknown() || len(categories.Elements()) > 0 {
		return
	}
	attrs := req.PlanValue.Attributes()
	attrs["mapped_groups"] = EmptyMappedGroups()
	value, diags := types.ObjectValue(req.PlanValue.AttributeTypes(ctx), attrs)
	resp.Diagnostics.Append(diags...)
	if !diags.HasError() {
		resp.PlanValue = value
	}
}

// SameConfiguredCategories reports whether the configured category selectors match the resolved state references.
func SameConfiguredCategories(configured, prior types.Set) bool {
	if configured.IsUnknown() || prior.IsUnknown() {
		return false
	}
	configuredRefs, priorRefs := configured.Elements(), prior.Elements()
	if len(configuredRefs) != len(priorRefs) {
		return false
	}
	for _, value := range configuredRefs {
		ref := categoryReference(value)
		if ref == nil {
			return false
		}
		index := slices.IndexFunc(priorRefs, func(priorValue attr.Value) bool {
			attrs := priorValue.(types.Object).Attributes()
			key := "id"
			if ref.By == cato_models.ObjectRefByName {
				key = "name"
			}
			refValue, _ := attrs[key].(types.String)
			return refValue.ValueString() == ref.Input
		})
		if index < 0 {
			return false
		}
		priorRefs = slices.Delete(priorRefs, index, index+1)
	}
	return true
}
