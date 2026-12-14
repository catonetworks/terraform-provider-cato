package categorygroup

import (
	"context"
	"slices"

	cato_models "github.com/catonetworks/cato-go-sdk/models"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func MappedGroupsPlanModifier() planmodifier.Object {
	return mappedGroupsPlanModifier{}
}

type mappedGroupsPlanModifier struct{}

func (mappedGroupsPlanModifier) Description(context.Context) string {
	return "Preserve the refreshed mapped groups when the configured custom categories are unchanged."
}

func (m mappedGroupsPlanModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (mappedGroupsPlanModifier) PlanModifyObject(ctx context.Context, req planmodifier.ObjectRequest, resp *planmodifier.ObjectResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() || req.StateValue.IsNull() || req.StateValue.IsUnknown() {
		return
	}
	planAttrs := req.PlanValue.Attributes()
	mapped, ok := planAttrs["mapped_groups"].(types.Set)
	if !ok || !mapped.IsUnknown() {
		return
	}
	stateAttrs := req.StateValue.Attributes()
	priorGroups, ok := stateAttrs["mapped_groups"].(types.Set)
	if !ok || priorGroups.IsUnknown() {
		return
	}
	configCategories, _ := req.ConfigValue.Attributes()["custom_category"].(types.Set)
	priorCategories, _ := stateAttrs["custom_category"].(types.Set)
	if !sameConfiguredCategories(configCategories, priorCategories) {
		return
	}
	planAttrs["mapped_groups"] = priorGroups
	obj, diags := types.ObjectValue(req.PlanValue.AttributeTypes(ctx), planAttrs)
	resp.Diagnostics.Append(diags...)
	if !diags.HasError() {
		resp.PlanValue = obj
	}
}

func sameConfiguredCategories(configured, prior types.Set) bool {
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
