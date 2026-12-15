package acrule

import (
	"context"
	"fmt"

	cato "github.com/catonetworks/cato-go-sdk"
	cato_models "github.com/catonetworks/cato-go-sdk/models"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/idname"
	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/policy/categorygroup"
)

func acTypedRuleBlock(ruleType cato_models.ApplicationControlRuleType) string {
	switch ruleType {
	case cato_models.ApplicationControlRuleTypeApplication:
		return "application_rule"
	case cato_models.ApplicationControlRuleTypeData:
		return "data_rule"
	case cato_models.ApplicationControlRuleTypeFile:
		return "file_rule"
	default:
		return ""
	}
}

func acCategoryScope(rule types.Object, block string) types.Object {
	typed, _ := rule.Attributes()[block].(types.Object)
	app, _ := typed.Attributes()["application"].(types.Object)
	if app.IsNull() {
		app = types.ObjectNull(acApplicationAttrTypes)
	}
	id, _ := rule.Attributes()["id"].(types.String)
	return types.ObjectValueMust(map[string]attr.Type{
		"id": types.StringType, "application": acApplicationObjectType,
	}, map[string]attr.Value{"id": id, "application": app})
}

func acActiveBlock(rule types.Object) string {
	kind, _ := rule.Attributes()["rule_type"].(types.String)
	return acTypedRuleBlock(cato_models.ApplicationControlRuleType(kind.ValueString()))
}

type acCategoryMutation struct {
	mapping         categorygroup.Mapping
	configured      *cato_models.CustomCategoryRefInput
	appliedGroup    bool
	appliedCategory bool
}

func (r *applicationControlRuleResource) prepareCategoryMutation(
	ctx context.Context, plan, prior types.Object, config tfsdk.Config, diags *diag.Diagnostics,
) acCategoryMutation {
	block := acActiveBlock(plan)
	scope, priorScope := acCategoryScope(plan, block), acCategoryScope(prior, block)
	api := r.resourceAPI()
	mapping := categorygroup.ForMutation(ctx, api, r.client.AccountId, scope, types.Object{}, diags)
	configured := configuredApplicationCategory(ctx, config, block)
	if configured != nil && !mapping.HasAvailableGroup(configured) {
		mapping = nil
	}
	mutation := acCategoryMutation{mapping: mapping, configured: configured}
	app, oldApp := categorygroup.Application(scope), categorygroup.Application(priorScope)
	useGroup := categorygroup.HasReferences(app, "group")
	mapCategory := mapping != nil && categorygroup.HasReferences(app, "custom_category")
	inspectPrior := categorygroup.HasReferences(oldApp, "group") || categorygroup.HasReferences(oldApp, "mapped_groups") ||
		acLegacyCategoryChanges(app, oldApp)
	if diags.HasError() || !useGroup && !mapCategory && !inspectPrior {
		return mutation
	}

	policy, err := api.ApplicationControlPolicy(ctx, r.client.AccountId, categorygroup.ProbeGroupField(acApplicationSchemaType))
	if categorygroup.MatchesGroupFieldError(err, acApplicationSchemaType) {
		if useGroup {
			diags.AddError("Application group is unsupported", "The account's Application Control policy does not expose application groups.")
		}
		mutation.mapping = nil
		mutation.appliedCategory = categorygroup.HasReferences(oldApp, "custom_category")
		return mutation
	}
	if err != nil {
		diags.AddError("Cannot check Application Control application groups", err.Error())
		return mutation
	}
	id, _ := priorScope.Attributes()["id"].(types.String)
	mutation.appliedGroup, mutation.appliedCategory = acAppliedSelectors(policy, id.ValueString(), block, diags)
	return mutation
}

func configuredApplicationCategory(ctx context.Context, config tfsdk.Config, block string) *cato_models.CustomCategoryRefInput {
	var categories types.Set
	if config.Raw.IsNull() || config.GetAttribute(ctx, path.Root("rule").AtName(block).
		AtName("application").AtName("custom_category"), &categories).HasError() {
		return nil
	}
	var diags diag.Diagnostics
	refs := idname.PrepareIDNameSet[cato_models.CustomCategoryRefInput](ctx, categories, &diags)
	if len(refs) == 1 {
		return refs[0]
	}
	return nil
}

func acLegacyCategoryChanges(app, prior types.Object) bool {
	categories, _ := app.Attributes()["custom_category"].(types.Set)
	oldCategories, _ := prior.Attributes()["custom_category"].(types.Set)
	return len(oldCategories.Elements()) > 0 && !categorygroup.SameConfiguredCategories(categories, oldCategories)
}

func acAppliedSelectors(policy *cato.ApplicationControlPolicy, id, block string, diags *diag.Diagnostics) (group, category bool) {
	if id == "" {
		return false, false
	}
	rule := findApplicationControlRule(policy, id)
	if rule == nil {
		diags.AddError("Cannot read Application Control rule", fmt.Sprintf("Rule %q was missing from the policy.", id))
		return false, false
	}
	if acTypedRuleBlock(rule.RuleType) != block {
		return false, false
	}
	switch rule.RuleType {
	case cato_models.ApplicationControlRuleTypeApplication:
		app := rule.GetApplicationRule().GetApplication()
		return app.GetGroup() != nil, app.GetCustomCategory() != nil
	case cato_models.ApplicationControlRuleTypeData:
		app := rule.GetDataRule().GetApplication()
		return app.GetGroup() != nil, app.GetCustomCategory() != nil
	case cato_models.ApplicationControlRuleTypeFile:
		app := rule.GetFileRule().GetApplication()
		return app.GetGroup() != nil, app.GetCustomCategory() != nil
	default:
		return false, false
	}
}

func findApplicationControlRule(
	policy *cato.ApplicationControlPolicy, id string,
) *cato.ApplicationControlPolicy_Policy_ApplicationControl_Policy_Rules_Rule {
	if id == "" {
		return nil
	}
	for _, item := range policy.GetPolicy().GetApplicationControl().GetPolicy().GetRules() {
		if rule := item.GetRule(); rule.GetID() == id {
			return rule
		}
	}
	return nil
}

func (m acCategoryMutation) applyAdd(rule *cato_models.ApplicationControlAddRuleDataInput, diags *diag.Diagnostics) {
	var app *cato_models.ApplicationControlApplicationInput
	switch {
	case rule.ApplicationRule != nil:
		app = rule.ApplicationRule.Application
	case rule.DataRule != nil:
		app = rule.DataRule.Application
	case rule.FileRule != nil:
		app = rule.FileRule.Application
	}
	if app != nil {
		m.applyMapping(&app.CustomCategory, &app.Group, diags)
	}
}

func (m acCategoryMutation) applyUpdate(
	rule *cato_models.ApplicationControlUpdateRuleDataInput, diags *diag.Diagnostics,
) categorygroup.ReferenceClear {
	var app *cato_models.ApplicationControlApplicationUpdateInput
	switch {
	case rule.ApplicationRule != nil:
		app = rule.ApplicationRule.Application
	case rule.DataRule != nil:
		app = rule.DataRule.Application
	case rule.FileRule != nil:
		app = rule.FileRule.Application
	}
	if app == nil {
		return categorygroup.ReferenceClear{Group: m.appliedGroup, CustomCategory: m.appliedCategory}
	}
	m.applyMapping(&app.CustomCategory, &app.Group, diags)
	return categorygroup.ReferenceClear{
		Group: m.appliedGroup && app.Group == nil, CustomCategory: m.appliedCategory && app.CustomCategory == nil,
	}
}

func (m acCategoryMutation) applyMapping(
	cat **cato_models.CustomCategoryRefInput, group **cato_models.GroupRefInput, diags *diag.Diagnostics,
) {
	if *cat != nil && m.configured != nil {
		*cat = m.configured
	}
	if m.mapping != nil && *cat != nil {
		mapped := m.mapping.GroupInputs([]*cato_models.CustomCategoryRefInput{*cat}, "application.custom_category", diags)
		if len(mapped) > 0 {
			*cat, *group = nil, mapped[0]
		}
	}
}

func acRuleStateWithMapping(
	ctx context.Context, current *cato.ApplicationControlPolicy_Policy_ApplicationControl_Policy_Rules_Rule,
	prior types.Object, mapping categorygroup.Mapping, diags *diag.Diagnostics,
) types.Object {
	hydrated, hydrationDiags := hydrateApplicationControlRuleStateFromClient(ctx, current)
	diags.Append(hydrationDiags...)
	rule, objectDiags := applicationControlRuleRuleObjectFromPlan(hydrated)
	diags.Append(objectDiags...)
	if diags.HasError() || mapping == nil {
		return rule
	}
	block := acTypedRuleBlock(current.RuleType)
	attrs := rule.Attributes()
	typed, _ := attrs[block].(types.Object)
	app := categorygroup.Application(typed)
	if app.IsNull() {
		return rule
	}
	priorApp := categorygroup.Application(acCategoryScope(prior, block))
	appAttrs := app.Attributes()
	application, appDiags := mapping.ApplicationState(ctx, acApplicationAttrTypes, priorApp, appAttrs["group"].(types.Set), appAttrs)
	diags.Append(appDiags...)
	typedAttrs := typed.Attributes()
	typedAttrs["application"] = application
	updatedBlock, typedDiags := types.ObjectValue(applicationControlTypedRuleAttrTypes, typedAttrs)
	diags.Append(typedDiags...)
	attrs[block] = updatedBlock
	updatedRule, ruleDiags := types.ObjectValue(ApplicationControlRuleRuleAttrTypes, attrs)
	diags.Append(ruleDiags...)
	return updatedRule
}
