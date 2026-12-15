package ifrule

import (
	"encoding/json"
	"net/http"
	"testing"

	clientv2 "github.com/Yamashou/gqlgenc/clientv2"
	cato_models "github.com/catonetworks/cato-go-sdk/models"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"github.com/vektah/gqlparser/v2/gqlerror"

	"github.com/catonetworks/terraform-provider-cato/internal/provider/mocks"
	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/catoclient"
	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/idname"
)

type destinationClearWireFields struct {
	Destination map[string]json.RawMessage
	Exceptions  []struct{ Destination map[string]json.RawMessage }
}

func readDestinationClearWire(t *testing.T, req *http.Request) destinationClearWireFields {
	t.Helper()
	var body struct{ Variables map[string]json.RawMessage }
	var update struct{ Rule destinationClearWireFields }
	require.NoError(t, json.NewDecoder(req.Body).Decode(&body))
	require.NoError(t, json.Unmarshal(body.Variables["internetFirewallUpdateRuleInput"], &update))
	return update.Rule
}

func TestUnnamedExceptionUpdateClearsGroupsAfterMatchingOtherExceptions(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	api := mocks.NewInternetFirewallPolicyClient(t)
	resource := &InternetFwRuleResource{Client: &catoclient.Service{AccountId: "account-123"}, IfwClient: api}
	plan := ruleModelWithDestinationRefs(t, "custom_category", cato_models.ObjectRefByID)
	prior := priorMappedDestinationRule(t, plan.Rule, false)
	priorAttrs, planAttrs := prior.Attributes(), plan.Rule.Attributes()
	priorA := priorAttrs["exceptions"].(types.Set).Elements()[0].(types.Object)
	oldB := priorA.Attributes()
	oldB["name"] = types.StringValue("Training exception")
	dest := priorAttrs["destination"].(types.Object).Attributes()
	dest["fqdn"] = types.ListValueMust(types.StringType, []attr.Value{types.StringValue("training.example")})
	oldB["destination"] = types.ObjectValueMust(IfwDestAttrTypes, dest)
	priorB := types.ObjectValueMust(IfwExceptionObjectType.AttrTypes, oldB)
	priorAttrs["exceptions"] = types.SetValueMust(IfwExceptionObjectType, []attr.Value{priorA, priorB})
	priorAttrs["destination"] = types.ObjectNull(IfwDestAttrTypes)
	prior = types.ObjectValueMust(InternetFirewallRuleRuleAttrTypes, priorAttrs)
	nextA := planAttrs["exceptions"].(types.Set).Elements()[0].(types.Object).Attributes()
	nextA["name"] = types.StringNull()
	nextB := priorB.Attributes()
	nextDest := nextB["destination"].(types.Object).Attributes()
	nextDest["custom_category"] = types.SetNull(idname.RefObjectType)
	nextDest["mapped_groups"] = types.SetNull(idname.RefObjectType)
	nextB["name"] = types.StringNull()
	nextB["destination"] = types.ObjectValueMust(IfwDestAttrTypes, nextDest)
	planAttrs["exceptions"] = types.SetValueMust(IfwExceptionObjectType, []attr.Value{
		types.ObjectValueMust(IfwExceptionObjectType.AttrTypes, nextA), types.ObjectValueMust(IfwExceptionObjectType.AttrTypes, nextB),
	})
	planAttrs["destination"] = types.ObjectNull(IfwDestAttrTypes)
	plan.Rule = types.ObjectValueMust(InternetFirewallRuleRuleAttrTypes, planAttrs)

	mapping := categoryMappingResponse()
	mapping.Groups.CustomCategoryToGroupsMapping.Items = mapping.Groups.CustomCategoryToGroupsMapping.Items[:1]
	api.EXPECT().GroupsCustomCategoryToGroupsMapping(mock.Anything, "account-123", cato_models.PagingInput{Limit: 100}).Return(mapping, nil).Once()
	applied := destinationReferenceGroupResponse()
	applied.Exceptions = append(applied.Exceptions, &cato_models.InternetFirewallRuleException{Name: "Training exception", Destination: applied.Destination})
	applied.Destination = nil
	api.EXPECT().PolicyInternetFirewallDestinationGroups(mock.Anything, "account-123", "rule-123").Return(applied, nil).Once()

	input, diags := HydrateIfwRuleAPI(ctx, plan)
	selected, _ := resource.prepareDestinationGroups(ctx, plan.Rule, prior, &input, &diags)
	require.Empty(t, diags)
	require.Nil(t, selected)
	sdk := newDestinationGroupTestClient(t, func(req *http.Request) string {
		rule := readDestinationClearWire(t, req)
		require.Len(t, rule.Exceptions, 2)
		exA, exB := rule.Exceptions[0].Destination, rule.Exceptions[1].Destination
		require.JSONEq(t, `[{"by":"ID","input":"cc-support"}]`, string(exA["customCategory"]))
		require.Equal(t, "[]", string(exA["group"]))
		require.JSONEq(t, `["training.example"]`, string(exB["fqdn"]))
		require.Equal(t, "[]", string(exB["group"]), "after Support is matched by category, Training is the only remaining match")
		return `{"data":{}}`
	})
	_, err := sdk.PolicyInternetFirewallUpdateRule(ctx, nil, input.Update, "account-123")
	require.NoError(t, err)
}

func TestLegacyDestinationCategoryRemovalWire(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name                                    string
		removeAll, unsupported, completeMapping bool
	}{
		{name: "remove one category on an older account", unsupported: true},
		{name: "remove all legacy categories with partial mapping", removeAll: true},
		{name: "remove all legacy categories with complete mapping", removeAll: true, completeMapping: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			api := mocks.NewInternetFirewallPolicyClient(t)
			resource := &InternetFwRuleResource{Client: &catoclient.Service{AccountId: "account-123"}, IfwClient: api}
			plan := ruleModelWithDestinationRefs(t, "custom_category", cato_models.ObjectRefByID)
			prior := priorMappedDestinationRule(t, plan.Rule, false)
			priorAttrs, planAttrs := prior.Attributes(), plan.Rule.Attributes()
			planAttrs["exceptions"] = types.SetNull(IfwExceptionObjectType)
			priorAttrs["exceptions"] = types.SetNull(IfwExceptionObjectType)
			previous := priorAttrs["destination"].(types.Object).Attributes()
			previous["custom_category"] = destinationWithRefs(t, "custom_category",
				idname.Ref{ID: types.StringValue(ruleDestinationRefs.categoryID), Name: types.StringValue(ruleDestinationRefs.categoryName)},
				idname.Ref{ID: types.StringValue(exceptionDestinationRefs.categoryID), Name: types.StringValue(exceptionDestinationRefs.categoryName)},
			).Attributes()["custom_category"]
			priorAttrs["destination"] = types.ObjectValueMust(IfwDestAttrTypes, previous)
			prior = types.ObjectValueMust(InternetFirewallRuleRuleAttrTypes, priorAttrs)
			if tc.removeAll {
				planAttrs["destination"] = types.ObjectNull(IfwDestAttrTypes)
			}
			plan.Rule = types.ObjectValueMust(InternetFirewallRuleRuleAttrTypes, planAttrs)
			mapping := categoryMappingResponse()
			if !tc.completeMapping {
				mapping.Groups.CustomCategoryToGroupsMapping.Items = mapping.Groups.CustomCategoryToGroupsMapping.Items[:1]
			}
			api.EXPECT().GroupsCustomCategoryToGroupsMapping(mock.Anything, "account-123", cato_models.PagingInput{Limit: 100}).Return(mapping, nil).Once()
			groupRead := api.EXPECT().PolicyInternetFirewallDestinationGroups(mock.Anything, "account-123", "rule-123")
			if tc.unsupported {
				errs := gqlerror.List{&gqlerror.Error{Message: `Cannot query field "group" on type "InternetFirewallDestination".`}}
				groupRead.Return(nil, &clientv2.ErrorResponse{NetworkError: &clientv2.HTTPError{Code: http.StatusBadRequest}, GqlErrors: &errs}).Once()
			} else {
				groupRead.Return(&cato_models.InternetFirewallRule{ID: "rule-123", Destination: &cato_models.InternetFirewallDestination{}}, nil).Once()
			}
			input, diags := HydrateIfwRuleAPI(ctx, plan)
			_, _ = resource.prepareDestinationGroups(ctx, plan.Rule, prior, &input, &diags)
			require.Empty(t, diags)
			sdk := newDestinationGroupTestClient(t, func(req *http.Request) string {
				rule := readDestinationClearWire(t, req)
				require.NotContains(t, rule.Destination, "group")
				want := `[{"by":"ID","input":"cc-training"}]`
				if tc.removeAll {
					want = "[]"
				}
				require.JSONEq(t, want, string(rule.Destination["customCategory"]))
				return `{"data":{}}`
			})
			_, err := sdk.PolicyInternetFirewallUpdateRule(ctx, nil, input.Update, "account-123")
			require.NoError(t, err)
		})
	}
}

func TestDestinationCategoryToGroupSwitchClearsCategoriesWire(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	api := mocks.NewInternetFirewallPolicyClient(t)
	resource := &InternetFwRuleResource{Client: &catoclient.Service{AccountId: "account-123"}, IfwClient: api}
	plan := ruleModelWithDestinationRefs(t, "group", cato_models.ObjectRefByID)
	planAttrs := plan.Rule.Attributes()
	planAttrs["exceptions"] = types.SetNull(IfwExceptionObjectType)
	planAttrs["id"] = types.StringValue("rule-123")
	// An omitted custom_category is planned as an empty set.
	destination := planAttrs["destination"].(types.Object).Attributes()
	destination["custom_category"] = types.SetValueMust(idname.RefObjectType, nil)
	planAttrs["destination"] = types.ObjectValueMust(IfwDestAttrTypes, destination)
	plan.Rule = types.ObjectValueMust(InternetFirewallRuleRuleAttrTypes, planAttrs)
	priorAttrs := plan.Rule.Attributes()
	priorAttrs["destination"] = destinationWithRefs(t, "custom_category",
		idname.Ref{ID: types.StringValue(ruleDestinationRefs.categoryID), Name: types.StringValue(ruleDestinationRefs.categoryName)})
	prior := types.ObjectValueMust(InternetFirewallRuleRuleAttrTypes, priorAttrs)

	input, diags := HydrateIfwRuleAPI(ctx, plan)
	_, _ = resource.prepareDestinationGroups(ctx, plan.Rule, prior, &input, &diags)
	require.Empty(t, diags)
	sdk := newDestinationGroupTestClient(t, func(req *http.Request) string {
		rule := readDestinationClearWire(t, req)
		require.JSONEq(t, "[]", string(rule.Destination["customCategory"]))
		require.JSONEq(t, `[{"by":"ID","input":"group-training"}]`, string(rule.Destination["group"]))
		return `{"data":{}}`
	})
	_, err := sdk.PolicyInternetFirewallUpdateRule(ctx, nil, input.Update, "account-123")
	require.NoError(t, err)
}
