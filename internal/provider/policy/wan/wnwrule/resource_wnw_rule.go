package wnwrule

import (
	"context"
	"fmt"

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
)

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

	createRuleResponse, err := r.resourceAPI().PolicyWanNetworkAddRule(ctx, input.create, r.client.AccountId)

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

	// check for errors
	if createRuleResponse.Policy.WanNetwork.AddRule.Status != cato_models.PolicyMutationStatusSuccess {
		for _, item := range createRuleResponse.Policy.WanNetwork.AddRule.GetErrors() {
			resp.Diagnostics.AddError(
				"API Error Creating Resource",
				fmt.Sprintf("%s : %s", *item.ErrorCode, *item.ErrorMessage),
			)
		}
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

	effectiveRuleID := createRuleResponse.GetPolicy().GetWanNetwork().GetAddRule().GetRule().GetRule().GetID()
	currentRule := r.readAppliedRule(ctx, effectiveRuleID, &resp.Diagnostics)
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
	diags = resp.State.Set(ctx, plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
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
	mapping := categorygroup.ForRead(
		ctx, r.resourceAPI(), r.client.AccountId, state.Rule, &resp.Diagnostics,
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
	diags = resp.State.SetAttribute(ctx, path.Root("at"), curAtObj)
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(diagstmp...)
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

	updateRuleResponse, err := r.resourceAPI().PolicyWanNetworkUpdateRule(ctx, updateInput, r.client.AccountId)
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

	currentRule := r.readAppliedRule(ctx, updateInput.ID, &resp.Diagnostics)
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
	input, inputDiags := hydrateWanNetworkRuleAPI(ctx, plan, prior, mapping)
	diags.Append(inputDiags...)
	return input, mapping
}

func (r *wanNetworkRuleResource) readAppliedRule(
	ctx context.Context, ruleID string, diags *diag.Diagnostics,
) *cato_go_sdk.WanNetworkPolicy_Policy_WanNetwork_Policy_Rules_Rule {
	if ruleID == "" {
		diags.AddError("Cannot read applied WAN Network rule", "The API did not return a rule ID.")
		return nil
	}
	var body *cato_go_sdk.WanNetworkPolicy
	err := sharedpolicy.WithTransientReadRetry(ctx, "WanNetworkPolicy post-mutation read", func() error {
		var err error
		body, err = r.resourceAPI().WanNetworkPolicy(ctx, r.client.AccountId)
		return err
	})
	if err != nil {
		diags.AddError("Catov2 API WanNetworkPolicy error", err.Error())
		return nil
	}
	for _, item := range body.GetPolicy().GetWanNetwork().GetPolicy().GetRules() {
		rule := item.GetRule()
		if rule.GetID() == ruleID {
			return rule
		}
	}
	diags.AddError("Cannot read applied WAN Network rule", fmt.Sprintf("Rule %q was missing from the policy after publish.", ruleID))
	return nil
}
