package wfrule

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	cato "github.com/catonetworks/cato-go-sdk"
	cato_models "github.com/catonetworks/cato-go-sdk/models"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/catonetworks/terraform-provider-cato/internal/provider/mocks"
	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/catoclient"
	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/idname"
	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/policy/categorygroup"
)

func TestPreviouslyMappedApplicationUpdateWire(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name                               string
		remove, assignedName, legacyGroups bool
	}{
		{name: "fall back to legacy categories"},
		{name: "remove mapped criteria", remove: true},
		{name: "fall back for an unnamed exception with an API name", assignedName: true},
		{name: "remove legacy criteria on an older account", remove: true, assignedName: true, legacyGroups: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			const account = "account-123"
			api := mocks.NewWanFirewallRuleClient(t)
			ctx := t.Context()
			r := &WanFwRuleResource{client: &catoclient.Service{AccountId: account}, apiClient: api}
			var mapping cato.GroupsCustomCategoryToGroupsMapping
			require.NoError(t, json.Unmarshal([]byte(`{"groups":{"customCategoryToGroupsMapping":{"items":[
				{"customCategoryId":"category-1","groupId":"group-1","groupAvailable":true}
			]}}}`), &mapping))
			api.EXPECT().GroupsCustomCategoryToGroupsMapping(mock.Anything, account, cato_models.PagingInput{Limit: 100}).
				Return(&mapping, nil).Once()
			name := ""
			if tc.assignedName {
				name = "API-assigned name"
			}
			applied := &categorygroup.RuleGroups{
				Application: []*cato_models.GroupRef{{ID: "group-1"}},
				Exceptions:  map[string][]*cato_models.GroupRef{name: {{ID: "group-2"}}},
			}
			if tc.legacyGroups {
				applied = nil
			}
			api.EXPECT().PolicyWanFirewallApplicationGroups(mock.Anything, account, "rule-123").Return(applied, nil).Once()

			plan := Rule{Rule: applicationUpdateWireRule(t, false, tc.remove, "")}
			prior := applicationUpdateWireRule(t, true, false, name)
			var diags diag.Diagnostics
			input, selected, groupsUnsupported := r.prepareMutation(ctx, plan, prior, &diags)
			require.Empty(t, diags)
			require.Nil(t, selected)
			require.Equal(t, tc.legacyGroups, groupsUnsupported)
			if tc.legacyGroups {
				require.Nil(t, r.readAppliedApplicationGroups(ctx, "rule-123", plan.Rule, prior, selected, groupsUnsupported, &diags))
				require.Empty(t, diags)
			}
			input.Update.ID = "rule-123"
			transport := applicationWireTransport(func(req *http.Request) (*http.Response, error) {
				assertApplicationUpdateWire(t, req, tc.remove, tc.legacyGroups)
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"data":{}}`))}, nil
			})
			client, err := cato.New("https://cato.example/api", "test-token", account, &http.Client{Transport: transport}, nil)
			require.NoError(t, err)
			sdk := &sdkClient{resource: &WanFwRuleResource{
				client: &catoclient.Service{Catov2: catoclient.NewProviderSDKClient(client), AccountId: account},
			}}
			_, err = sdk.PolicyWanFirewallUpdateRule(ctx, input.Update, account)
			require.NoError(t, err)
		})
	}
}

func applicationUpdateWireRule(t *testing.T, prior, remove bool, name string) types.Object {
	t.Helper()
	ref := func(id string) types.Set {
		refs, diags := types.SetValueFrom(t.Context(), idname.RefObjectType, []idname.Ref{{ID: types.StringValue(id)}})
		require.Empty(t, diags)
		return refs
	}
	application := func(category, group string) types.Object {
		attrs := make(map[string]attr.Value)
		if !remove {
			attrs["custom_category"] = ref(category)
		}
		if prior {
			attrs["mapped_groups"] = ref(group)
		}
		return referenceTestObject(t, wanApplicationWithGroupsAttrTypes, attrs)
	}
	exceptionAttrs := map[string]attr.Value{
		"application": application("category-2", "group-2"),
	}
	if name != "" {
		exceptionAttrs["name"] = types.StringValue(name)
	}
	exception := referenceTestObject(t, wanExceptionWithGroupsAttrTypes, exceptionAttrs)
	return referenceTestObject(t, wanRuleWithGroupsAttrTypes, map[string]attr.Value{
		"id":          types.StringValue("rule-123"),
		"name":        types.StringValue("test-rule"),
		"application": application("category-1", "group-1"),
		"exceptions":  types.SetValueMust(exception.Type(t.Context()), []attr.Value{exception}),
	})
}

func assertApplicationUpdateWire(t *testing.T, req *http.Request, remove, legacyGroups bool) {
	t.Helper()
	type applicationFields map[string]json.RawMessage
	var body struct {
		Variables map[string]json.RawMessage
	}
	var input struct {
		Rule struct {
			Application applicationFields
			Exceptions  []struct{ Application applicationFields }
		}
	}
	require.NoError(t, json.NewDecoder(req.Body).Decode(&body))
	require.NoError(t, json.Unmarshal(body.Variables["wanFirewallUpdateRuleInput"], &input))
	rule := input.Rule
	require.Len(t, rule.Exceptions, 1)
	exception := rule.Exceptions[0].Application
	if legacyGroups {
		require.NotContains(t, rule.Application, "group")
		require.NotContains(t, exception, "group")
		require.JSONEq(t, "[]", string(rule.Application["customCategory"]))
		require.JSONEq(t, "[]", string(exception["customCategory"]))
		return
	}
	require.JSONEq(t, "[]", string(rule.Application["group"]))
	require.JSONEq(t, "[]", string(exception["group"]))
	if remove {
		require.NotContains(t, rule.Application, "customCategory")
		require.JSONEq(t, "[]", string(exception["customCategory"]))
	} else {
		require.JSONEq(t, `[{"by":"ID","input":"category-1"}]`, string(rule.Application["customCategory"]))
		require.JSONEq(t, `[{"by":"ID","input":"category-2"}]`, string(exception["customCategory"]))
	}
}

type applicationWireTransport func(*http.Request) (*http.Response, error)

func (f applicationWireTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}
