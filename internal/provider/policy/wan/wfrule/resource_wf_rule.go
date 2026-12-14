package wfrule

import (
	"context"
	"fmt"
	"strings"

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
	_ resource.Resource                = &WanFwRuleResource{}
	_ resource.ResourceWithConfigure   = &WanFwRuleResource{}
	_ resource.ResourceWithImportState = &WanFwRuleResource{}
)

func NewWanFwRuleResource() resource.Resource {
	return &WanFwRuleResource{}
}

type WanFwRuleResource struct {
	client *catoclient.Service

	apiClient ResourceClient
}

func (r *WanFwRuleResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_wf_rule"
}

func (r *WanFwRuleResource) Configure(_ context.Context, req resource.ConfigureRequest, _ *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}

	r.client = req.ProviderData.(*catoclient.Service)
}

func (r *WanFwRuleResource) ImportState(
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

//nolint:gocyclo,funlen
func (r *WanFwRuleResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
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

	// When the rule is owned by a sub-policy, anchor its position before the
	// sub-policy cleanup rule so the API places it inside the sub-policy.
	if !plan.SubPolicyID.IsNull() && !plan.SubPolicyID.IsUnknown() {
		subID := plan.SubPolicyID.ValueString()
		anchorBody, err := r.resourceAPI().PolicyWanFirewall(ctx, &cato_models.WanFirewallPolicyInput{}, r.client.AccountId)
		if err != nil {
			resp.Diagnostics.AddError("Catov2 API PolicyWanFirewall error", err.Error())
			return
		}
		convertCreateValues(&input, subID, anchorBody, &resp.Diagnostics)
		if resp.Diagnostics.HasError() {
			return
		}
	}

	tflog.Warn(ctx, "TFLOG_WARN_WAN_input.create", map[string]interface{}{
		"OUTPUT": utils.InterfaceToJSONString(input.Create),
	})

	createRuleResponse, err := r.resourceAPI().PolicyWanFirewallAddRule(ctx, input.Create, r.client.AccountId)

	tflog.Warn(ctx, "TFLOG_WARN_WAN_createRuleResponse", map[string]interface{}{
		"OUTPUT": utils.InterfaceToJSONString(createRuleResponse),
	})

	if err != nil {
		resp.Diagnostics.AddError(
			"Catov2 API PolicyWanFirewallAddRule error",
			err.Error(),
		)
		return
	}

	// A name collision does not prove ownership. Require an explicit import
	// instead of overwriting a rule that may belong to another configuration.
	if createRuleResponse.Policy.WanFirewall.AddRule.Status != cato_models.PolicyMutationStatusSuccess {
		for _, item := range createRuleResponse.Policy.WanFirewall.AddRule.GetErrors() {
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
	effectiveRuleID := createRuleResponse.GetPolicy().GetWanFirewall().GetAddRule().GetRule().GetRule().GetID()

	// publishing new rule
	tflog.Info(ctx, "publishing new rule")
	publishDataIfEnabled := &cato_models.PolicyPublishRevisionInput{}
	_, err = r.resourceAPI().PolicyWanFirewallPublishPolicyRevision(ctx, publishDataIfEnabled, r.client.AccountId)
	if err != nil {
		resp.Diagnostics.AddError(
			"Catov2 API PolicyWanFirewallPublishPolicyRevision error",
			err.Error(),
		)
		return
	}

	currentRule := r.readAppliedRule(ctx, effectiveRuleID, &resp.Diagnostics)
	if currentRule == nil {
		return
	}

	// Hydrate ruleInput from api response
	groups := r.readAppliedApplicationGroups(ctx, currentRule.ID, plan.Rule, prior, mapping, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	ruleInputRead, hydrateDiags := hydrateWanRuleState(ctx, plan, currentRule, mapping, groups, true)
	resp.Diagnostics.Append(hydrateDiags...)
	populateWanRuleID(currentRule, &ruleInputRead)
	tflog.Info(ctx, "ruleInputRead - "+fmt.Sprintf("%v", ruleInputRead))

	// Handle exceptions correlation manually to preserve plan structure
	ruleObject := convertCreateInput4(ctx, plan, &diags, &ruleInputRead)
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
	resp.Diagnostics.Append(diags...)
}

func (r *WanFwRuleResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state Rule
	diags := req.State.Get(ctx, &state)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	queryWanPolicy := &cato_models.WanFirewallPolicyInput{}
	body, err := r.resourceAPI().PolicyWanFirewall(ctx, queryWanPolicy, r.client.AccountId)
	if err != nil {
		resp.Diagnostics.AddError(
			"Catov2 API PolicyWanFirewall error",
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
	policy := body.GetPolicy().GetWanFirewall()
	if policy == nil {
		resp.Diagnostics.AddError("Cannot read WAN Firewall rule", "The API response did not contain the policy.")
		return
	}

	ruleList := policy.GetPolicy().GetRules()
	ruleExist := false
	currentRule := &cato_go_sdk.Policy_Policy_WanFirewall_Policy_Rules_Rule{}
	currentSubPolicyID := types.StringNull()
	for _, ruleListItem := range ruleList {
		if ruleListItem.GetRule().GetID() == ruleID {
			convertReadValues2(&ruleExist, &currentRule, &currentSubPolicyID, ruleListItem)

			break
		}
	}

	// remove resource if it doesn't exist anymore
	if !ruleExist {
		tflog.Warn(ctx, "wan firewall rule not found, resource removed")
		resp.State.RemoveResource(ctx)
		return
	}

	tflog.Warn(ctx, "TFLOG_WARN_WAN_readRule.readResponse", map[string]interface{}{
		"OUTPUT": utils.InterfaceToJSONString(currentRule),
	})

	groups, mapping := r.readCurrentApplicationGroups(ctx, state.Rule, ruleID, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	ruleInput, hydrateDiags := hydrateWanRuleState(ctx, state, currentRule, mapping, groups, true)
	resp.Diagnostics.Append(hydrateDiags...)

	diags = resp.State.SetAttribute(ctx, path.Root("rule"), ruleInput)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(diags...)

	// Reflect the sub-policy that currently owns the rule so config drift forces
	// replacement (sub_policy_id is immutable).
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("sub_policy_id"), currentSubPolicyID)...)

	// Check if position is set in state, if not default to LAST_IN_POLICY
	// Hard coding LAST_IN_POLICY position as the API does not return any value and
	// hardcoding position supports the use case of bulk rule import/export
	// getting around state changes for the position field
	curAtObj, diagstmp := convertReadState2(ctx, state, &diags, &resp.Diagnostics)
	resp.Diagnostics.Append(diagstmp...)
	if resp.Diagnostics.HasError() {
		return
	}
	diags = resp.State.SetAttribute(ctx, path.Root("at"), curAtObj)
	resp.Diagnostics.Append(diags...)
}

//nolint:funlen
func (r *WanFwRuleResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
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

	// move rule
	moveRule, err := r.resourceAPI().PolicyWanFirewallMoveRule(ctx, inputMoveRule, r.client.AccountId)
	if err != nil {
		resp.Diagnostics.AddError(
			"Catov2 API PolicyWanFirewallMoveRule error",
			err.Error(),
		)
		return
	}

	resultMove := moveRule.GetPolicy().GetWanFirewall().GetMoveRule()
	if err := sharedpolicy.MutationResult(resultMove.GetStatus(), resultMove.GetErrors()); err != nil {
		resp.Diagnostics.AddError("Cannot move policy rule", err.Error())
		return
	}

	tflog.Warn(ctx, "TFLOG_WARN_WAN_input.update", map[string]interface{}{
		"OUTPUT": utils.InterfaceToJSONString(input.Update),
	})

	// updating rule
	updateRuleResponse, err := r.resourceAPI().PolicyWanFirewallUpdateRule(ctx, input.Update, r.client.AccountId)
	tflog.Warn(ctx, "TFLOG_WARN_WAN_updateRuleResponse", map[string]interface{}{
		"OUTPUT": utils.InterfaceToJSONString(updateRuleResponse),
	})

	if err != nil {
		resp.Diagnostics.AddError(
			"Catov2 API PolicyWanFirewallUpdateRule error",
			err.Error(),
		)
		return
	}

	resultUpdate := updateRuleResponse.GetPolicy().GetWanFirewall().GetUpdateRule()
	if err := sharedpolicy.MutationResult(resultUpdate.GetStatus(), resultUpdate.GetErrors()); err != nil {
		resp.Diagnostics.AddError("Cannot update policy rule", err.Error())
		return
	}

	// publishing new rule
	tflog.Info(ctx, "publishing new rule")
	publishDataIfEnabled := &cato_models.PolicyPublishRevisionInput{}
	_, err = r.resourceAPI().PolicyWanFirewallPublishPolicyRevision(ctx, publishDataIfEnabled, r.client.AccountId)
	if err != nil {
		resp.Diagnostics.AddError(
			"Catov2 API PolicyWanFirewallPublishPolicyRevision error",
			err.Error(),
		)
		return
	}

	currentRule := r.readAppliedRule(ctx, input.Update.ID, &resp.Diagnostics)
	if currentRule == nil {
		return
	}

	// Hydrate ruleInput from api response
	groups := r.readAppliedApplicationGroups(ctx, currentRule.ID, plan.Rule, prior, mapping, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	ruleInputRead, hydrateDiags := hydrateWanRuleState(ctx, plan, currentRule, mapping, groups, true)
	resp.Diagnostics.Append(hydrateDiags...)

	ruleObject := convertUpdateInput4(ctx, plan, &diags, currentRule, &ruleInputRead)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.Rule = ruleObject
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *WanFwRuleResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state Rule
	diags := req.State.Get(ctx, &state)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	// retrieve rule ID
	rule := convertDeleteInput(ctx, state, &diags)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	removeRule := convertDeleteInput2(rule)
	tflog.Debug(ctx, "wan_fw_policy delete", map[string]interface{}{
		"input": utils.InterfaceToJSONString(removeRule),
	})

	_, err := r.resourceAPI().PolicyWanFirewallRemoveRule(ctx, removeRule, r.client.AccountId)
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to connect or request the Catov2 API",
			err.Error(),
		)
		return
	}

	publishDataIfEnabled := &cato_models.PolicyPublishRevisionInput{}
	_, err = r.resourceAPI().PolicyWanFirewallPublishPolicyRevision(ctx, publishDataIfEnabled, r.client.AccountId)
	if err != nil {
		resp.Diagnostics.AddError(
			"Catov2 API Delete/PolicyWanFirewallPublishPolicyRevision error",
			err.Error(),
		)
		return
	}
}

func (r *WanFwRuleResource) readAppliedApplicationGroups(
	ctx context.Context,
	ruleID string,
	plan, prior types.Object,
	mapping categorygroup.Mapping,
	diags *diag.Diagnostics,
) *categorygroup.RuleGroups {
	readGroups := categorygroup.RuleHasReferences(plan, "group") ||
		mapping != nil && categorygroup.RuleHasReferences(plan, "custom_category") ||
		mapping.ClearsGroups(categorygroup.Application(prior)) ||
		categorygroup.RuleHasReferences(prior, "group") ||
		categorygroup.RuleHasReferences(prior, "mapped_groups")
	if !readGroups {
		return nil
	}
	var groups *categorygroup.RuleGroups
	err := sharedpolicy.WithTransientReadRetry(ctx, "WAN Firewall application groups post-mutation read", func() error {
		var err error
		groups, err = r.resourceAPI().PolicyWanFirewallApplicationGroups(ctx, r.client.AccountId, ruleID)
		return err
	})
	if err != nil {
		diags.AddError("Cannot read WAN Firewall application groups", err.Error())
	} else if groups == nil {
		diags.AddError("Cannot read WAN Firewall application groups", "The policy response does not support application groups.")
	}
	return groups
}

func (r *WanFwRuleResource) prepareMutation(
	ctx context.Context,
	plan Rule,
	prior types.Object,
	diags *diag.Diagnostics,
) (HydrateWanAPITypes, categorygroup.Mapping) {
	mapping := categorygroup.ForMutation(ctx, r.resourceAPI(), r.client.AccountId, plan.Rule, prior, diags)
	if diags.HasError() {
		return HydrateWanAPITypes{}, nil
	}
	input, inputDiags := hydrateWanRuleAPI(ctx, plan, prior, mapping)
	diags.Append(inputDiags...)
	return input, mapping
}

func (r *WanFwRuleResource) readCurrentApplicationGroups(
	ctx context.Context,
	rule types.Object,
	ruleID string,
	diags *diag.Diagnostics,
) (*categorygroup.RuleGroups, categorygroup.Mapping) {
	api := r.resourceAPI()
	groups, err := api.PolicyWanFirewallApplicationGroups(ctx, r.client.AccountId, ruleID)
	if err != nil {
		diags.AddError("Cannot read WAN Firewall application groups", err.Error())
		return nil, nil
	}
	return groups, categorygroup.ForRead(ctx, api, r.client.AccountId, rule, diags)
}

func (r *WanFwRuleResource) readAppliedRule(
	ctx context.Context, ruleID string, diags *diag.Diagnostics,
) *cato_go_sdk.Policy_Policy_WanFirewall_Policy_Rules_Rule {
	if ruleID == "" {
		diags.AddError("Cannot read applied WAN Firewall rule", "The API did not return a rule ID.")
		return nil
	}
	var body *cato_go_sdk.Policy
	err := sharedpolicy.WithTransientReadRetry(ctx, "PolicyWanFirewall post-mutation read", func() error {
		var err error
		body, err = r.resourceAPI().PolicyWanFirewall(ctx, &cato_models.WanFirewallPolicyInput{}, r.client.AccountId)
		return err
	})
	if err != nil {
		diags.AddError("Catov2 API PolicyWanFirewall error", err.Error())
		return nil
	}
	for _, item := range body.GetPolicy().GetWanFirewall().GetPolicy().GetRules() {
		rule := item.GetRule()
		if rule.GetID() == ruleID {
			return rule
		}
	}
	diags.AddError("Cannot read applied WAN Firewall rule", fmt.Sprintf("Rule %q was missing from the policy after publish.", ruleID))
	return nil
}
