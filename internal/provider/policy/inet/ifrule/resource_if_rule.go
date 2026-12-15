package ifrule

import (
	"context"
	"fmt"
	"strings"

	cato_go_sdk "github.com/catonetworks/cato-go-sdk"
	cato_models "github.com/catonetworks/cato-go-sdk/models"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	path "github.com/hashicorp/terraform-plugin-framework/path"
	resource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	types "github.com/hashicorp/terraform-plugin-framework/types"
	tflog "github.com/hashicorp/terraform-plugin-log/tflog"

	catoclient "github.com/catonetworks/terraform-provider-cato/internal/provider/shared/catoclient"
	sharedpolicy "github.com/catonetworks/terraform-provider-cato/internal/provider/shared/policy"
	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/policy/categorygroup"
	utils "github.com/catonetworks/terraform-provider-cato/internal/provider/shared/utils"
)

var (
	_ resource.Resource                = &InternetFwRuleResource{}
	_ resource.ResourceWithConfigure   = &InternetFwRuleResource{}
	_ resource.ResourceWithImportState = &InternetFwRuleResource{}
	_ resource.ResourceWithModifyPlan  = &InternetFwRuleResource{}
)

func (r *InternetFwRuleResource) ModifyPlan(_ context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	categorygroup.KeepMappedGroupsOnNoOp(req, resp)
}

type InternetFwRuleResource struct {
	Client    *catoclient.Service
	IfwClient InternetFirewallPolicyClient

	apiClient ResourceClient
}

func NewInternetFwRuleResource() resource.Resource {
	return &InternetFwRuleResource{}
}

func (r *InternetFwRuleResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_if_rule"
}

func (r *InternetFwRuleResource) Configure(_ context.Context, req resource.ConfigureRequest, _ *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}

	r.Client = req.ProviderData.(*catoclient.Service)
}

func (r *InternetFwRuleResource) ImportState(
	ctx context.Context,
	req resource.ImportStateRequest,
	resp *resource.ImportStateResponse,
) {
	// Accept either "<rule-id>" (main-policy rule) or "<sub-policy-id>/<rule-id>"
	// (sub-policy rule).
	if subID, ruleID, ok := strings.Cut(req.ID, "/"); ok {
		if subID == "" || ruleID == "" {
			resp.Diagnostics.AddError(
				"Invalid import ID",
				"expected \"<rule-id>\" or \"<sub-policy-id>/<rule-id>\"",
			)
			return
		}
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("sub_policy_id"), subID)...)
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("rule").AtName("id"), ruleID)...)
		return
	}
	resource.ImportStatePassthroughID(ctx, path.Root("rule").AtName("id"), req, resp)
}

//nolint:gocyclo
func (r *InternetFwRuleResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan InternetFirewallRule
	diags := req.Plan.Get(ctx, &plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	input, diags := HydrateIfwRuleAPI(ctx, plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	mapping, readGroups := r.prepareDestinationGroups(ctx, plan.Rule, types.Object{}, &input, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// When the rule is owned by a sub-policy, anchor its position before the
	// sub-policy cleanup rule so the API places it inside the sub-policy. The
	// sub-policy has no policy-level position of its own, so any policy-level
	// position from config would otherwise land the rule in the main policy.
	if !plan.SubPolicyID.IsNull() && !plan.SubPolicyID.IsUnknown() {
		subID := plan.SubPolicyID.ValueString()
		anchorBody, err := r.resourceAPI().PolicyInternetFirewall(ctx, &cato_models.InternetFirewallPolicyInput{}, r.Client.AccountId)
		if err != nil {
			resp.Diagnostics.AddError("Catov2 API PolicyInternetFirewall error", err.Error())
			return
		}
		convertCreateValues(&input, subID, anchorBody, &resp.Diagnostics)
		if resp.Diagnostics.HasError() {
			return
		}
	}

	tflog.Warn(ctx, "TFLOG_WARN_IFW_input.create", map[string]interface{}{
		"OUTPUT": utils.InterfaceToJSONString(input.Create),
	})

	// Creating new rule
	createRuleResponse, err := r.resourceAPI().PolicyInternetFirewallAddRule(ctx, input.Create, r.Client.AccountId)
	if err != nil {
		resp.Diagnostics.AddError(
			"Catov2 API PolicyInternetFirewallAddRule error",
			err.Error(),
		)
		return
	}

	tflog.Warn(ctx, "TFLOG_WARN_IFW_createRuleResponse", map[string]interface{}{
		"OUTPUT": utils.InterfaceToJSONString(createRuleResponse),
	})

	// A name collision does not prove ownership. Require an explicit import
	// instead of overwriting a rule that may belong to another configuration.
	if createRuleResponse.Policy.InternetFirewall.AddRule.Status != cato_models.PolicyMutationStatusSuccess {
		for _, item := range createRuleResponse.Policy.InternetFirewall.AddRule.GetErrors() {
			code, message := "", ""
			if item.ErrorCode != nil {
				code = *item.ErrorCode
			}
			if item.ErrorMessage != nil {
				message = *item.ErrorMessage
			}
			if code == "ruleNameAlreadyExists" {
				message += "; import the existing rule explicitly to manage it with this resource"
			}
			resp.Diagnostics.AddError("API Error Creating Resource", fmt.Sprintf("%s : %s", code, message))
		}
		if !resp.Diagnostics.HasError() {
			resp.Diagnostics.AddError("API Error Creating Resource", "Rule creation did not succeed.")
		}
		return
	}
	effectiveRuleID := createRuleResponse.GetPolicy().GetInternetFirewall().GetAddRule().GetRule().GetRule().GetID()

	// Publishing new rule
	tflog.Info(ctx, "publishing new rule")
	publishDataIfEnabled := &cato_models.PolicyPublishRevisionInput{}
	_, err = r.resourceAPI().PolicyInternetFirewallPublishPolicyRevision(
		ctx,
		&cato_models.InternetFirewallPolicyMutationInput{},
		publishDataIfEnabled,
		r.Client.AccountId,
	)
	if err != nil {
		resp.Diagnostics.AddError(
			"Catov2 API PolicyInternetFirewallPublishPolicyRevision error",
			err.Error(),
		)
		return
	}

	r.writeAppliedRuleState(ctx, plan, effectiveRuleID, readGroups, mapping, &resp.State, &resp.Diagnostics)
	if resp.Private != nil {
		categorygroup.Mapping(mapping).SaveMigrationMappings(ctx, resp.State, "destination", resp.Private, &resp.Diagnostics)
	}
}

func (r *InternetFwRuleResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state InternetFirewallRule
	diags := req.State.Get(ctx, &state)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	queryIfwPolicy := &cato_models.InternetFirewallPolicyInput{}
	body, err := r.resourceAPI().PolicyInternetFirewall(ctx, queryIfwPolicy, r.Client.AccountId)
	if err != nil {
		resp.Diagnostics.AddError(
			"Catov2 API PolicyInternetFirewall error",
			err.Error(),
		)
		return
	}

	// Retrieve rule ID
	rule := convertReadState2(ctx, state, &diags)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	if rule.ID.ValueString() == "" {
		resp.Diagnostics.AddError("Invalid rule state", "The rule ID is missing from Terraform state.")
		return
	}

	policy := body.GetPolicy().GetInternetFirewall()
	if policy == nil {
		resp.Diagnostics.AddError("Cannot read Internet Firewall rule", "The API response did not contain the policy.")
		return
	}
	ruleList := policy.GetPolicy().GetRules()
	ruleExist := false
	currentRule := &cato_go_sdk.Policy_Policy_InternetFirewall_Policy_Rules_Rule{}
	currentSubPolicyID := types.StringNull()
	for _, ruleListItem := range ruleList {
		if ruleListItem.GetRule().GetID() == rule.ID.ValueString() {
			convertReadValues(&ruleExist, &currentRule, &currentSubPolicyID, ruleListItem)

			break
		}
	}

	// remove resource if it doesn't exist anymore
	if !ruleExist {
		tflog.Warn(ctx, "internet firewall rule not found, resource removed")
		resp.State.RemoveResource(ctx)
		return
	}

	tflog.Warn(ctx, "TFLOG_WARN_IFW.readResponse", map[string]interface{}{
		"OUTPUT": utils.InterfaceToJSONString(currentRule),
	})

	groups := r.readCurrentDestinationGroups(ctx, state, currentRule.ID, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	ruleInput := hydrateIfwRuleState(ctx, state, currentRule, groups, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("rule"), ruleInput)...)

	// Reflect the sub-policy that currently owns the rule so config drift forces
	// replacement (sub_policy_id is immutable).
	diags = resp.State.SetAttribute(ctx, path.Root("sub_policy_id"), currentSubPolicyID)
	resp.Diagnostics.Append(diags...)

	// Check if position is set in state, if not default to LAST_IN_POLICY
	// Hard coding LAST_IN_POLICY position as the API does not return any value and
	// hardcoding position supports the use case of bulk rule import/export
	// getting around state changes for the position field
	curAtObj, diagstmp := convertReadState3(ctx, state, &diags, &resp.Diagnostics)
	diags = resp.State.SetAttribute(ctx, path.Root("at"), curAtObj)
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(diagstmp...)
	if resp.Private != nil {
		categorygroup.Mapping(groups.mapping).SaveMigrationMappings(ctx, resp.State, "destination", resp.Private, &resp.Diagnostics)
	}
}

func (r *InternetFwRuleResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan InternetFirewallRule
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	input, diags := HydrateIfwRuleAPI(ctx, plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	var priorRule types.Object
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("rule"), &priorRule)...)
	if resp.Diagnostics.HasError() {
		return
	}
	mapping, readGroups := r.prepareDestinationGroups(ctx, plan.Rule, priorRule, &input, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// setting input for moving rule
	inputMoveRule, ruleInput := convertUpdateInput(ctx, plan, &diags, &resp.Diagnostics)
	resp.Diagnostics.Append(diags...)

	// settings other rule attributes
	if resp.Diagnostics.HasError() {
		return
	}
	inputMoveRule.ID = ruleInput.ID.ValueString()
	if inputMoveRule.ID == "" {
		resp.Diagnostics.AddError("Cannot update policy rule", "The rule ID is missing from the plan.")
		return
	}
	input.Update.ID = inputMoveRule.ID

	// Move rule
	moveRule, err := r.resourceAPI().PolicyInternetFirewallMoveRule(
		ctx,
		&cato_models.InternetFirewallPolicyMutationInput{},
		inputMoveRule,
		r.Client.AccountId,
	)
	if err != nil {
		resp.Diagnostics.AddError(
			"Catov2 API PolicyInternetFirewallMoveRule error",
			err.Error(),
		)
		return
	}

	resultMove := moveRule.GetPolicy().GetInternetFirewall().GetMoveRule()
	if err := sharedpolicy.MutationResult(resultMove.GetStatus(), resultMove.GetErrors()); err != nil {
		resp.Diagnostics.AddError("Cannot move policy rule", err.Error())
		return
	}

	tflog.Warn(ctx, "TFLOG_WARN_IFW_input.update", map[string]interface{}{
		"OUTPUT": utils.InterfaceToJSONString(input.Update),
	})

	// Update new rule
	updateRuleResponse, err := r.resourceAPI().PolicyInternetFirewallUpdateRule(
		ctx,
		&cato_models.InternetFirewallPolicyMutationInput{},
		input.Update,
		r.Client.AccountId,
	)
	if err != nil {
		resp.Diagnostics.AddError(
			"Catov2 API PolicyInternetFirewallUpdateRule error",
			err.Error(),
		)
		return
	}

	resultUpdate := updateRuleResponse.GetPolicy().GetInternetFirewall().GetUpdateRule()
	if err := sharedpolicy.MutationResult(resultUpdate.GetStatus(), resultUpdate.GetErrors()); err != nil {
		resp.Diagnostics.AddError("Cannot update policy rule", err.Error())
		return
	}

	// Publishing new rule
	tflog.Info(ctx, "publishing new rule")
	publishDataIfEnabled := &cato_models.PolicyPublishRevisionInput{}
	_, err = r.resourceAPI().PolicyInternetFirewallPublishPolicyRevision(
		ctx,
		&cato_models.InternetFirewallPolicyMutationInput{},
		publishDataIfEnabled,
		r.Client.AccountId,
	)
	if err != nil {
		resp.Diagnostics.AddError(
			"Catov2 API PolicyInternetFirewallPublishPolicyRevision error",
			err.Error(),
		)
		return
	}

	r.writeAppliedRuleState(ctx, plan, input.Update.ID, readGroups, mapping, &resp.State, &resp.Diagnostics)
	if resp.Private != nil {
		categorygroup.Mapping(mapping).SaveMigrationMappings(ctx, resp.State, "destination", resp.Private, &resp.Diagnostics)
	}
}

func (r *InternetFwRuleResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state InternetFirewallRule
	diags := req.State.Get(ctx, &state)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Retrieve rule ID
	rule := convertDeleteInput(ctx, state, &diags)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	removeMutations, removeRule := convertDeleteInput2(rule)
	tflog.Debug(ctx, "internet_fw_policy delete", map[string]interface{}{
		"query": utils.InterfaceToJSONString(removeMutations),
		"input": utils.InterfaceToJSONString(removeRule),
	})

	_, err := r.resourceAPI().PolicyInternetFirewallRemoveRule(ctx, removeMutations, removeRule, r.Client.AccountId)
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to connect or request the Catov2 API",
			err.Error(),
		)
		return
	}

	publishDataIfEnabled := &cato_models.PolicyPublishRevisionInput{}
	_, err = r.resourceAPI().PolicyInternetFirewallPublishPolicyRevision(
		ctx,
		&cato_models.InternetFirewallPolicyMutationInput{},
		publishDataIfEnabled,
		r.Client.AccountId,
	)
	if err != nil {
		resp.Diagnostics.AddError(
			"Catov2 API Delete/PolicyInternetFirewallPublishPolicyRevision error",
			err.Error(),
		)
		return
	}
}

func (r *InternetFwRuleResource) prepareDestinationGroups(
	ctx context.Context,
	rule, priorRule types.Object,
	input *HydrateIfwAPITypes,
	diags *diag.Diagnostics,
) (categoryGroupMapping, bool) {
	mapping := categoryGroupMapping(categorygroup.ForRuleMutation(
		ctx, r.resourceAPI(), r.Client.AccountId, rule, priorRule, "destination", diags,
	))
	if diags.HasError() {
		return nil, false
	}
	groupClears := categorygroup.Mapping(mapping).GroupsToClear(rule, priorRule, "destination",
		func(id string) categorygroup.AppliedGroups {
			return r.appliedDestinationGroupRefs(ctx, id, diags)
		})
	if diags.HasError() {
		return nil, false
	}
	if groupClears.Unsupported {
		mapping = nil
	}
	usesMappedCategories := mapping != nil && ruleHasDestinationReferences(rule, "custom_category")
	if usesMappedCategories {
		mapping.apply(input, diags)
	}
	clearGroup, clearCategory := destinationClearFields(rule, priorRule, categorygroup.Mapping(mapping), groupClears)
	prepareDestinationClears(input.Update.Rule, clearGroup, clearCategory)
	prepareExceptionDestinationGroupClears(input.Update.Rule.Exceptions, groupClears.Exceptions)
	prepareExceptionClears(input.Update.Rule, rule, priorRule)

	return mapping, ruleHasDestinationReferences(rule, "group") || !groupClears.Unsupported &&
		(clearGroup || len(groupClears.Exceptions) > 0 || usesMappedCategories || ruleHasDestinationReferences(priorRule, "group"))
}

func destinationClearFields(
	plan, prior types.Object, mapping categorygroup.Mapping, clears categorygroup.GroupClears,
) (group, category bool) {
	destination, _ := plan.Attributes()["destination"].(types.Object)
	previous, _ := prior.Attributes()["destination"].(types.Object)
	if clears.Unsupported || clears.Rule.CustomCategory || destination.IsUnknown() ||
		destinationHasReferences(destination, "custom_category") {
		return clears.Rule.Group, clears.Rule.CustomCategory
	}
	if destinationHasReferences(destination, "group") {
		return clears.Rule.Group, categorygroup.ReplacesCategoriesWithGroups(previous, true)
	}
	return clears.Rule.Group || mapping.ClearsGroups(previous), clears.Rule.CustomCategory || mapping.ClearsLegacyCategories(previous)
}

func prepareExceptionDestinationGroupClears(
	exceptions []*cato_models.InternetFirewallRuleExceptionInput, clears map[int]categorygroup.ReferenceClear,
) {
	for index, exception := range exceptions {
		fields, ok := clears[index]
		if !ok {
			continue
		}
		if exception.Destination == nil {
			exception.Destination = &cato_models.InternetFirewallDestinationInput{}
		}
		fields.Apply(&exception.Destination.CustomCategory, &exception.Destination.Group)
	}
}

func (r *InternetFwRuleResource) appliedDestinationGroupRefs(
	ctx context.Context, id string, diags *diag.Diagnostics,
) categorygroup.AppliedGroups {
	rule, err := r.resourceAPI().PolicyInternetFirewallDestinationGroups(ctx, r.Client.AccountId, id)
	if categorygroup.MatchesSchemaError(err, `Cannot query field "group" on type "InternetFirewallDestination".`) {
		return categorygroup.AppliedGroups{Unsupported: true}
	}
	if err != nil {
		diags.AddError("Cannot read Internet Firewall destination groups", err.Error())
		return categorygroup.AppliedGroups{}
	}
	if rule == nil {
		diags.AddError("Cannot read Internet Firewall destination groups", fmt.Sprintf("Rule %q was missing from the policy.", id))
		return categorygroup.AppliedGroups{}
	}
	exceptions := make(map[string][]string, len(rule.Exceptions))
	for _, exception := range rule.Exceptions {
		if exception != nil && exception.Destination != nil {
			exceptions[exception.Name] = append(exceptions[exception.Name], categorygroup.GroupRefIDs(exception.Destination.Group)...)
		}
	}
	groups := categorygroup.AppliedGroups{Exceptions: exceptions}
	if rule.Destination != nil {
		groups.Rule = categorygroup.GroupRefIDs(rule.Destination.Group)
	}
	return groups
}

func prepareExceptionClears(update *cato_models.InternetFirewallUpdateRuleDataInput, plan, priorRule types.Object) {
	exceptions, _ := plan.Attributes()["exceptions"].(types.Set)
	priorExceptions, _ := priorRule.Attributes()["exceptions"].(types.Set)
	if !exceptions.IsUnknown() && len(exceptions.Elements()) == 0 && len(priorExceptions.Elements()) > 0 {
		update.Exceptions = []*cato_models.InternetFirewallRuleExceptionInput{}
	}
}

func prepareDestinationClears(rule *cato_models.InternetFirewallUpdateRuleDataInput, clearGroup, clearCategory bool) {
	if !clearGroup && !clearCategory {
		return
	}
	if rule.Destination == nil {
		rule.Destination = &cato_models.InternetFirewallDestinationUpdateInput{}
	}
	if clearGroup {
		rule.Destination.Group = []*cato_models.GroupRefInput{}
		if len(rule.Destination.CustomCategory) == 0 {
			rule.Destination.CustomCategory = nil
		}
	}
	if clearCategory {
		rule.Destination.CustomCategory = []*cato_models.CustomCategoryRefInput{}
	}
}

func (r *InternetFwRuleResource) writeAppliedRuleState(
	ctx context.Context,
	plan InternetFirewallRule,
	ruleID string,
	readGroups bool,
	mapping categoryGroupMapping,
	state *tfsdk.State,
	diags *diag.Diagnostics,
) {
	if ruleID == "" {
		diags.AddError("Cannot read applied Internet Firewall rule", "The API did not return a rule ID.")
		return
	}
	// Retry transient reads after publishing to avoid leaving a live rule out of state.
	api := r.resourceAPI()
	var body *cato_go_sdk.Policy
	err := sharedpolicy.WithTransientReadRetry(ctx, "PolicyInternetFirewall post-mutation read", func() error {
		var err error
		body, err = api.PolicyInternetFirewall(ctx, &cato_models.InternetFirewallPolicyInput{}, r.Client.AccountId)
		return err
	})
	if err != nil {
		diags.AddError("Catov2 API PolicyInternetFirewall error", err.Error())
		return
	}

	for _, item := range body.GetPolicy().GetInternetFirewall().GetPolicy().GetRules() {
		rule := item.GetRule()
		if rule.GetID() != ruleID {
			continue
		}

		groups := r.readAppliedDestinationGroups(ctx, ruleID, readGroups, mapping, diags)
		if diags.HasError() {
			return
		}
		plan.Rule = internetFirewallRuleObjectFromResponse(ctx, plan, diags, rule, groups)
		if !diags.HasError() {
			diags.Append(state.Set(ctx, plan)...)
		}
		return
	}
	diags.AddError("Internet Firewall rule not found", fmt.Sprintf("Rule %q was missing from the policy after publish.", ruleID))
}

func (r *InternetFwRuleResource) readAppliedDestinationGroups(
	ctx context.Context, ruleID string, readGroups bool, mapping categoryGroupMapping, diags *diag.Diagnostics,
) destinationGroupState {
	if !readGroups {
		return destinationGroupState{}
	}
	api := r.resourceAPI()
	var rule *cato_models.InternetFirewallRule
	err := sharedpolicy.WithTransientReadRetry(ctx, "Internet Firewall destination groups post-mutation read", func() error {
		var err error
		rule, err = api.PolicyInternetFirewallDestinationGroups(ctx, r.Client.AccountId, ruleID)
		return err
	})
	if err != nil {
		diags.AddError("Cannot read Internet Firewall destination groups", err.Error())
	} else if rule == nil {
		diags.AddError("Cannot read Internet Firewall destination groups", fmt.Sprintf("Rule %q was missing from the policy.", ruleID))
	}
	return destinationGroupState{rule: rule, mapping: mapping}
}

func (r *InternetFwRuleResource) readCurrentDestinationGroups(
	ctx context.Context, state InternetFirewallRule, ruleID string, diags *diag.Diagnostics,
) destinationGroupState {
	hasCategories := ruleHasDestinationReferences(state.Rule, "custom_category")

	api := r.resourceAPI()
	var mapping categoryGroupMapping
	if hasCategories {
		mapping = categoryGroupMapping(categorygroup.Load(ctx, api, r.Client.AccountId, diags))
		if diags.HasError() {
			return destinationGroupState{}
		}
	}
	rule, err := api.PolicyInternetFirewallDestinationGroups(ctx, r.Client.AccountId, ruleID)
	if categorygroup.MatchesSchemaError(err, `Cannot query field "group" on type "InternetFirewallDestination".`) {
		return destinationGroupState{mapping: mapping}
	}
	if err != nil {
		diags.AddError("Cannot read Internet Firewall destination groups", err.Error())
		return destinationGroupState{}
	}
	if rule == nil {
		diags.AddError("Cannot read Internet Firewall destination groups", fmt.Sprintf("Rule %q was missing from the policy.", ruleID))
	}

	return destinationGroupState{rule: rule, mapping: mapping}
}
