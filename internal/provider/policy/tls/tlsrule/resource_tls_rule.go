package tlsrule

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
	_ resource.Resource                = &tlsInspectionRuleResource{}
	_ resource.ResourceWithConfigure   = &tlsInspectionRuleResource{}
	_ resource.ResourceWithImportState = &tlsInspectionRuleResource{}
	_ resource.ResourceWithModifyPlan  = &tlsInspectionRuleResource{}
)

func (r *tlsInspectionRuleResource) ModifyPlan(_ context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	categorygroup.KeepMappedGroupsOnNoOp(req, resp)
}

func NewTLSInspectionRuleResource() resource.Resource {
	return &tlsInspectionRuleResource{}
}

type tlsInspectionRuleResource struct {
	client *catoclient.Service

	apiClient ResourceClient
}

func (r *tlsInspectionRuleResource) Metadata(
	_ context.Context,
	req resource.MetadataRequest,
	resp *resource.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_tls_rule"
}

func (r *tlsInspectionRuleResource) Configure(
	_ context.Context,
	req resource.ConfigureRequest,
	_ *resource.ConfigureResponse,
) {
	if req.ProviderData == nil {
		return
	}

	r.client = req.ProviderData.(*catoclient.Service)
}

func (r *tlsInspectionRuleResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan InspectionRule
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

	tflog.Warn(ctx, "TFLOG_WARN_TLS_input.create", map[string]interface{}{
		"OUTPUT": utils.InterfaceToJSONString(input.create),
	})

	createRuleResponse, mapping, groupWriteFallback, err := r.addRule(ctx, plan, input.create, mapping, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Warn(ctx, "TFLOG_WARN_TLS_createRuleResponse", map[string]interface{}{
		"OUTPUT": utils.InterfaceToJSONString(createRuleResponse),
	})

	if err != nil {
		resp.Diagnostics.AddError(
			"Catov2 API PolicyTlsInspectAddRule error",
			err.Error(),
		)
		return
	}

	resultAdd := createRuleResponse.GetPolicy().GetTLSInspect().GetAddRule()
	if err := sharedpolicy.MutationResult(resultAdd.GetStatus(), resultAdd.GetErrors()); err != nil {
		resp.Diagnostics.AddError("API Error Creating Resource", err.Error())
		return
	}

	// Publishing new rule
	tflog.Info(ctx, "publishing new TLS rule")
	_, err = r.resourceAPI().PolicyTLSInspectPublishPolicyRevision(ctx, r.client.AccountId)
	if err != nil {
		resp.Diagnostics.AddError(
			"Catov2 API PolicyTlsInspectPublishPolicyRevision error",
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
	ruleInputRead, hydrateDiags := hydrateTLSRuleState(ctx, plan, currentRule, mapping)
	resp.Diagnostics.Append(hydrateDiags...)
	convertCreateInput(currentRule, &ruleInputRead)
	tflog.Info(ctx, "ruleInputRead - "+fmt.Sprintf("%v", ruleInputRead))

	ruleObject := convertCreateInput2(ctx, &diags, ruleInputRead)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	populateTLSRuleState(&plan, currentRule, ruleObject)

	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	if resp.Private != nil {
		mapping.SaveMigrationMappings(ctx, resp.State, "application", resp.Private, &resp.Diagnostics)
		categorygroup.SaveGroupWriteFallback(ctx, resp.Private, groupWriteFallback,
			mapping != nil && categorygroup.RuleHasReferences(plan.Rule, "custom_category"), &resp.Diagnostics)
	}
}

func (r *tlsInspectionRuleResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state InspectionRule
	diags := req.State.Get(ctx, &state)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	body, err := r.resourceAPI().Tlsinspectpolicy(ctx, r.client.AccountId)
	if err != nil {
		resp.Diagnostics.AddError(
			"Catov2 API PolicyTlsInspect error",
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
	policy := body.GetPolicy().GetTLSInspect()
	if policy == nil {
		resp.Diagnostics.AddError("Cannot read TLS Inspection rule", "The API response did not contain the policy.")
		return
	}

	ruleList := policy.GetPolicy().GetRules()
	ruleExist := false
	currentRule := &cato_go_sdk.Tlsinspectpolicy_Policy_TLSInspect_Policy_Rules_Rule{}
	for _, ruleListItem := range ruleList {
		if ruleListItem.GetRule().GetID() == ruleID {
			ruleExist = true
			currentRule = ruleListItem.GetRule()

			break
		}
	}

	// Remove resource if it doesn't exist anymore
	if !ruleExist {
		tflog.Warn(ctx, "TLS inspection rule not found, resource removed")
		resp.State.RemoveResource(ctx)
		return
	}

	tflog.Warn(ctx, "TFLOG_WARN_TLS_readRule.readResponse", map[string]interface{}{
		"OUTPUT": utils.InterfaceToJSONString(currentRule),
	})

	mapping := categorygroup.ForReadAfterGroupWrite(
		ctx, r.resourceAPI(), r.client.AccountId, state.Rule, req.Private, &resp.Diagnostics,
	)
	if resp.Diagnostics.HasError() {
		return
	}
	ruleInput, hydrateDiags := hydrateTLSRuleState(ctx, state, currentRule, mapping)
	resp.Diagnostics.Append(hydrateDiags...)

	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("rule"), ruleInput)...)

	// Check if position is set in state, if not default to LAST_IN_POLICY
	curAtObj, diagstmp := convertReadState(ctx, state, &diags, &resp.Diagnostics)
	resp.Diagnostics.Append(diagstmp...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("at"), curAtObj)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), types.StringValue(ruleID))...)
	if resp.Private != nil {
		mapping.SaveMigrationMappings(ctx, resp.State, "application", resp.Private, &resp.Diagnostics)
	}
}

//nolint:funlen
func (r *tlsInspectionRuleResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, previous InspectionRule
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

	// Setting input for moving rule
	inputMoveRule, ruleInput := convertUpdateInput(ctx, plan, &diags, &resp.Diagnostics)
	resp.Diagnostics.Append(diags...)

	// Settings other rule attributes
	if resp.Diagnostics.HasError() {
		return
	}
	inputMoveRule.ID = ruleInput.ID.ValueString()
	if inputMoveRule.ID == "" {
		resp.Diagnostics.AddError("Cannot update policy rule", "The rule ID is missing from the plan.")
		return
	}
	input.update.ID = inputMoveRule.ID

	// Move rule
	moveRule, err := r.resourceAPI().PolicyTLSInspectMoveRule(ctx, inputMoveRule, r.client.AccountId)
	if err != nil {
		resp.Diagnostics.AddError(
			"Catov2 API PolicyTlsInspectMoveRule error",
			err.Error(),
		)
		return
	}

	resultMove := moveRule.GetPolicy().GetTLSInspect().GetMoveRule()
	if err := sharedpolicy.MutationResult(resultMove.GetStatus(), resultMove.GetErrors()); err != nil {
		resp.Diagnostics.AddError("Cannot move policy rule", err.Error())
		return
	}

	tflog.Warn(ctx, "TFLOG_WARN_TLS_input.update", map[string]interface{}{
		"OUTPUT": utils.InterfaceToJSONString(input.update),
	})

	// Updating rule
	updateRuleResponse, mapping, groupWriteFallback, err := r.updateRule(ctx, plan, prior, input.update, mapping, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Warn(ctx, "TFLOG_WARN_TLS_updateRuleResponse", map[string]interface{}{
		"OUTPUT": utils.InterfaceToJSONString(updateRuleResponse),
	})

	if err != nil {
		resp.Diagnostics.AddError(
			"Catov2 API PolicyTlsInspectUpdateRule error",
			err.Error(),
		)
		return
	}

	resultUpdate := updateRuleResponse.GetPolicy().GetTLSInspect().GetUpdateRule()
	if err := sharedpolicy.MutationResult(resultUpdate.GetStatus(), resultUpdate.GetErrors()); err != nil {
		resp.Diagnostics.AddError("Cannot update policy rule", err.Error())
		return
	}

	// Publishing updated rule
	tflog.Info(ctx, "publishing updated TLS rule")
	_, err = r.resourceAPI().PolicyTLSInspectPublishPolicyRevision(ctx, r.client.AccountId)
	if err != nil {
		resp.Diagnostics.AddError(
			"Catov2 API PolicyTlsInspectPublishPolicyRevision error",
			err.Error(),
		)
		return
	}

	currentRule, _ := r.readPolicyRule(ctx, input.update.ID, &resp.Diagnostics)
	if currentRule == nil {
		return
	}

	// Hydrate ruleInput from api response
	ruleInputRead, hydrateDiags := hydrateTLSRuleState(ctx, plan, currentRule, mapping)
	resp.Diagnostics.Append(hydrateDiags...)
	ruleObject := convertUpdateInput2(ctx, &diags, currentRule, &ruleInputRead)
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

func (r *tlsInspectionRuleResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state InspectionRule
	diags := req.State.Get(ctx, &state)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	ruleInput := convertDeleteInput(ctx, state, &diags)
	resp.Diagnostics.Append(diags...)

	removeRuleInput := convertDeleteInput2(ruleInput)

	removeRuleResponse, err := r.resourceAPI().PolicyTLSInspectRemoveRule(ctx, removeRuleInput, r.client.AccountId)
	if err != nil {
		resp.Diagnostics.AddError(
			"Catov2 API PolicyTlsInspectRemoveRule error",
			err.Error(),
		)
		return
	}

	// Check for errors
	if removeRuleResponse.Policy.TLSInspect.RemoveRule.Status != cato_models.PolicyMutationStatusSuccess {
		for _, item := range removeRuleResponse.Policy.TLSInspect.RemoveRule.GetErrors() {
			resp.Diagnostics.AddError(
				"API Error Deleting Resource",
				fmt.Sprintf("%s : %s", *item.ErrorCode, *item.ErrorMessage),
			)
		}
		return
	}

	// Publishing rule deletion
	tflog.Info(ctx, "publishing TLS rule deletion")
	_, err = r.resourceAPI().PolicyTLSInspectPublishPolicyRevision(ctx, r.client.AccountId)
	if err != nil {
		resp.Diagnostics.AddError(
			"Catov2 API PolicyTlsInspectPublishPolicyRevision error",
			err.Error(),
		)
		return
	}
}

func (r *tlsInspectionRuleResource) ImportState(
	ctx context.Context,
	req resource.ImportStateRequest,
	resp *resource.ImportStateResponse,
) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)

	// Set rule.id to the imported ID
	resp.State.SetAttribute(ctx, path.Root("rule").AtName("id"), req.ID)
}

func (r *tlsInspectionRuleResource) addRule(
	ctx context.Context, plan InspectionRule, input cato_models.TLSInspectAddRuleInput, mapping categorygroup.Mapping, diags *diag.Diagnostics,
) (*cato_go_sdk.PolicyTLSInspectAddRule, categorygroup.Mapping, bool, error) {
	api := r.resourceAPI()
	response, err := api.PolicyTLSInspectAddRule(ctx, input, r.client.AccountId)
	if err != nil {
		return response, mapping, false, err
	}
	result := response.GetPolicy().GetTLSInspect().GetAddRule()
	if result.GetRule().GetRule().GetID() != "" ||
		!categorygroup.RejectedMappedGroups(mapping, plan.Rule, result.GetStatus(), result.GetErrors()) {
		return response, mapping, false, nil
	}
	legacy, legacyDiags := hydrateTLSRuleAPI(ctx, plan, types.Object{}, nil)
	diags.Append(legacyDiags...)
	if diags.HasError() {
		return nil, nil, false, nil
	}
	legacy.create.At = input.At
	response, err = api.PolicyTLSInspectAddRule(ctx, legacy.create, r.client.AccountId)
	return response, nil, true, err
}

func (r *tlsInspectionRuleResource) updateRule(
	ctx context.Context, plan InspectionRule, prior types.Object, input cato_models.TLSInspectUpdateRuleInput,
	mapping categorygroup.Mapping, diags *diag.Diagnostics,
) (*cato_go_sdk.PolicyTLSInspectUpdateRule, categorygroup.Mapping, bool, error) {
	api := r.resourceAPI()
	response, err := api.PolicyTLSInspectUpdateRule(ctx, input, r.client.AccountId)
	if err != nil {
		return response, mapping, false, err
	}
	result := response.GetPolicy().GetTLSInspect().GetUpdateRule()
	if !categorygroup.RejectedMappedGroups(mapping, plan.Rule, result.GetStatus(), result.GetErrors()) {
		return response, mapping, false, nil
	}
	legacy, _ := r.hydrateMutation(ctx, plan, prior, nil, diags)
	if diags.HasError() {
		return nil, nil, false, nil
	}
	legacy.update.ID = input.ID
	response, err = api.PolicyTLSInspectUpdateRule(ctx, legacy.update, r.client.AccountId)
	return response, nil, true, err
}

func (r *tlsInspectionRuleResource) prepareMutation(
	ctx context.Context,
	plan InspectionRule,
	prior types.Object,
	diags *diag.Diagnostics,
) (hydrateTLSAPITypes, categorygroup.Mapping) {
	mapping := categorygroup.ForMutation(ctx, r.resourceAPI(), r.client.AccountId, plan.Rule, prior, diags)
	if diags.HasError() {
		return hydrateTLSAPITypes{}, nil
	}
	return r.hydrateMutation(ctx, plan, prior, mapping, diags)
}

func (r *tlsInspectionRuleResource) hydrateMutation(
	ctx context.Context, plan InspectionRule, prior types.Object, mapping categorygroup.Mapping, diags *diag.Diagnostics,
) (hydrateTLSAPITypes, categorygroup.Mapping) {
	clears := mapping.GroupsToClear(plan.Rule, prior, "application", func(id string) categorygroup.AppliedGroups {
		rule, unsupported := r.readPolicyRule(ctx, id, diags, categorygroup.ProbeGroupField("TlsInspectApplication"))
		return categorygroup.AppliedGroups{Rule: categorygroup.GroupIDs(rule.GetApplication().GetGroup()), Unsupported: unsupported}
	})
	if diags.HasError() {
		return hydrateTLSAPITypes{}, nil
	}
	if clears.Unsupported {
		mapping = nil
	}
	input, inputDiags := hydrateTLSRuleAPI(ctx, plan, prior, mapping)
	diags.Append(inputDiags...)
	if diags.HasError() {
		return input, mapping
	}
	if clears.Rule.Any() {
		if input.update.Rule.Application == nil {
			input.update.Rule.Application = &cato_models.TLSInspectApplicationUpdateInput{}
		}
	}
	if app := input.update.Rule.Application; app != nil {
		clears.ApplyRule(&app.CustomCategory, &app.Group)
	}
	return input, mapping
}

func (r *tlsInspectionRuleResource) readPolicyRule(
	ctx context.Context, ruleID string, diags *diag.Diagnostics, probe ...clientv2.RequestInterceptor,
) (*cato_go_sdk.Tlsinspectpolicy_Policy_TLSInspect_Policy_Rules_Rule, bool) {
	if ruleID == "" {
		diags.AddError("Cannot read TLS Inspection rule", "The API did not return a rule ID.")
		return nil, false
	}
	var body *cato_go_sdk.Tlsinspectpolicy
	err := sharedpolicy.WithTransientReadRetry(ctx, "Tlsinspectpolicy rule read", func() error {
		var err error
		body, err = r.resourceAPI().Tlsinspectpolicy(ctx, r.client.AccountId, probe...)
		return err
	})
	if len(probe) > 0 && categorygroup.MatchesGroupFieldError(err, "TlsInspectApplication") {
		return nil, true
	}
	if err != nil {
		diags.AddError("Catov2 API Tlsinspectpolicy error", err.Error())
		return nil, false
	}
	for _, item := range body.GetPolicy().GetTLSInspect().GetPolicy().GetRules() {
		rule := item.GetRule()
		if rule.GetID() == ruleID {
			return rule, false
		}
	}
	diags.AddError("Cannot read TLS Inspection rule", fmt.Sprintf("Rule %q was missing from the policy.", ruleID))
	return nil, false
}
