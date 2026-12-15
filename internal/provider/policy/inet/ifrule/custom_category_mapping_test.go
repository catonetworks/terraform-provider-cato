package ifrule

import (
	"context"
	"net/http"
	"testing"

	"github.com/Yamashou/gqlgenc/clientv2"
	cato "github.com/catonetworks/cato-go-sdk"
	cato_models "github.com/catonetworks/cato-go-sdk/models"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"github.com/vektah/gqlparser/v2/gqlerror"

	"github.com/catonetworks/terraform-provider-cato/internal/provider/mocks"
	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/catoclient"
	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/idname"
)

const mappingUnavailableMessage = `Cannot query field "customCategoryToGroupsMapping" on type "GroupsQueries".`

func TestInternetFwRuleDestinationReferences(t *testing.T) {
	t.Parallel()
	for _, operation := range []string{"Create", "Update", "Read", "Read after migration"} {
		t.Run(operation, func(t *testing.T) {
			testDestinationReferences(t, operation)
		})
	}
}

func testDestinationReferences(t *testing.T, operation string) {
	t.Helper()
	partial := categoryMappingResponse()
	partial.Groups.CustomCategoryToGroupsMapping.Items = partial.Groups.CustomCategoryToGroupsMapping.Items[:1]
	for _, tc := range []struct {
		name, planField, apiField string
		by                        cato_models.ObjectRefBy
		incompleteMapping         *cato.GroupsCustomCategoryToGroupsMapping
	}{
		{name: "old account, CustomCategory IDs", planField: "custom_category", apiField: "custom_category", by: cato_models.ObjectRefByID},
		{name: "old account, CustomCategory Names", planField: "custom_category", apiField: "custom_category", by: cato_models.ObjectRefByName},
		{name: "new account, CustomCategory IDs", planField: "custom_category", apiField: "group", by: cato_models.ObjectRefByID},
		{name: "new account, CustomCategory Names", planField: "custom_category", apiField: "group", by: cato_models.ObjectRefByName},
		{
			name: "missing exception mapping keeps all categories", planField: "custom_category", apiField: "custom_category",
			by: cato_models.ObjectRefByName, incompleteMapping: partial,
		},
		{name: "Group IDs", planField: "group", apiField: "group", by: cato_models.ObjectRefByID},
		{name: "Group Names", planField: "group", apiField: "group", by: cato_models.ObjectRefByName},
	} {
		mapped := tc.planField == "custom_category" && tc.apiField == "group"
		if operation == "Read after migration" && !mapped {
			continue
		}
		if operation == "Read" && tc.incompleteMapping != nil {
			continue
		}
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			api := mocks.NewInternetFirewallPolicyClient(t)
			r := &InternetFwRuleResource{Client: &catoclient.Service{AccountId: "account-123"}, IfwClient: api}
			paging := cato_models.PagingInput{Limit: 100}

			var mappingCall *mock.Call
			switch {
			case mapped:
				mappingCall = api.EXPECT().GroupsCustomCategoryToGroupsMapping(mock.Anything, "account-123", paging).
					Return(categoryMappingResponse(), nil).Once()
			case tc.incompleteMapping != nil:
				mappingCall = api.EXPECT().GroupsCustomCategoryToGroupsMapping(mock.Anything, "account-123", paging).
					Return(tc.incompleteMapping, nil).Once()
			case tc.planField == "custom_category":
				mappingCall = api.EXPECT().GroupsCustomCategoryToGroupsMapping(mock.Anything, "account-123", paging).
					Return(nil, categoryMappingGraphQLError(mappingUnavailableMessage)).Once()
			}

			expectDestinationMutation(t, api, operation, tc.apiField, tc.by, mappingCall)
			policyField := tc.apiField
			groupRule := destinationReferenceGroupResponse()
			if operation == "Read" && tc.planField == "custom_category" {
				policyField = "custom_category"
				groupRule = &cato_models.InternetFirewallRule{ID: "rule-123"}
			}
			api.EXPECT().PolicyInternetFirewall(mock.Anything, mock.Anything, "account-123").
				Return(destinationReferencePolicyResponse(policyField), nil).Once()
			if tc.apiField == "group" || operation == "Read" {
				api.EXPECT().PolicyInternetFirewallDestinationGroups(mock.Anything, "account-123", "rule-123").Return(groupRule, nil).Once()
			}

			model := ruleModelWithDestinationRefs(t, tc.planField, tc.by)
			state := applyDestinationReferenceTest(t, r, model, operation)
			assertRuleDestinationRefs(t, state, tc.planField, mapped)
		})
	}
}

func applyDestinationReferenceTest(
	t *testing.T, r *InternetFwRuleResource, model InternetFirewallRule, operation string,
) tfsdk.State {
	t.Helper()
	ctx := t.Context()
	if operation == "Create" {
		return createRuleWithModel(t, r, model)
	}
	s := GetInternetFwRuleSchema(ctx, t)
	attrs := model.Rule.Attributes()
	attrs["id"] = types.StringValue("rule-123")
	model.Rule = types.ObjectValueMust(InternetFirewallRuleRuleAttrTypes, attrs)

	prior := tfsdk.State{Schema: s}
	require.Empty(t, prior.Set(ctx, model))
	if operation == "Update" {
		plan := tfsdk.Plan{Schema: s}
		require.Empty(t, plan.Set(ctx, model))
		response := resource.UpdateResponse{State: prior}
		r.Update(ctx, resource.UpdateRequest{Plan: plan, State: prior}, &response)
		require.False(t, response.Diagnostics.HasError(), "%v", response.Diagnostics)
		return response.State
	}
	response := resource.ReadResponse{State: prior}
	r.Read(ctx, resource.ReadRequest{State: prior}, &response)
	require.False(t, response.Diagnostics.HasError(), "%v", response.Diagnostics)
	return response.State
}

type destinationReferencePair struct {
	categoryID   string
	categoryName string
	groupID      string
	groupName    string
}

var (
	ruleDestinationRefs = destinationReferencePair{
		categoryID: "cc-training", categoryName: "Training", groupID: "group-training", groupName: "Advanced Training",
	}
	exceptionDestinationRefs = destinationReferencePair{
		categoryID: "cc-support", categoryName: "Support", groupID: "group-support", groupName: "Advanced Support",
	}
)

func (refs destinationReferencePair) values(field string) (id, name string) {
	if field == "group" {
		return refs.groupID, refs.groupName
	}
	return refs.categoryID, refs.categoryName
}

func ruleModelWithDestinationRefs(t *testing.T, field string, by cato_models.ObjectRefBy) InternetFirewallRule {
	t.Helper()
	plannedDestination := func(refs destinationReferencePair) types.Object {
		id, name := refs.values(field)
		plannedRef := idname.Ref{ID: types.StringValue(id), Name: types.StringUnknown()}
		if by == cato_models.ObjectRefByName {
			plannedRef = idname.Ref{ID: types.StringUnknown(), Name: types.StringValue(name)}
		}
		return destinationWithRefs(t, field, plannedRef)
	}
	model := NewMinimalInternetFwRuleModel("")
	rule := model.Rule.Attributes()
	rule["destination"] = plannedDestination(ruleDestinationRefs)
	exception := PolicyPolicyInternetFirewallPolicyRulesRuleExceptions{
		Name:             types.StringValue("Exclude Support"),
		Source:           emptyIfwSourceObject(),
		Country:          types.SetNull(idname.RefObjectType),
		Device:           types.SetNull(idname.RefObjectType),
		DeviceAttributes: types.ObjectNull(IfwDeviceAttrAttrTypes),
		DeviceOs:         types.ListNull(types.StringType),
		Destination:      plannedDestination(exceptionDestinationRefs),
		Service:          emptyIfwServiceObject(),
	}
	exceptions, diags := types.SetValueFrom(t.Context(), IfwExceptionObjectType, []PolicyPolicyInternetFirewallPolicyRulesRuleExceptions{exception})
	require.False(t, diags.HasError(), "%v", diags)
	rule["exceptions"] = exceptions
	model.Rule = types.ObjectValueMust(InternetFirewallRuleRuleAttrTypes, rule)
	return model
}

func assertDestinationMutationRefs(
	t *testing.T, destination *cato_models.InternetFirewallDestinationInput, field string, by cato_models.ObjectRefBy,
	refs destinationReferencePair,
) {
	t.Helper()
	require.NotNil(t, destination)
	id, name := refs.values(field)
	value := id
	if by == cato_models.ObjectRefByName {
		value = name
	}
	if field == "group" {
		require.Empty(t, destination.CustomCategory)
		require.Equal(t, []*cato_models.GroupRefInput{{By: by, Input: value}}, destination.Group)
		return
	}
	require.Empty(t, destination.Group)
	require.Equal(t, []*cato_models.CustomCategoryRefInput{{By: by, Input: value}}, destination.CustomCategory)
}

func destinationReferencePolicyResponse(field string) *cato.Policy {
	rule := MinimalAPIRule("test-ifw-rule", 10)
	exception := &cato.Policy_Policy_InternetFirewall_Policy_Rules_Rule_Exceptions{Name: "Exclude Support"}
	if field == "custom_category" {
		rule.Destination.CustomCategory = []*cato.Policy_Policy_InternetFirewall_Policy_Rules_Rule_Destination_CustomCategory{
			{ID: ruleDestinationRefs.categoryID, Name: ruleDestinationRefs.categoryName},
		}
		exception.Destination.CustomCategory = []*cato.Policy_Policy_InternetFirewall_Policy_Rules_Rule_Exceptions_Destination_CustomCategory{
			{ID: exceptionDestinationRefs.categoryID, Name: exceptionDestinationRefs.categoryName},
		}
	}
	rule.Exceptions = []*cato.Policy_Policy_InternetFirewall_Policy_Rules_Rule_Exceptions{exception}
	return InternetFirewallPolicyResponseWithRule(rule)
}

func destinationReferenceGroupResponse() *cato_models.InternetFirewallRule {
	return &cato_models.InternetFirewallRule{
		ID: "rule-123",
		Destination: &cato_models.InternetFirewallDestination{
			Group: []*cato_models.GroupRef{{ID: ruleDestinationRefs.groupID, Name: ruleDestinationRefs.groupName}},
		},
		Exceptions: []*cato_models.InternetFirewallRuleException{{
			Name: "Exclude Support",
			Destination: &cato_models.InternetFirewallDestination{
				Group: []*cato_models.GroupRef{{ID: exceptionDestinationRefs.groupID, Name: exceptionDestinationRefs.groupName}},
			},
		}},
	}
}

func TestInternetFwRuleCreateCustomCategoryMappingErrors(t *testing.T) {
	t.Parallel()
	unavailable := categoryMappingResponse()
	unavailable.Groups.CustomCategoryToGroupsMapping.Items[0].GroupAvailable = false
	for _, tc := range []struct {
		name      string
		result    *cato.GroupsCustomCategoryToGroupsMapping
		err       error
		wantError string
	}{
		{name: "rollout fallback with HTTP 400", err: categoryMappingHTTPValidationError()},
		{name: "other API error", err: categoryMappingGraphQLError("access denied"), wantError: "access denied"},
		{name: "empty successful lookup falls back", result: &cato.GroupsCustomCategoryToGroupsMapping{}},
		{name: "unavailable group falls back", result: unavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			model := NewMinimalInternetFwRuleModel("")
			rule := model.Rule.Attributes()
			rule["destination"] = destinationWithRefs(t, "custom_category", idname.Ref{ID: types.StringValue("cc-training")})
			model.Rule = types.ObjectValueMust(InternetFirewallRuleRuleAttrTypes, rule)
			api := mocks.NewInternetFirewallPolicyClient(t)
			api.EXPECT().GroupsCustomCategoryToGroupsMapping(mock.Anything, "account-123", mock.Anything).
				Return(tc.result, tc.err).Once()
			if tc.wantError == "" {
				api.EXPECT().PolicyInternetFirewallAddRule(mock.Anything, mock.MatchedBy(func(input cato_models.InternetFirewallAddRuleInput) bool {
					dest := input.Rule.Destination
					return len(dest.Group) == 0 && len(dest.CustomCategory) == 1 &&
						dest.CustomCategory[0].Input == "cc-training" && dest.CustomCategory[0].By == cato_models.ObjectRefByID
				}), "account-123").Return(SuccessfulAddRuleResponse("rule-123"), nil).Once()
				api.EXPECT().PolicyInternetFirewallPublishPolicyRevision(mock.Anything, mock.Anything, mock.Anything, "account-123").
					Return(nil, nil).Once()
				apiRule := MinimalAPIRule("test-ifw-rule", 10)
				apiRule.Destination.CustomCategory = []*cato.Policy_Policy_InternetFirewall_Policy_Rules_Rule_Destination_CustomCategory{
					{ID: "cc-training", Name: "Training"},
				}
				api.EXPECT().PolicyInternetFirewall(mock.Anything, mock.Anything, "account-123").
					Return(InternetFirewallPolicyResponseWithRule(apiRule), nil).Once()
			}
			r := &InternetFwRuleResource{Client: &catoclient.Service{AccountId: "account-123"}, IfwClient: api}
			s := GetInternetFwRuleSchema(ctx, t)
			plan := tfsdk.Plan{Schema: s}
			diags := plan.Set(ctx, model)
			require.False(t, diags.HasError(), "%v", diags)
			resp := resource.CreateResponse{State: tfsdk.State{Schema: s}}
			r.Create(ctx, resource.CreateRequest{Plan: plan}, &resp)
			if tc.wantError != "" {
				require.True(t, resp.Diagnostics.HasError())
				require.Contains(t, resp.Diagnostics.Errors()[0].Detail(), tc.wantError)
				return
			}
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			diags = resp.State.Get(ctx, &model)
			require.False(t, diags.HasError(), "%v", diags)
			assertStateDestinationRefs(t, model.Rule.Attributes()["destination"].(types.Object), "custom_category", ruleDestinationRefs, false)
		})
	}
}

func createRuleWithModel(t *testing.T, r *InternetFwRuleResource, model InternetFirewallRule) tfsdk.State {
	t.Helper()
	ctx := t.Context()
	s := GetInternetFwRuleSchema(ctx, t)
	plan := tfsdk.Plan{Schema: s}
	diags := plan.Set(ctx, model)
	require.False(t, diags.HasError(), "%v", diags)
	resp := resource.CreateResponse{State: tfsdk.State{Schema: s}}
	r.Create(ctx, resource.CreateRequest{Plan: plan}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp.State
}

func destinationWithRefs(t *testing.T, field string, refs ...idname.Ref) types.Object {
	t.Helper()
	attrs := emptyIfwDestinationObject().Attributes()
	values, diags := types.SetValueFrom(t.Context(), idname.RefObjectType, refs)
	require.False(t, diags.HasError(), "%v", diags)
	attrs[field] = values
	return types.ObjectValueMust(IfwDestAttrTypes, attrs)
}

func assertRuleDestinationRefs(t *testing.T, state tfsdk.State, field string, mapped bool) {
	t.Helper()
	var got InternetFirewallRule
	diags := state.Get(t.Context(), &got)
	require.False(t, diags.HasError(), "%v", diags)
	attrs := got.Rule.Attributes()
	assertStateDestinationRefs(t, attrs["destination"].(types.Object), field, ruleDestinationRefs, mapped)
	exceptions := attrs["exceptions"].(types.Set).Elements()
	require.Len(t, exceptions, 1)
	exception := exceptions[0].(types.Object).Attributes()
	require.Equal(t, types.StringValue("Exclude Support"), exception["name"])
	assertStateDestinationRefs(t, exception["destination"].(types.Object), field, exceptionDestinationRefs, mapped)
}

func assertStateDestinationRefs(t *testing.T, dest types.Object, field string, pair destinationReferencePair, mapped bool) {
	t.Helper()
	attrs := dest.Attributes()
	other := "group"
	if field == "group" {
		other = "custom_category"
	}
	require.Empty(t, attrs[other].(types.Set).Elements())
	var refs []idname.Ref
	diags := attrs[field].(types.Set).ElementsAs(t.Context(), &refs, false)
	require.False(t, diags.HasError(), "%v", diags)
	id, name := pair.values(field)
	require.Equal(t, []idname.Ref{{ID: types.StringValue(id), Name: types.StringValue(name)}}, refs)
	groups, ok := attrs["mapped_groups"].(types.Set)
	require.True(t, ok, "missing mapped_groups in state")
	if !mapped {
		require.Empty(t, groups.Elements())
		return
	}
	require.Empty(t, groups.ElementsAs(t.Context(), &refs, false))
	require.Equal(t, []idname.Ref{{ID: types.StringValue(pair.groupID), Name: types.StringValue(pair.groupName)}}, refs)
}

type categoryGroup = cato.GroupsCustomCategoryToGroupsMapping_Groups_CustomCategoryToGroupsMapping_Items

func categoryMappingResponse() *cato.GroupsCustomCategoryToGroupsMapping {
	item := func(refs destinationReferencePair) *categoryGroup {
		return &categoryGroup{
			CustomCategoryID: refs.categoryID, CustomCategoryName: refs.categoryName,
			GroupID: refs.groupID, GroupName: new(refs.groupName), GroupAvailable: true,
		}
	}
	return &cato.GroupsCustomCategoryToGroupsMapping{
		Groups: &cato.GroupsCustomCategoryToGroupsMapping_Groups{
			CustomCategoryToGroupsMapping: cato.GroupsCustomCategoryToGroupsMapping_Groups_CustomCategoryToGroupsMapping{
				Items: []*categoryGroup{item(ruleDestinationRefs), item(exceptionDestinationRefs)},
			},
		},
	}
}

func categoryMappingGraphQLError(message string) error {
	list := gqlerror.List{&gqlerror.Error{Message: message}}
	return &clientv2.ErrorResponse{GqlErrors: &list}
}

func categoryMappingHTTPValidationError() error {
	list := gqlerror.List{&gqlerror.Error{
		Message: mappingUnavailableMessage,
	}}
	return &clientv2.ErrorResponse{NetworkError: &clientv2.HTTPError{Code: http.StatusBadRequest}, GqlErrors: &list}
}

func expectDestinationMutation(
	t *testing.T, api *mocks.InternetFirewallPolicyClient, operation, field string,
	by cato_models.ObjectRefBy, mappingCall *mock.Call,
) {
	t.Helper()
	switch operation {
	case "Create":
		add := api.EXPECT().PolicyInternetFirewallAddRule(mock.Anything, mock.Anything, "account-123").
			Run(func(_ context.Context, input cato_models.InternetFirewallAddRuleInput, _ string, _ ...clientv2.RequestInterceptor) {
				require.NotNil(t, input.Rule)
				require.Len(t, input.Rule.Exceptions, 1)
				assertDestinationMutationRefs(t, input.Rule.Destination, field, by, ruleDestinationRefs)
				assertDestinationMutationRefs(t, input.Rule.Exceptions[0].Destination, field, by, exceptionDestinationRefs)
			}).
			Return(SuccessfulAddRuleResponse("rule-123"), nil).Once()
		if mappingCall != nil {
			add.NotBefore(mappingCall)
		}
	case "Update":
		api.EXPECT().PolicyInternetFirewallMoveRule(mock.Anything, mock.Anything, mock.Anything, "account-123").
			Return(successfulMoveRuleResponse(), nil).Once()
		update := api.EXPECT().PolicyInternetFirewallUpdateRule(mock.Anything, mock.Anything, mock.Anything, "account-123").
			Run(func(_ context.Context, _ *cato_models.InternetFirewallPolicyMutationInput, input cato_models.InternetFirewallUpdateRuleInput,
				_ string, _ ...clientv2.RequestInterceptor) {
				require.Equal(t, "rule-123", input.ID)
				require.NotNil(t, input.Rule)
				require.Len(t, input.Rule.Exceptions, 1)
				require.NotNil(t, input.Rule.Destination)
				assertDestinationMutationRefs(t, &cato_models.InternetFirewallDestinationInput{
					CustomCategory: input.Rule.Destination.CustomCategory, Group: input.Rule.Destination.Group,
				}, field, by, ruleDestinationRefs)
				assertDestinationMutationRefs(t, input.Rule.Exceptions[0].Destination, field, by, exceptionDestinationRefs)
			}).
			Return(SuccessfulUpdateRuleResponse("rule-123"), nil).Once()
		if mappingCall != nil {
			update.NotBefore(mappingCall)
		}
	}
	if operation == "Create" || operation == "Update" {
		api.EXPECT().PolicyInternetFirewallPublishPolicyRevision(mock.Anything, mock.Anything, mock.Anything, "account-123").
			Return(nil, nil).Once()
	}
}

func TestInternetFwRuleUpdateClearsOmittedCategoryCriteria(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, field   string
		mapped        bool
		incomplete    bool
		keepException bool
	}{
		{name: "direct groups", field: "group"},
		{name: "mapped categories", field: "custom_category", mapped: true},
		{name: "legacy categories", field: "custom_category"},
		{name: "legacy categories after an incomplete lookup", field: "custom_category", incomplete: true},
		{
			name:  "missing mapping for removed destination with retained exception",
			field: "custom_category", incomplete: true, keepException: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			const account = "account-123"
			api := mocks.NewInternetFirewallPolicyClient(t)
			r := &InternetFwRuleResource{Client: &catoclient.Service{AccountId: account}, IfwClient: api}
			s := GetInternetFwRuleSchema(ctx, t)
			model := ruleModelWithDestinationRefs(t, tc.field, cato_models.ObjectRefByID)
			attrs := model.Rule.Attributes()
			attrs["id"] = types.StringValue("rule-123")
			model.Rule = types.ObjectValueMust(InternetFirewallRuleRuleAttrTypes, attrs)
			prior := tfsdk.State{Schema: s}
			require.Empty(t, prior.Set(ctx, model))

			plan := tfsdk.Plan{Schema: s}
			desired := NewMinimalInternetFwRuleModel("rule-123")
			desiredAttrs := desired.Rule.Attributes()
			desiredAttrs["destination"] = types.ObjectNull(IfwDestAttrTypes)
			if tc.keepException {
				desiredAttrs["exceptions"] = attrs["exceptions"]
			}
			desired.Rule = types.ObjectValueMust(InternetFirewallRuleRuleAttrTypes, desiredAttrs)
			require.Empty(t, plan.Set(ctx, desired))
			if tc.field == "custom_category" {
				lookup := api.EXPECT().GroupsCustomCategoryToGroupsMapping(mock.Anything, account, cato_models.PagingInput{Limit: 100})
				switch {
				case tc.mapped:
					mappingCall := lookup.Return(categoryMappingResponse(), nil).Once()
					api.EXPECT().PolicyInternetFirewallDestinationGroups(mock.Anything, account, "rule-123").
						Return(destinationReferenceGroupResponse(), nil).Once().NotBefore(mappingCall)
				case tc.incomplete:
					partial := categoryMappingResponse()
					items := partial.Groups.CustomCategoryToGroupsMapping.Items
					if tc.keepException {
						partial.Groups.CustomCategoryToGroupsMapping.Items = items[1:]
					} else {
						partial.Groups.CustomCategoryToGroupsMapping.Items = items[:1]
					}
					lookup.Return(partial, nil).Once()
				default:
					lookup.Return(nil, categoryMappingGraphQLError(mappingUnavailableMessage)).Once()
				}
			}
			api.EXPECT().PolicyInternetFirewallMoveRule(mock.Anything, mock.Anything, mock.Anything, account).
				Return(successfulMoveRuleResponse(), nil).Once()
			api.EXPECT().PolicyInternetFirewallUpdateRule(mock.Anything, mock.Anything, mock.Anything, account).
				Run(func(_ context.Context, _ *cato_models.InternetFirewallPolicyMutationInput, input cato_models.InternetFirewallUpdateRuleInput,
					_ string, _ ...clientv2.RequestInterceptor) {
					require.NotNil(t, input.Rule.Destination)
					if tc.keepException {
						require.Len(t, input.Rule.Exceptions, 1)
						assertDestinationMutationRefs(t, input.Rule.Exceptions[0].Destination, "custom_category", cato_models.ObjectRefByID, exceptionDestinationRefs)
					} else {
						require.Equal(t, []*cato_models.InternetFirewallRuleExceptionInput{}, input.Rule.Exceptions)
					}
					if tc.field == "group" || tc.mapped {
						require.Equal(t, []*cato_models.GroupRefInput{}, input.Rule.Destination.Group)
						require.Nil(t, input.Rule.Destination.CustomCategory)
					} else {
						require.Equal(t, []*cato_models.CustomCategoryRefInput{}, input.Rule.Destination.CustomCategory)
						require.Nil(t, input.Rule.Destination.Group)
					}
				}).Return(SuccessfulUpdateRuleResponse("rule-123"), nil).Once()
			api.EXPECT().PolicyInternetFirewallPublishPolicyRevision(mock.Anything, mock.Anything, mock.Anything, account).
				Return(nil, nil).Once()
			policy := InternetFirewallPolicyResponseWithRule(MinimalAPIRule("test-ifw-rule", 10))
			if tc.keepException {
				policy = destinationReferencePolicyResponse("custom_category")
				policy.Policy.InternetFirewall.Policy.Rules[0].Rule.Destination.CustomCategory = nil
			}
			api.EXPECT().PolicyInternetFirewall(mock.Anything, mock.Anything, account).Return(policy, nil).Once()
			if tc.field == "group" || tc.mapped {
				api.EXPECT().PolicyInternetFirewallDestinationGroups(mock.Anything, account, "rule-123").
					Return(&cato_models.InternetFirewallRule{ID: "rule-123"}, nil).Once()
			}
			response := resource.UpdateResponse{State: prior}
			r.Update(ctx, resource.UpdateRequest{Plan: plan, State: prior}, &response)
			require.Empty(t, response.Diagnostics)
			require.Empty(t, response.State.Get(ctx, &model))
			destination := model.Rule.Attributes()["destination"].(types.Object)
			require.Empty(t, destination.Attributes()["group"].(types.Set).Elements())
			require.Empty(t, destination.Attributes()["custom_category"].(types.Set).Elements())
			exceptions := model.Rule.Attributes()["exceptions"].(types.Set).Elements()
			if tc.keepException {
				require.Len(t, exceptions, 1)
				exception := exceptions[0].(types.Object)
				assertStateDestinationRefs(t, exception.Attributes()["destination"].(types.Object), "custom_category", exceptionDestinationRefs, false)
			} else {
				require.Empty(t, exceptions)
			}
		})
	}
}
