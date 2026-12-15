package ifrule

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	clientv2 "github.com/Yamashou/gqlgenc/clientv2"
	cato "github.com/catonetworks/cato-go-sdk"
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

func TestDestinationGroupsSDKProjection(t *testing.T) {
	t.Parallel()
	sdk := newDestinationGroupTestClient(t, func(req *http.Request) string {
		var body struct {
			Query     string            `json:"query"`
			Variables map[string]string `json:"variables"`
		}
		require.NoError(t, json.NewDecoder(req.Body).Decode(&body))
		require.Equal(t, "account-123", body.Variables["accountId"])
		require.Contains(t, body.Query, "destination { group { id name } }")
		return `{"data":{"policy":{"internetFirewall":{"policy":{"rules":[
			{"rule":{"id":"other-rule","destination":{"group":[]},"exceptions":[]}},
			{"rule":{"id":"rule-123","destination":{"group":[{"id":"group-1","name":"Training"}]},
				"exceptions":[{"name":"Support","destination":{"group":[{"id":"group-2","name":"Support"}]}}]}}
		]}}}}}`
	})
	rule, err := sdk.PolicyInternetFirewallDestinationGroups(t.Context(), "account-123", "rule-123")
	require.NoError(t, err)
	require.Equal(t, []*cato_models.GroupRef{{ID: "group-1", Name: "Training"}}, rule.Destination.Group)
	require.Equal(t, "Support", rule.Exceptions[0].Name)
	require.Equal(t, []*cato_models.GroupRef{{ID: "group-2", Name: "Support"}}, rule.Exceptions[0].Destination.Group)
}

func TestDestinationGroupsSDKMutationFields(t *testing.T) {
	t.Parallel()
	legacy := []*cato_models.CustomCategoryRefInput{{By: cato_models.ObjectRefByID, Input: "cc-1"}}
	groups := []*cato_models.GroupRefInput{{By: cato_models.ObjectRefByID, Input: "group-2"}}
	exceptions := []*cato_models.InternetFirewallRuleExceptionInput{
		{Name: "Support", Destination: &cato_models.InternetFirewallDestinationInput{Group: groups}},
	}
	t.Run("create", func(t *testing.T) {
		t.Parallel()
		sdk := newDestinationGroupTestClient(t, func(req *http.Request) string {
			root, exception := destinationMutationFields(t, req, "internetFirewallAddRuleInput")
			require.NotContains(t, root, "group")
			require.JSONEq(t, `[{"by":"ID","input":"cc-1"}]`, string(root["customCategory"]))
			require.NotContains(t, exception, "customCategory")
			require.JSONEq(t, `[{"by":"ID","input":"group-2"}]`, string(exception["group"]))
			return `{"data":{}}`
		})
		_, err := sdk.PolicyInternetFirewallAddRule(t.Context(), cato_models.InternetFirewallAddRuleInput{
			Rule: &cato_models.InternetFirewallAddRuleDataInput{
				Destination: &cato_models.InternetFirewallDestinationInput{CustomCategory: legacy},
				Exceptions:  exceptions,
			},
		}, "account-123")
		require.NoError(t, err)
	})
	t.Run("clear on update", func(t *testing.T) {
		t.Parallel()
		sdk := newDestinationGroupTestClient(t, func(req *http.Request) string {
			root, exception := destinationMutationFields(t, req, "internetFirewallUpdateRuleInput")
			require.JSONEq(t, "[]", string(root["group"]))
			require.NotContains(t, exception, "customCategory")
			require.JSONEq(t, `[{"by":"ID","input":"group-2"}]`, string(exception["group"]))
			return `{"data":{}}`
		})
		_, err := sdk.PolicyInternetFirewallUpdateRule(t.Context(), nil, cato_models.InternetFirewallUpdateRuleInput{
			ID: "rule-123",
			Rule: &cato_models.InternetFirewallUpdateRuleDataInput{
				Destination: &cato_models.InternetFirewallDestinationUpdateInput{Group: []*cato_models.GroupRefInput{}},
				Exceptions:  exceptions,
			},
		}, "account-123")
		require.NoError(t, err)
	})
}

type destinationUpdateWireCase struct {
	name                                 string
	remove, previewOnly, exposedGroup    bool
	unnamed, legacy, complete, ambiguous bool
}

func TestPreviouslyMappedDestinationUpdateWire(t *testing.T) {
	t.Parallel()
	for _, tc := range []destinationUpdateWireCase{
		{name: "fall back to legacy categories"},
		{name: "remove mapped criteria", remove: true},
		{name: "fall back with migration suggestions only", previewOnly: true},
		{name: "fall back after refresh exposed previously mapped groups", exposedGroup: true},
		{name: "fall back for an unnamed exception with an API name", unnamed: true},
		{name: "remove mapped criteria from an unnamed exception with an API name", unnamed: true, remove: true},
		{name: "remove legacy criteria with partial mappings", legacy: true, remove: true},
		{name: "remove legacy criteria with complete mappings", legacy: true, remove: true, complete: true},
		{name: "skip an ambiguous unnamed exception", unnamed: true, ambiguous: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			api := mocks.NewInternetFirewallPolicyClient(t)
			resource := &InternetFwRuleResource{Client: &catoclient.Service{AccountId: "account-123"}, IfwClient: api}
			plan := ruleModelWithDestinationRefs(t, "custom_category", cato_models.ObjectRefByID)
			prior := priorMappedDestinationRule(t, plan.Rule, tc.exposedGroup)
			mapping := categoryMappingResponse()
			items := mapping.Groups.CustomCategoryToGroupsMapping.Items
			mapping.Groups.CustomCategoryToGroupsMapping.Items = items[:1]
			if tc.remove {
				mapping.Groups.CustomCategoryToGroupsMapping.Items = items[1:]
				attrs := plan.Rule.Attributes()
				attrs["destination"] = types.ObjectNull(IfwDestAttrTypes)
				plan.Rule = types.ObjectValueMust(InternetFirewallRuleRuleAttrTypes, attrs)
			}
			if tc.unnamed {
				attrs := plan.Rule.Attributes()
				exception := attrs["exceptions"].(types.Set).Elements()[0].(types.Object).Attributes()
				exception["name"] = types.StringNull()
				if tc.remove {
					exception["destination"] = types.ObjectNull(IfwDestAttrTypes)
				}
				attrs["exceptions"] = types.SetValueMust(IfwExceptionObjectType, []attr.Value{
					types.ObjectValueMust(IfwExceptionObjectType.AttrTypes, exception),
				})
				plan.Rule = types.ObjectValueMust(InternetFirewallRuleRuleAttrTypes, attrs)
			}
			if tc.ambiguous {
				attrs := prior.Attributes()
				exceptions := attrs["exceptions"].(types.Set).Elements()
				second := exceptions[0].(types.Object).Attributes()
				second["name"] = types.StringValue("Second API-assigned exception")
				attrs["exceptions"] = types.SetValueMust(IfwExceptionObjectType,
					append(exceptions, types.ObjectValueMust(IfwExceptionObjectType.AttrTypes, second)))
				prior = types.ObjectValueMust(InternetFirewallRuleRuleAttrTypes, attrs)
			}
			if tc.complete {
				mapping.Groups.CustomCategoryToGroupsMapping.Items = items
			}
			api.EXPECT().GroupsCustomCategoryToGroupsMapping(mock.Anything, "account-123", cato_models.PagingInput{Limit: 100}).
				Return(mapping, nil).Once()
			applied := destinationReferenceGroupResponse()
			if tc.previewOnly {
				applied = &cato_models.InternetFirewallRule{ID: "rule-123"}
			}
			if tc.legacy {
				errors := gqlerror.List{&gqlerror.Error{Message: `Cannot query field "group" on type "InternetFirewallDestination".`}}
				api.EXPECT().PolicyInternetFirewallDestinationGroups(mock.Anything, "account-123", "rule-123").
					Return(nil, &clientv2.ErrorResponse{
						NetworkError: &clientv2.HTTPError{Code: http.StatusBadRequest}, GqlErrors: &errors,
					}).Once()
			} else if !tc.exposedGroup {
				api.EXPECT().PolicyInternetFirewallDestinationGroups(mock.Anything, "account-123", "rule-123").
					Return(applied, nil).Once()
			}

			input, diags := HydrateIfwRuleAPI(ctx, plan)
			selected, readGroups := resource.prepareDestinationGroups(ctx, plan.Rule, prior, &input, &diags)
			require.Empty(t, diags)
			require.Nil(t, selected)
			if tc.legacy {
				require.False(t, readGroups, "legacy updates should skip the unsupported post-update projection")
			}
			sdk := newDestinationGroupTestClient(t, func(req *http.Request) string {
				assertDestinationUpdateWire(t, req, tc)
				return `{"data":{}}`
			})
			_, err := sdk.PolicyInternetFirewallUpdateRule(ctx, nil, input.Update, "account-123")
			require.NoError(t, err)
		})
	}
}

func assertDestinationUpdateWire(t *testing.T, req *http.Request, tc destinationUpdateWireCase) {
	t.Helper()
	root, exception := destinationMutationFields(t, req, "internetFirewallUpdateRuleInput")
	if tc.previewOnly || tc.legacy {
		require.NotContains(t, root, "group")
	} else {
		require.JSONEq(t, "[]", string(root["group"]))
	}
	if tc.previewOnly || tc.legacy || tc.ambiguous {
		require.NotContains(t, exception, "group")
	} else {
		require.JSONEq(t, "[]", string(exception["group"]))
	}
	switch {
	case tc.legacy:
		require.JSONEq(t, "[]", string(root["customCategory"]))
	case tc.remove:
		require.NotContains(t, root, "customCategory")
	default:
		require.JSONEq(t, `[{"by":"ID","input":"cc-training"}]`, string(root["customCategory"]))
	}
	if tc.unnamed && tc.remove {
		require.JSONEq(t, "[]", string(exception["customCategory"]))
	} else {
		require.JSONEq(t, `[{"by":"ID","input":"cc-support"}]`, string(exception["customCategory"]))
	}
}

func priorMappedDestinationRule(t *testing.T, rule types.Object, exposedGroup bool) types.Object {
	t.Helper()
	field := "mapped_groups"
	if exposedGroup {
		field = "group"
	}
	addMappedGroup := func(attrs map[string]attr.Value, refs destinationReferencePair) {
		destination := attrs["destination"].(types.Object).Attributes()
		group := idname.Ref{ID: types.StringValue(refs.groupID), Name: types.StringValue(refs.groupName)}
		destination[field] = destinationWithRefs(t, field, group).Attributes()[field]
		if exposedGroup {
			destination["custom_category"] = types.SetNull(idname.RefObjectType)
		}
		attrs["destination"] = types.ObjectValueMust(IfwDestAttrTypes, destination)
	}
	attrs := rule.Attributes()
	attrs["id"] = types.StringValue("rule-123")
	addMappedGroup(attrs, ruleDestinationRefs)
	exceptions := attrs["exceptions"].(types.Set)
	exception := exceptions.Elements()[0].(types.Object).Attributes()
	addMappedGroup(exception, exceptionDestinationRefs)
	attrs["exceptions"] = types.SetValueMust(IfwExceptionObjectType, []attr.Value{
		types.ObjectValueMust(IfwExceptionObjectType.AttrTypes, exception),
	})
	return types.ObjectValueMust(InternetFirewallRuleRuleAttrTypes, attrs)
}

func destinationMutationFields(
	t *testing.T, req *http.Request, variable string,
) (destination, exception map[string]json.RawMessage) {
	t.Helper()
	var body struct {
		Variables map[string]json.RawMessage `json:"variables"`
	}
	var input struct {
		Rule struct {
			Destination map[string]json.RawMessage `json:"destination"`
			Exceptions  []struct {
				Destination map[string]json.RawMessage `json:"destination"`
			} `json:"exceptions"`
		} `json:"rule"`
	}
	require.NoError(t, json.NewDecoder(req.Body).Decode(&body))
	require.NoError(t, json.Unmarshal(body.Variables[variable], &input))
	rule := input.Rule
	require.Len(t, rule.Exceptions, 1)
	return rule.Destination, rule.Exceptions[0].Destination
}

type destinationGroupTestTransport func(*http.Request) (*http.Response, error)

func (f destinationGroupTestTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func newDestinationGroupTestClient(t *testing.T, respond func(*http.Request) string) *sdkClient {
	t.Helper()
	transport := destinationGroupTestTransport(func(req *http.Request) (*http.Response, error) {
		require.Equal(t, "account-123", req.Header.Get("x-account-id"))
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(respond(req)))}, nil
	})
	client, err := cato.New("https://cato.example/api", "test-token", "account-123", &http.Client{Transport: transport}, nil)
	require.NoError(t, err)
	return &sdkClient{resource: &InternetFwRuleResource{
		Client: &catoclient.Service{Catov2: catoclient.NewProviderSDKClient(client), AccountId: "account-123"},
	}}
}
