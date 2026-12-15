package wfrule

import (
	"context"
	"encoding/json"
	"testing"

	clientv2 "github.com/Yamashou/gqlgenc/clientv2"
	cato "github.com/catonetworks/cato-go-sdk"
	cato_models "github.com/catonetworks/cato-go-sdk/models"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"github.com/vektah/gqlparser/v2/gqlerror"

	"github.com/catonetworks/terraform-provider-cato/internal/provider/mocks"
	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/catoclient"
	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/idname"
	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/policy/categorygroup"
	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/policyrule"
)

func TestApplicationCategoryAndGroup(t *testing.T) {
	t.Parallel()
	for _, operation := range []string{"Create", "Update", "Read", "Read after migration"} {
		t.Run(operation, func(t *testing.T) {
			testApplicationCategoryAndGroup(t, operation)
		})
	}
}

func testApplicationCategoryAndGroup(t *testing.T, operation string) {
	t.Helper()
	const account = "account-123"
	const categoryID, categoryName = "category-1", "Training"
	const groupID, groupName = "group-1", "Advanced Training"
	for _, tc := range []struct {
		name, field string
		by          cato_models.ObjectRefBy
		mapped      bool
		unrelated   bool
	}{
		{name: "old account, CustomCategory IDs", field: "custom_category", by: cato_models.ObjectRefByID},
		{name: "old account, CustomCategory Names", field: "custom_category", by: cato_models.ObjectRefByName},
		{name: "new account, CustomCategory IDs", field: "custom_category", by: cato_models.ObjectRefByID, mapped: true},
		{name: "new account, CustomCategory Names", field: "custom_category", by: cato_models.ObjectRefByName, mapped: true},
		{name: "lookup returns only unrelated categories", field: "custom_category", by: cato_models.ObjectRefByID, unrelated: true},
		{name: "Group IDs", field: "group", by: cato_models.ObjectRefByID},
		{name: "Group Names", field: "group", by: cato_models.ObjectRefByName},
	} {
		if operation == "Read after migration" && !tc.mapped {
			continue
		}
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			api := mocks.NewWanFirewallRuleClient(t)
			r := &WanFwRuleResource{client: &catoclient.Service{AccountId: account}, apiClient: api}
			var schemaResp resource.SchemaResponse
			r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)

			id, name, other := categoryID, categoryName, "group"
			if tc.field == "group" {
				id, name, other = groupID, groupName, "custom_category"
			}
			ref := idname.Ref{ID: types.StringValue(id)}
			if tc.by == cato_models.ObjectRefByName {
				ref = idname.Ref{Name: types.StringValue(name)}
			}
			refs, diags := types.SetValueFrom(ctx, idname.RefObjectType, []idname.Ref{ref})
			require.False(t, diags.HasError(), "%v", diags)
			ruleAttrs := map[string]attr.Value{
				"name":        types.StringValue("test-rule"),
				"id":          types.StringValue("rule-123"),
				"enabled":     types.BoolValue(true),
				"application": referenceTestObject(t, wanApplicationWithGroupsAttrTypes, map[string]attr.Value{tc.field: refs}),
			}

			exception := referenceTestObject(t, wanExceptionWithGroupsAttrTypes, map[string]attr.Value{
				"name":        types.StringValue("exception"),
				"application": referenceTestObject(t, wanApplicationWithGroupsAttrTypes, map[string]attr.Value{tc.field: refs}),
			})
			ruleAttrs["exceptions"] = types.SetValueMust(exception.Type(ctx), []attr.Value{exception})

			position := referenceTestObject(t, policyrule.PositionAttrTypes, map[string]attr.Value{
				"position": types.StringValue("LAST_IN_POLICY"),
			})
			plan := tfsdk.Plan{Schema: schemaResp.Schema}
			planned := Rule{At: position, Rule: referenceTestObject(t, wanRuleWithGroupsAttrTypes, ruleAttrs)}
			diags = plan.Set(ctx, planned)
			require.False(t, diags.HasError(), "%v", diags)

			var mappingCall *mock.Call
			if tc.field == "custom_category" {
				lookup := api.EXPECT().GroupsCustomCategoryToGroupsMapping(mock.Anything, account, cato_models.PagingInput{Limit: 100})
				switch {
				case tc.mapped:
					var mapping cato.GroupsCustomCategoryToGroupsMapping
					require.NoError(t, json.Unmarshal([]byte(`{"groups":{"customCategoryToGroupsMapping":{"items":[
                        {"customCategoryId":"category-1","customCategoryName":"Training","groupId":"group-1","groupName":"Advanced Training","groupAvailable":true}
                    ]}}}`), &mapping))
					mappingCall = lookup.Return(&mapping, nil).Once()
				case tc.unrelated:
					var mapping cato.GroupsCustomCategoryToGroupsMapping
					require.NoError(t, json.Unmarshal([]byte(`{"groups":{"customCategoryToGroupsMapping":{"items":[
                        {"customCategoryId":"other-category","customCategoryName":"Other","groupId":"other-group","groupAvailable":true}
                    ]}}}`), &mapping))
					mappingCall = lookup.Return(&mapping, nil).Once()
				default:
					errors := gqlerror.List{&gqlerror.Error{Message: `Cannot query field "customCategoryToGroupsMapping" on type "GroupsQueries".`}}
					mappingCall = lookup.Return(nil, &clientv2.ErrorResponse{GqlErrors: &errors}).Once()
				}
			}

			sendGroup := tc.mapped || tc.field == "group"
			pick := func(id, name string) string {
				if tc.by == cato_models.ObjectRefByID {
					return id
				}
				return name
			}
			assertApplication := func(categories []*cato_models.CustomCategoryRefInput, groups []*cato_models.GroupRefInput) {
				if sendGroup {
					require.Empty(t, categories)
					require.Equal(t, []*cato_models.GroupRefInput{{By: tc.by, Input: pick(groupID, groupName)}}, groups)
				} else {
					require.Empty(t, groups)
					require.Equal(t, []*cato_models.CustomCategoryRefInput{{By: tc.by, Input: pick(categoryID, categoryName)}}, categories)
				}
			}
			expectApplicationMutation(t, api, account, operation, mappingCall, assertApplication)

			expectApplicationRead(t, api, account, sendGroup || operation == "Read", sendGroup && (operation != "Read" || !tc.mapped))

			result := applyApplicationTest(t, r, plan, planned, operation)

			var state Rule
			diags = result.Get(ctx, &state)
			require.False(t, diags.HasError(), "%v", diags)
			assertState := func(rule types.Object) {
				application := rule.Attributes()["application"].(types.Object).Attributes()
				require.Empty(t, application[other].(types.Set).Elements())
				var actual []idname.Ref
				diags := application[tc.field].(types.Set).ElementsAs(ctx, &actual, false)
				require.False(t, diags.HasError(), "%v", diags)
				require.Equal(t, []idname.Ref{{ID: types.StringValue(id), Name: types.StringValue(name)}}, actual)
				assertMappedApplicationGroups(t, application, tc.mapped, groupID, groupName)
			}
			assertState(state.Rule)

			exceptions := state.Rule.Attributes()["exceptions"].(types.Set).Elements()
			require.Len(t, exceptions, 1)
			assertState(exceptions[0].(types.Object))
		})
	}
}

func referenceTestObject(t *testing.T, shape map[string]attr.Type, values map[string]attr.Value) types.Object {
	t.Helper()
	for name, valueType := range shape {
		if _, exists := values[name]; !exists {
			value, err := valueType.ValueFromTerraform(t.Context(), tftypes.NewValue(valueType.TerraformType(t.Context()), nil))
			require.NoError(t, err)
			values[name] = value
		}
	}
	return types.ObjectValueMust(shape, values)
}

func assertMappedApplicationGroups(t *testing.T, attrs map[string]attr.Value, mapped bool, groupID, groupName string) {
	t.Helper()
	groups, ok := attrs["mapped_groups"].(types.Set)
	require.True(t, ok, "missing mapped_groups in state")
	if !mapped {
		require.Empty(t, groups.Elements())
		return
	}
	var refs []idname.Ref
	require.Empty(t, groups.ElementsAs(t.Context(), &refs, false))
	require.Equal(t, []idname.Ref{{ID: types.StringValue(groupID), Name: types.StringValue(groupName)}}, refs)
}

func expectApplicationMutation(
	t *testing.T, api *mocks.WanFirewallRuleClient, account, operation string, mappingCall *mock.Call,
	assertApplication func([]*cato_models.CustomCategoryRefInput, []*cato_models.GroupRefInput),
) {
	t.Helper()
	switch operation {
	case "Create":
		var added cato.PolicyWanFirewallAddRule
		require.NoError(t, json.Unmarshal([]byte(`{"policy":{"wanFirewall":{"addRule":{"status":"SUCCESS","rule":{"rule":{"id":"rule-123"}}}}}}`), &added))
		add := api.EXPECT().PolicyWanFirewallAddRule(mock.Anything, mock.Anything, account).
			Run(func(_ context.Context, input cato_models.WanFirewallAddRuleInput, _ string, _ ...clientv2.RequestInterceptor) {
				require.NotNil(t, input.Rule.Application)
				assertApplication(input.Rule.Application.CustomCategory, input.Rule.Application.Group)
				assertApplication(input.Rule.Exceptions[0].Application.CustomCategory, input.Rule.Exceptions[0].Application.Group)
			}).Return(&added, nil).Once()
		if mappingCall != nil {
			add.NotBefore(mappingCall)
		}
	case "Update":
		var moved cato.PolicyWanFirewallMoveRule
		require.NoError(t, json.Unmarshal([]byte(`{"policy":{"wanFirewall":{"moveRule":{"status":"SUCCESS"}}}}`), &moved))
		api.EXPECT().PolicyWanFirewallMoveRule(mock.Anything, mock.Anything, account).Return(&moved, nil).Once()
		var updated cato.PolicyWanFirewallUpdateRule
		require.NoError(t, json.Unmarshal([]byte(`{"policy":{"wanFirewall":{"updateRule":{"status":"SUCCESS"}}}}`), &updated))
		update := api.EXPECT().PolicyWanFirewallUpdateRule(mock.Anything, mock.Anything, account).
			Run(func(_ context.Context, input cato_models.WanFirewallUpdateRuleInput, _ string, _ ...clientv2.RequestInterceptor) {
				require.Equal(t, "rule-123", input.ID)
				require.NotNil(t, input.Rule.Application)
				assertApplication(input.Rule.Application.CustomCategory, input.Rule.Application.Group)
				assertApplication(input.Rule.Exceptions[0].Application.CustomCategory, input.Rule.Exceptions[0].Application.Group)
			}).Return(&updated, nil).Once()
		if mappingCall != nil {
			update.NotBefore(mappingCall)
		}
	}
	if operation == "Create" || operation == "Update" {
		api.EXPECT().PolicyWanFirewallPublishPolicyRevision(mock.Anything, mock.Anything, account).Return(nil, nil).Once()
	}
}

func applyApplicationTest(t *testing.T, r resource.Resource, plan tfsdk.Plan, model any, operation string) tfsdk.State {
	t.Helper()
	ctx := t.Context()
	state := tfsdk.State{Schema: plan.Schema}
	if operation == "Create" {
		response := resource.CreateResponse{State: state}
		r.Create(ctx, resource.CreateRequest{Plan: plan}, &response)
		require.False(t, response.Diagnostics.HasError(), "%v", response.Diagnostics)
		return response.State
	}
	require.Empty(t, state.Set(ctx, model))
	if operation == "Update" {
		response := resource.UpdateResponse{State: state}
		r.Update(ctx, resource.UpdateRequest{Plan: plan, State: state}, &response)
		require.False(t, response.Diagnostics.HasError(), "%v", response.Diagnostics)
		return response.State
	}
	response := resource.ReadResponse{State: state}
	r.Read(ctx, resource.ReadRequest{State: state}, &response)
	require.False(t, response.Diagnostics.HasError(), "%v", response.Diagnostics)
	return response.State
}

func expectApplicationRead(t *testing.T, api *mocks.WanFirewallRuleClient, account string, readGroups, storedAsGroups bool) {
	t.Helper()
	const groupID, groupName = "group-1", "Advanced Training"
	application := `{"customCategory":[{"id":"category-1","name":"Training"}]}`
	if storedAsGroups {
		application = `{}`
	}
	var policy cato.Policy
	require.NoError(t, json.Unmarshal([]byte(`{"policy":{"wanFirewall":{"policy":{"rules":[{"rule":{
                "id":"rule-123","name":"test-rule","enabled":true,"application":`+application+`, "exceptions":[{"name":"exception","application":`+application+`}]`+`
            }}]}}}}`), &policy))
	api.EXPECT().PolicyWanFirewall(mock.Anything, mock.Anything, account).Return(&policy, nil).Once()

	if readGroups {
		var groups []*cato_models.GroupRef
		if storedAsGroups {
			groups = []*cato_models.GroupRef{{ID: groupID, Name: groupName}}
		}
		api.EXPECT().PolicyWanFirewallApplicationGroups(mock.Anything, account, "rule-123").
			Return(&categorygroup.RuleGroups{Application: groups, Exceptions: map[string][]*cato_models.GroupRef{"exception": groups}}, nil).Once()
	}
}

func TestClearOmittedApplicationReferences(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		legacy, group bool
		mapping       categorygroup.Mapping
	}{
		{legacy: true},
		{legacy: true, mapping: categorygroup.Mapping{}},
		{group: true},
		{legacy: true, group: true},
	} {
		ctx := t.Context()
		priorRefs, diags := types.SetValueFrom(ctx, idname.RefObjectType, []idname.Ref{{ID: types.StringValue("prior-id")}})
		require.Empty(t, diags)
		refs := map[string]attr.Value{}
		if tc.legacy {
			refs["custom_category"] = priorRefs
		}
		if tc.group {
			refs["group"] = priorRefs
		}
		prior := referenceTestObject(t, wanRuleWithGroupsAttrTypes, map[string]attr.Value{
			"application": referenceTestObject(t, wanApplicationWithGroupsAttrTypes, refs),
		})
		rule := referenceTestObject(t, wanRuleWithGroupsAttrTypes, map[string]attr.Value{})
		input, diags := hydrateWanRuleAPI(ctx, Rule{Rule: rule}, prior, tc.mapping)
		require.Empty(t, diags)
		app := input.Update.Rule.Application
		require.NotNil(t, app)
		require.Empty(t, app.CustomCategory)
		require.Empty(t, app.Group)
		require.Equal(t, tc.legacy && tc.mapping == nil, app.CustomCategory != nil)
		require.Equal(t, tc.group || tc.mapping != nil, app.Group != nil)
	}
}

func TestUpdatePreservesStateWhenPublishedRuleIsMissing(t *testing.T) {
	t.Parallel()
	const account = "account-123"
	ctx := t.Context()
	api := mocks.NewWanFirewallRuleClient(t)
	r := &WanFwRuleResource{client: &catoclient.Service{AccountId: account}, apiClient: api}
	var schemaResp resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
	at := referenceTestObject(t, policyrule.PositionAttrTypes, map[string]attr.Value{"position": types.StringValue("LAST_IN_POLICY")})
	model := Rule{At: at, Rule: referenceTestObject(t, wanRuleWithGroupsAttrTypes, map[string]attr.Value{
		"id": types.StringValue("rule-123"), "name": types.StringValue("configured-rule"),
	})}
	prior := tfsdk.State{Schema: schemaResp.Schema}
	plan := tfsdk.Plan{Schema: schemaResp.Schema}
	require.Empty(t, prior.Set(ctx, model))
	require.Empty(t, plan.Set(ctx, model))

	var moved cato.PolicyWanFirewallMoveRule
	require.NoError(t, json.Unmarshal([]byte(`{"policy":{"wanFirewall":{"moveRule":{"status":"SUCCESS"}}}}`), &moved))
	api.EXPECT().PolicyWanFirewallMoveRule(mock.Anything, mock.Anything, account).Return(&moved, nil).Once()
	api.EXPECT().PolicyWanFirewallUpdateRule(mock.Anything, mock.Anything, account).Return(SuccessfulUpdateRuleResponse("rule-123"), nil).Once()
	api.EXPECT().PolicyWanFirewallPublishPolicyRevision(mock.Anything, mock.Anything, account).Return(nil, nil).Once()
	api.EXPECT().PolicyWanFirewall(mock.Anything, mock.Anything, account).Return(EmptyWanFirewallPolicyResponse(), nil).Once()

	response := resource.UpdateResponse{State: prior}
	r.Update(ctx, resource.UpdateRequest{Plan: plan, State: prior}, &response)
	require.True(t, response.Diagnostics.HasError())
	require.Contains(t, response.Diagnostics.Errors()[0].Detail(), `Rule "rule-123" was missing`)
	require.True(t, prior.Raw.Equal(response.State.Raw))
}
