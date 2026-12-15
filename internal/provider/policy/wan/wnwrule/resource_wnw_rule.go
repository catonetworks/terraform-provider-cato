package wnwrule

import (
	"context"
	"fmt"

	clientv2 "github.com/Yamashou/gqlgenc/clientv2"
	cato_go_sdk "github.com/catonetworks/cato-go-sdk"
	cato_models "github.com/catonetworks/cato-go-sdk/models"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	path "github.com/hashicorp/terraform-plugin-framework/path"
	resource "github.com/hashicorp/terraform-plugin-framework/resource"
	types "github.com/hashicorp/terraform-plugin-framework/types"
	tflog "github.com/hashicorp/terraform-plugin-log/tflog"

	catoclient "github.com/catonetworks/terraform-provider-cato/internal/provider/shared/catoclient"
	sharedpolicy "github.com/catonetworks/terraform-provider-cato/internal/provider/shared/policy"
	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/policy/categorygroup"
	utils "github.com/catonetworks/terraform-provider-cato/internal/provider/shared/utils"
)

var (
	_ resource.Resource                = &wanNetworkRuleResource{}
	_ resource.ResourceWithConfigure   = &wanNetworkRuleResource{}
	_ resource.ResourceWithImportState = &wanNetworkRuleResource{}
	_ resource.ResourceWithModifyPlan  = &wanNetworkRuleResource{}
)

func (r *wanNetworkRuleResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	categorygroup.KeepWanExceptionNamesOnNoOp(ctx, req, resp)
}

func NewWanNetworkRuleResource() resource.Resource {
	return &wanNetworkRuleResource{}
}

type wanNetworkRuleResource struct {
	client *catoclient.Service

	apiClient ResourceClient
}

func (r *wanNetworkRuleResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_wnw_rule"
}

func (r *wanNetworkRuleResource) Configure(_ context.Context, req resource.ConfigureRequest, _ *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	r.client = req.ProviderData.(*catoclient.Service)
}

func (r *wanNetworkRuleResource) ImportState(
	ctx context.Context,
	req resource.ImportStateRequest,
	resp *resource.ImportStateResponse,
) {
	resource.ImportStatePassthroughID(ctx, path.Root("rule").AtName("id"), req, resp)
}

func (r *wanNetworkRuleResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan Rule
	diags := req.Plan.Get(ctx, &plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	prior := types.Object{}
	input, mapping := r.prepareMutation(ctx, plan, prior, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Warn(ctx, "TFLOG_WARN_WAN_input.create", map[string]interface{}{
		"OUTPUT": utils.InterfaceToJSONString(input.create),
	})

	createRuleResponse, mapping, groupWriteFallback, err := r.addRule(ctx, plan, input.create, mapping, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Warn(ctx, "TFLOG_WARN_WAN_createRuleResponse", map[string]interface{}{
		"OUTPUT": utils.InterfaceToJSONString(createRuleResponse),
	})

	if err != nil {
		resp.Diagnostics.AddError(
			"Catov2 API PolicyWanNetworkAddRule error",
			err.Error(),
		)
		return
	}

	resultAdd := createRuleResponse.GetPolicy().GetWanNetwork().GetAddRule()
	if err := sharedpolicy.MutationResult(resultAdd.GetStatus(), resultAdd.GetErrors()); err != nil {
		resp.Diagnostics.AddError("API Error Creating Resource", err.Error())
		return
	}

	// Publish policy revision (align with WAN FW behavior)
	tflog.Info(ctx, "publishing new rule")
	_, err = r.resourceAPI().PolicyWanNetworkPublishPolicyRevision(ctx, r.client.AccountId)
	if err != nil {
		resp.Diagnostics.AddError(
			"Catov2 API PolicyWanNetworkPublishPolicyRevision error",
			err.Error(),
		)
		return
	}

	effectiveRuleID := resultAdd.GetRule().GetRule().GetID()
	currentRule, _ := r.readPolicyRule(ctx, effectiveRuleID, &resp.Diagnostics)
	if currentRule == nil {
		return
	}

	// Hydrate ruleInput from api response
	ruleInputRead, hydrateDiags := hydrateWanNetworkRuleState(ctx, plan, currentRule, mapping)
	resp.Diagnostics.Append(hydrateDiags...)
	convertCreateInput(currentRule, &ruleInputRead)
	tflog.Info(ctx, "ruleInputRead - "+fmt.Sprintf("%v", ruleInputRead))

	// Handle exceptions correlation manually to preserve plan structure
	ruleObject := convertCreateInput2(ctx, plan, &diags, &ruleInputRead)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.Rule = ruleObject

	// Set the complete plan to state
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	if resp.Private != nil {
		mapping.SaveMigrationMappings(ctx, resp.State, "application", resp.Private, &resp.Diagnostics)
		categorygroup.SaveGroupWriteFallback(ctx, resp.Private, groupWriteFallback,
			mapping != nil && categorygroup.RuleHasReferences(plan.Rule, "custom_category"), &resp.Diagnostics)
	}
}

func (r *wanNetworkRuleResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state Rule
	diags := req.State.Get(ctx, &state)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Query WAN Network policy
	body, err := r.resourceAPI().WanNetworkPolicy(ctx, r.client.AccountId)
	if err != nil {
		resp.Diagnostics.AddError(
			"Catov2 API WanNetworkPolicy error",
			err.Error(),
		)
		return
	}

	id, _ := state.Rule.Attributes()["id"].(types.String)
	ruleID := id.ValueString()
	if ruleID == "" {
		resp.Diagnostics.AddError("Invalid rule state", "The rule ID is missing from Terraform state.")
		return
	}
	policy := body.GetPolicy().GetWanNetwork()
	if policy == nil {
		resp.Diagnostics.AddError("Cannot read WAN Network rule", "The API response did not contain the policy.")
		return
	}

	// Find the rule in the policy
	ruleList := policy.GetPolicy().GetRules()
	ruleExist := false
	var currentRule *cato_go_sdk.WanNetworkPolicy_Policy_WanNetwork_Policy_Rules_Rule
	for _, ruleListItem := range ruleList {
		rule := ruleListItem.GetRule()
		if rule.GetID() == ruleID {
			ruleExist = true
			currentRule = rule
			break
		}
	}

	// Remove resource if it doesn't exist anymore
	if !ruleExist {
		tflog.Warn(ctx, "WAN Network rule not found, resource removed")
		resp.State.RemoveResource(ctx)
		return
	}

	tflog.Debug(ctx, "WAN Network rule found, hydrating state", map[string]interface{}{
		"rule_id": ruleID,
	})

	// Hydrate the state from the API response
	mapping := categorygroup.ForReadAfterGroupWrite(
		ctx, r.resourceAPI(), r.client.AccountId, state.Rule, req.Private, &resp.Diagnostics,
	)
	if resp.Diagnostics.HasError() {
		return
	}
	ruleInput, hydrateDiags := hydrateWanNetworkRuleState(ctx, state, currentRule, mapping)
	resp.Diagnostics.Append(hydrateDiags...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Handle exceptions correlation manually to preserve state structure
	convertReadState(ctx, state, &diags, &ruleInput)

	// Set the rule attribute in state
	diags = resp.State.SetAttribute(ctx, path.Root("rule"), ruleInput)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Hard code LAST_IN_POLICY position as the API does not return any value
	// This supports the use case of bulk rule import/export
	curAtObj, diagstmp := convertReadState2(ctx, state, &diags, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("at"), curAtObj)...)
	resp.Diagnostics.Append(diagstmp...)
	if resp.Private != nil {
		mapping.SaveMigrationMappings(ctx, resp.State, "application", resp.Private, &resp.Diagnostics)
	}
}

func (r *wanNetworkRuleResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, previous Rule
	var diags diag.Diagnostics
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &previous)...)
	if resp.Diagnostics.HasError() {
		return
	}
	prior := previous.Rule
	input, mapping := r.prepareMutation(ctx, plan, prior, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// Extract rule ID from plan
	updateInput := convertUpdateInput(ctx, plan, &diags, input, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	if updateInput.ID == "" {
		resp.Diagnostics.AddError("Cannot update policy rule", "The rule ID is missing from the plan.")
		return
	}

	tflog.Warn(ctx, "TFLOG_WARN_WAN_NW_input.update", map[string]interface{}{
		"OUTPUT": utils.InterfaceToJSONString(updateInput),
	})

	updateRuleResponse, mapping, groupWriteFallback, err := r.updateRule(ctx, plan, prior, updateInput, mapping, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	if err != nil {
		resp.Diagnostics.AddError(
			"Catov2 API PolicyWanNetworkUpdateRule error",
			err.Error(),
		)
		return
	}

	tflog.Warn(ctx, "TFLOG_WARN_WAN_NW_input.update.response", map[string]interface{}{
		"OUTPUT": utils.InterfaceToJSONString(updateRuleResponse),
	})

	resultUpdate := updateRuleResponse.GetPolicy().GetWanNetwork().GetUpdateRule()
	if err := sharedpolicy.MutationResult(resultUpdate.GetStatus(), resultUpdate.GetErrors()); err != nil {
		resp.Diagnostics.AddError("Cannot update policy rule", err.Error())
		return
	}

	// Publish policy revision after update
	tflog.Info(ctx, "publishing updated rule")
	_, err = r.resourceAPI().PolicyWanNetworkPublishPolicyRevision(ctx, r.client.AccountId)
	if err != nil {
		resp.Diagnostics.AddError(
			"Catov2 API PolicyWanNetworkPublishPolicyRevision error",
			err.Error(),
		)
		return
	}

	currentRule, _ := r.readPolicyRule(ctx, updateInput.ID, &resp.Diagnostics)
	if currentRule == nil {
		return
	}

	// Hydrate ruleInput from api response
	ruleInputRead, hydrateDiags := hydrateWanNetworkRuleState(ctx, plan, currentRule, mapping)
	resp.Diagnostics.Append(hydrateDiags...)
	ruleObject := convertUpdateInput2(ctx, plan, &diags, currentRule, &ruleInputRead)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.Rule = ruleObject

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	if resp.Private != nil {
		mapping.SaveMigrationMappings(ctx, resp.State, "application", resp.Private, &resp.Diagnostics)
		categorygroup.SaveGroupWriteFallback(ctx, resp.Private, groupWriteFallback,
			mapping != nil && categorygroup.RuleHasReferences(plan.Rule, "custom_category"), &resp.Diagnostics)
	}
}

func (r *wanNetworkRuleResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state Rule
	diags := req.State.Get(ctx, &state)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Extract rule ID from state
	removeInput := convertDeleteInput(ctx, state, &diags, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	deleteRuleResponse, err := r.resourceAPI().PolicyWanNetworkRemoveRule(ctx, removeInput, r.client.AccountId)
	if err != nil {
		resp.Diagnostics.AddError(
			"Catov2 API PolicyWanNetworkRemoveRule error",
			err.Error(),
		)
		return
	}

	if deleteRuleResponse.Policy.WanNetwork.RemoveRule.Status != cato_models.PolicyMutationStatusSuccess {
		for _, item := range deleteRuleResponse.Policy.WanNetwork.RemoveRule.GetErrors() {
			resp.Diagnostics.AddError(
				"API Error Deleting Resource",
				fmt.Sprintf("%s : %s", *item.ErrorCode, *item.ErrorMessage),
			)
		}
		return
	}

	// Publish policy revision after update
	tflog.Info(ctx, "publishing updated rule")
	_, err = r.resourceAPI().PolicyWanNetworkPublishPolicyRevision(ctx, r.client.AccountId)
	if err != nil {
		resp.Diagnostics.AddError(
			"Catov2 API PolicyWanNetworkPublishPolicyRevision error",
			err.Error(),
		)
		return
	}
}

func (r *wanNetworkRuleResource) addRule(
	ctx context.Context, plan Rule, input cato_models.WanNetworkAddRuleInput, mapping categorygroup.Mapping, diags *diag.Diagnostics,
) (*cato_go_sdk.PolicyWanNetworkAddRule, categorygroup.Mapping, bool, error) {
	api := r.resourceAPI()
	response, err := api.PolicyWanNetworkAddRule(ctx, input, r.client.AccountId)
	if err != nil {
		return response, mapping, false, err
	}
	result := response.GetPolicy().GetWanNetwork().GetAddRule()
	if result.GetRule().GetRule().GetID() != "" ||
		!categorygroup.RejectedMappedGroups(mapping, plan.Rule, result.GetStatus(), result.GetErrors()) {
		return response, mapping, false, nil
	}
	legacy, legacyDiags := hydrateWanNetworkRuleAPI(ctx, plan, types.Object{}, nil)
	diags.Append(legacyDiags...)
	if diags.HasError() {
		return nil, nil, false, nil
	}
	legacy.create.At = input.At
	response, err = api.PolicyWanNetworkAddRule(ctx, legacy.create, r.client.AccountId)
	return response, nil, true, err
}

func (r *wanNetworkRuleResource) updateRule(
	ctx context.Context, plan Rule, prior types.Object, input cato_models.WanNetworkUpdateRuleInput,
	mapping categorygroup.Mapping, diags *diag.Diagnostics,
) (*cato_go_sdk.PolicyWanNetworkUpdateRule, categorygroup.Mapping, bool, error) {
	api := r.resourceAPI()
	response, err := api.PolicyWanNetworkUpdateRule(ctx, input, r.client.AccountId)
	if err != nil {
		return response, mapping, false, err
	}
	result := response.GetPolicy().GetWanNetwork().GetUpdateRule()
	if !categorygroup.RejectedMappedGroups(mapping, plan.Rule, result.GetStatus(), result.GetErrors()) {
		return response, mapping, false, nil
	}
	legacy, _ := r.hydrateMutation(ctx, plan, prior, nil, diags)
	if diags.HasError() {
		return nil, nil, false, nil
	}
	legacy.update.ID = input.ID
	response, err = api.PolicyWanNetworkUpdateRule(ctx, legacy.update, r.client.AccountId)
	return response, nil, true, err
}

func (r *wanNetworkRuleResource) prepareMutation(
	ctx context.Context,
	plan Rule,
	prior types.Object,
	diags *diag.Diagnostics,
) (hydrateWanNetworkAPITypes, categorygroup.Mapping) {
	mapping := categorygroup.ForMutation(ctx, r.resourceAPI(), r.client.AccountId, plan.Rule, prior, diags)
	if diags.HasError() {
		return hydrateWanNetworkAPITypes{}, nil
	}
	return r.hydrateMutation(ctx, plan, prior, mapping, diags)
}

func (r *wanNetworkRuleResource) hydrateMutation(
	ctx context.Context, plan Rule, prior types.Object, mapping categorygroup.Mapping, diags *diag.Diagnostics,
) (hydrateWanNetworkAPITypes, categorygroup.Mapping) {
	clears := mapping.GroupsToClear(plan.Rule, prior, "application", func(id string) categorygroup.AppliedGroups {
		return r.appliedApplicationGroupIDs(ctx, id, diags)
	})
	if diags.HasError() {
		return hydrateWanNetworkAPITypes{}, nil
	}
	if clears.Unsupported {
		mapping = nil
	}
	input, inputDiags := hydrateWanNetworkRuleAPI(ctx, plan, prior, mapping)
	diags.Append(inputDiags...)
	if !diags.HasError() {
		prepareApplicationGroupClears(input.update.Rule, clears)
	}
	return input, mapping
}

func prepareApplicationGroupClears(rule *cato_models.WanNetworkUpdateRuleDataInput, clears categorygroup.GroupClears) {
	if clears.Rule.Any() {
		if rule.Application == nil {
			rule.Application = &cato_models.WanNetworkRuleApplicationUpdateInput{}
		}
	}
	if app := rule.Application; app != nil {
		clears.ApplyRule(&app.CustomCategory, &app.Group)
	}
	for index, exception := range rule.Exceptions {
		if fields, ok := clears.Exceptions[index]; ok {
			if exception.Application == nil {
				exception.Application = &cato_models.WanNetworkRuleApplicationInput{}
			}
			fields.Apply(&exception.Application.CustomCategory, &exception.Application.Group)
		}
	}
}

func (r *wanNetworkRuleResource) appliedApplicationGroupIDs(
	ctx context.Context, id string, diags *diag.Diagnostics,
) categorygroup.AppliedGroups {
	rule, unsupported := r.readPolicyRule(ctx, id, diags, categorygroup.ProbeGroupField("WanNetworkRuleApplication"))
	exceptions := make(map[string][]string)
	for _, exception := range rule.GetExceptions() {
		name := exception.GetName()
		exceptions[name] = append(exceptions[name], categorygroup.GroupIDs(exception.GetApplication().GetGroup())...)
	}
	return categorygroup.AppliedGroups{
		Rule: categorygroup.GroupIDs(rule.GetApplication().GetGroup()), Exceptions: exceptions, Unsupported: unsupported,
	}
}

func (r *wanNetworkRuleResource) readPolicyRule(
	ctx context.Context, ruleID string, diags *diag.Diagnostics, probe ...clientv2.RequestInterceptor,
) (*cato_go_sdk.WanNetworkPolicy_Policy_WanNetwork_Policy_Rules_Rule, bool) {
	if ruleID == "" {
		diags.AddError("Cannot read WAN Network rule", "The API did not return a rule ID.")
		return nil, false
	}
	var body *cato_go_sdk.WanNetworkPolicy
	err := sharedpolicy.WithTransientReadRetry(ctx, "WanNetworkPolicy rule read", func() error {
		var err error
		body, err = r.resourceAPI().WanNetworkPolicy(ctx, r.client.AccountId, probe...)
		return err
	})
	if len(probe) > 0 && categorygroup.MatchesGroupFieldError(err, "WanNetworkRuleApplication") {
		return nil, true
	}
	if err != nil {
		diags.AddError("Catov2 API WanNetworkPolicy error", err.Error())
		return nil, false
	}
	for _, item := range body.GetPolicy().GetWanNetwork().GetPolicy().GetRules() {
		rule := item.GetRule()
		if rule.GetID() == ruleID {
			return rule, false
		}
	}
	diags.AddError("Cannot read WAN Network rule", fmt.Sprintf("Rule %q was missing from the policy.", ruleID))
	return nil, false
}
