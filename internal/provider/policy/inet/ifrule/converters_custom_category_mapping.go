package ifrule

import (
	"context"
	"fmt"

	cato_models "github.com/catonetworks/cato-go-sdk/models"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"

	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/idname"
	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/policy/categorygroup"
)

type categoryGroupMapping categorygroup.Mapping

func destinationHasReferences(destination types.Object, field string) bool {
	refs, _ := destination.Attributes()[field].(types.Set)
	return len(refs.Elements()) > 0
}

func ruleHasDestinationReferences(rule types.Object, field string) bool {
	destination, _ := rule.Attributes()["destination"].(types.Object)
	if destinationHasReferences(destination, field) {
		return true
	}

	exceptions, _ := rule.Attributes()["exceptions"].(types.Set)
	for _, item := range exceptions.Elements() {
		exception := item.(types.Object)
		destination, _ := exception.Attributes()["destination"].(types.Object)
		if destinationHasReferences(destination, field) {
			return true
		}
	}
	return false
}

// apply translates both the rule and any exceptions using the same account mapping.
func (m categoryGroupMapping) apply(input *HydrateIfwAPITypes, diags *diag.Diagnostics) {
	rule := input.Create.Rule
	m.applyDestination(rule.Destination, "rule.destination.custom_category", diags)
	if rule.Destination != nil && input.Update.Rule.Destination != nil && len(rule.Destination.Group) > 0 {
		input.Update.Rule.Destination.Group = rule.Destination.Group
		// Clear categories that a rule created before the migration can still store.
		input.Update.Rule.Destination.CustomCategory = []*cato_models.CustomCategoryRefInput{}
	}
	for i, exception := range rule.Exceptions {
		field := fmt.Sprintf("rule.exceptions[%q].destination.custom_category", exception.Name)
		if exception.Destination != nil && len(exception.Destination.CustomCategory) > 0 {
			m.applyDestination(exception.Destination, field, diags)
			input.Update.Rule.Exceptions[i].Destination.Group = exception.Destination.Group
			input.Update.Rule.Exceptions[i].Destination.CustomCategory = nil
		}
	}
}

func (m categoryGroupMapping) applyDestination(
	destination *cato_models.InternetFirewallDestinationInput, field string, diags *diag.Diagnostics,
) {
	if destination == nil || len(destination.CustomCategory) == 0 {
		return
	}

	destination.Group = categorygroup.Mapping(m).GroupInputs(destination.CustomCategory, field, diags)
	destination.CustomCategory = nil
}

type destinationGroupState struct {
	rule     *cato_models.InternetFirewallRule
	mapping  categoryGroupMapping
	embedded bool
}

func (s destinationGroupState) forRule() []*cato_models.GroupRef {
	if s.rule == nil || s.rule.Destination == nil {
		return nil
	}
	return s.rule.Destination.Group
}

func (s destinationGroupState) forException(name string) []*cato_models.GroupRef {
	if s.rule == nil {
		return nil
	}
	for _, exception := range s.rule.Exceptions {
		if exception != nil && exception.Name == name && exception.Destination != nil {
			return exception.Destination.Group
		}
	}
	return nil
}

func exceptionDestination(exceptions types.Set, name string) types.Object {
	for _, item := range exceptions.Elements() {
		exception := item.(types.Object).Attributes()
		exceptionName, _ := exception["name"].(types.String)
		destination, _ := exception["destination"].(types.Object)
		if exceptionName.ValueString() == name {
			return destination
		}
	}
	return types.Object{}
}

func (s destinationGroupState) references(
	ctx context.Context,
	categories types.Set,
	groups []*cato_models.GroupRef,
	prior types.Object,
	diags *diag.Diagnostics,
) (categorySet, groupSet, mappedGroups types.Set) {
	parsedGroups := categorygroup.GroupSet(ctx, groups, diags)
	priorCategories, _ := prior.Attributes()["custom_category"].(types.Set)
	return categorygroup.Mapping(s.mapping).StateReferences(ctx, priorCategories, categories, parsedGroups, diags)
}

func decodeDestination(
	ctx context.Context, value types.Object, diags *diag.Diagnostics,
) PolicyPolicyInternetFirewallPolicyRulesRuleDestination {
	attrs := value.Attributes()
	if _, ok := attrs["group"]; !ok && attrs != nil {
		// Sub-policy scope and cleanup rules use the shared destination schema without groups.
		attrs["group"] = types.SetNull(idname.RefObjectType)
		attrs["mapped_groups"] = types.SetNull(idname.RefObjectType)
		normalized, normalizeDiags := types.ObjectValue(IfwDestAttrTypes, attrs)
		diags.Append(normalizeDiags...)
		if normalizeDiags.HasError() {
			return PolicyPolicyInternetFirewallPolicyRulesRuleDestination{}
		}
		value = normalized
	}
	var destination PolicyPolicyInternetFirewallPolicyRulesRuleDestination
	diags.Append(value.As(ctx, &destination, basetypes.ObjectAsOptions{})...)
	return destination
}

func (s destinationGroupState) destinationObject(attrs map[string]attr.Value) (types.Object, diag.Diagnostics) {
	if s.embedded {
		delete(attrs, "group")
		delete(attrs, "mapped_groups")
		return types.ObjectValue(EmbeddedRuleAttrTypes["destination"].(types.ObjectType).AttrTypes, attrs)
	}
	return types.ObjectValue(IfwDestAttrTypes, attrs)
}

func (s destinationGroupState) exceptionType() types.ObjectType {
	if s.embedded {
		return EmbeddedRuleAttrTypes["exceptions"].(types.SetType).ElemType.(types.ObjectType)
	}
	return IfwExceptionObjectType
}
