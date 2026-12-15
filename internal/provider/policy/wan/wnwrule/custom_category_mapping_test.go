package wnwrule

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
	}{
		{"old account, CustomCategory IDs", "custom_category", cato_models.ObjectRefByID, false},
		{"old account, CustomCategory Names", "custom_category", cato_models.ObjectRefByName, false},
		{"new account, CustomCategory IDs", "custom_category", cato_models.ObjectRefByID, true},
		{"new account, CustomCategory Names", "custom_category", cato_models.ObjectRefByName, true},
		{"Group IDs", "group", cato_models.ObjectRefByID, false},
		{"Group Names", "group", cato_models.ObjectRefByName, false},
	} {
		if operation == "Read after migration" && !tc.mapped {
			continue
		}
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			api := mocks.NewWanNetworkRuleClient(t)
			r := &wanNetworkRuleResource{client: &catoclient.Service{AccountId: account}, apiClient: api}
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
				"application": referenceTestObject(t, WanNetworkApplicationAttrTypes, map[string]attr.Value{tc.field: refs}),
			}

			exception := referenceTestObject(t, WanNetworkExceptionAttrTypes, map[string]attr.Value{
				"name":        types.StringValue("exception"),
				"application": referenceTestObject(t, WanNetworkExceptionApplicationAttrTypes, map[string]attr.Value{tc.field: refs}),
			})
			ruleAttrs["exceptions"] = types.SetValueMust(exception.Type(ctx), []attr.Value{exception})

			position := referenceTestObject(t, policyrule.PositionAttrTypes, map[string]attr.Value{
				"position": types.StringValue("LAST_IN_POLICY"),
			})
			plan := tfsdk.Plan{Schema: schemaResp.Schema}
			planned := Rule{At: position, Rule: referenceTestObject(t, WanNetworkRuleRuleAttrTypes, ruleAttrs)}
			diags = plan.Set(ctx, planned)
			require.False(t, diags.HasError(), "%v", diags)

			var mappingCall *mock.Call
			if tc.field == "custom_category" {
				lookup := api.EXPECT().GroupsCustomCategoryToGroupsMapping(mock.Anything, account, cato_models.PagingInput{Limit: 100})
				if tc.mapped {
					var mapping cato.GroupsCustomCategoryToGroupsMapping
					require.NoError(t, json.Unmarshal([]byte(`{"groups":{"customCategoryToGroupsMapping":{"items":[
                        {"customCategoryId":"category-1","customCategoryName":"Training","groupId":"group-1","groupName":"Advanced Training","groupAvailable":true}
                    ]}}}`), &mapping))
					mappingCall = lookup.Return(&mapping, nil).Once()
				} else {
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

			application := `{"customCategory":[{"id":"category-1","name":"Training"}]}`
			if sendGroup && (operation != "Read" || !tc.mapped) {
				application = `{"group":[{"id":"group-1","name":"Advanced Training"}]}`
			}
			var policy cato.WanNetworkPolicy
			require.NoError(t, json.Unmarshal([]byte(`{"policy":{"wanNetwork":{"policy":{"rules":[{"rule":{
                "id":"rule-123","name":"test-rule","enabled":true,"application":`+application+`, "exceptions":[{"name":"exception","application":`+application+`}]`+`
            }}]}}}}`), &policy))
			api.EXPECT().WanNetworkPolicy(mock.Anything, account).Return(&policy, nil).Once()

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
	t *testing.T, api *mocks.WanNetworkRuleClient, account, operation string, mappingCall *mock.Call,
	assertApplication func([]*cato_models.CustomCategoryRefInput, []*cato_models.GroupRefInput),
) {
	t.Helper()
	switch operation {
	case "Create":
		var added cato.PolicyWanNetworkAddRule
		require.NoError(t, json.Unmarshal([]byte(`{"policy":{"wanNetwork":{"addRule":{"status":"SUCCESS","rule":{"rule":{"id":"rule-123"}}}}}}`), &added))
		add := api.EXPECT().PolicyWanNetworkAddRule(mock.Anything, mock.Anything, account).
			Run(func(_ context.Context, input cato_models.WanNetworkAddRuleInput, _ string, _ ...clientv2.RequestInterceptor) {
				require.NotNil(t, input.Rule.Application)
				assertApplication(input.Rule.Application.CustomCategory, input.Rule.Application.Group)
				assertApplication(input.Rule.Exceptions[0].Application.CustomCategory, input.Rule.Exceptions[0].Application.Group)
			}).Return(&added, nil).Once()
		if mappingCall != nil {
			add.NotBefore(mappingCall)
		}
	case "Update":
		var updated cato.PolicyWanNetworkUpdateRule
		require.NoError(t, json.Unmarshal([]byte(`{"policy":{"wanNetwork":{"updateRule":{"status":"SUCCESS"}}}}`), &updated))
		update := api.EXPECT().PolicyWanNetworkUpdateRule(mock.Anything, mock.Anything, account).
			Run(func(_ context.Context, input cato_models.WanNetworkUpdateRuleInput, _ string, _ ...clientv2.RequestInterceptor) {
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
		api.EXPECT().PolicyWanNetworkPublishPolicyRevision(mock.Anything, account).Return(nil, nil).Once()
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
		prior := referenceTestObject(t, WanNetworkRuleRuleAttrTypes, map[string]attr.Value{
			"application": referenceTestObject(t, WanNetworkApplicationAttrTypes, refs),
		})
		rule := referenceTestObject(t, WanNetworkRuleRuleAttrTypes, map[string]attr.Value{})
		input, diags := hydrateWanNetworkRuleAPI(ctx, Rule{Rule: rule}, prior, tc.mapping)
		require.Empty(t, diags)
		app := input.update.Rule.Application
		require.NotNil(t, app)
		require.Empty(t, app.CustomCategory)
		require.Empty(t, app.Group)
		require.Equal(t, tc.legacy && tc.mapping == nil, app.CustomCategory != nil)
		require.Equal(t, tc.group || tc.mapping != nil, app.Group != nil)
	}
}
