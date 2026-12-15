package wnwrule

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	cato "github.com/catonetworks/cato-go-sdk"
	cato_models "github.com/catonetworks/cato-go-sdk/models"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/require"

	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/catoclient"
	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/idname"
	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/policy/categorygroup"
	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/policyrule"
)

const (
	genericRuleError = `{"errorCode":"failedValidatingRule","errorMessage":"Something went wrong, couldn't validate rule"}`
	groupRuleError   = `{"errorCode":"failedValidatingRule","errorMessage":"exceptions[0].application.group: Application group list should be empty"}`
)

func TestWanNetworkCategoryRetryWire(t *testing.T) {
	t.Parallel()
	for _, operation := range []string{"addRule", "updateRule"} {
		for _, tc := range []struct {
			name, apiError string
			retry, mixed   bool
		}{
			{"group rejection", groupRuleError, true, false},
			{"group rejection with mixed prior state", groupRuleError, true, true},
			{"generic validation", genericRuleError, false, false},
			{"group rejection with unrelated validation error", groupRuleError + `,` + genericRuleError, false, false},
		} {
			if tc.mixed && operation == "addRule" {
				continue
			}
			t.Run(operation+"/"+tc.name, func(t *testing.T) {
				t.Parallel()
				testWanNetworkCategoryRetryWire(t, operation, tc.apiError, tc.retry, tc.mixed)
			})
		}
	}
}

func testWanNetworkCategoryRetryWire(t *testing.T, operation, apiError string, wantRetry, mixed bool) {
	t.Helper()
	const account = "account-123"
	plan := wanNetworkCategoryRetryRule(t, false, false)
	prior := wanNetworkCategoryRetryRule(t, true, mixed).Rule
	var mapping categorygroup.Mapping
	require.NoError(t, json.Unmarshal([]byte(`[{"customCategoryId":"category-1","groupId":"group-1","groupAvailable":true}]`), &mapping))
	mutations, reads := 0, 0
	transport := wanNetworkCategoryWireTransport(func(req *http.Request) (*http.Response, error) {
		require.Equal(t, account, req.Header.Get("x-account-id"))
		var body struct {
			OperationName string
			Variables     map[string]json.RawMessage
		}
		require.NoError(t, json.NewDecoder(req.Body).Decode(&body))
		if body.OperationName == "wanNetworkPolicy" {
			reads++
			require.True(t, wantRetry && operation == "updateRule" && mutations == 1)
			groupsB := `[]`
			if mixed {
				groupsB = `[{"id":"group-1"}]`
			}
			return wanNetworkCategoryWireResponse(`{"data":{"policy":{"wanNetwork":{"policy":{"rules":[{"rule":{
				"id":"rule-123","exceptions":[{"name":"API B","application":{"group":` + groupsB + `}},{"name":"API A","application":{"group":[{"id":"group-1"}]}}]
			}}]}}}}}`)
		}
		mutations++
		assertWanNetworkCategoryMutation(t, body.OperationName, body.Variables, operation, mutations == 1, mixed)
		if mutations == 1 {
			return wanNetworkCategoryWireResponse(`{"data":{"policy":{"wanNetwork":{"` + operation + `":{"status":"FAILURE","errors":[` + apiError + `]}}}}}`)
		}
		require.True(t, wantRetry, "unexpected second mutation")
		return wanNetworkCategoryWireResponse(`{"data":{"policy":{"wanNetwork":{"` + operation + `":{"status":"SUCCESS"}}}}}`)
	})
	client, err := cato.New("https://cato.example/api", "test-token", account, &http.Client{Transport: transport}, nil)
	require.NoError(t, err)
	r := &wanNetworkRuleResource{client: &catoclient.Service{Catov2: catoclient.NewProviderSDKClient(client), AccountId: account}}
	input, diags := hydrateWanNetworkRuleAPI(t.Context(), plan, prior, mapping)
	require.Empty(t, diags)
	var status *cato_models.PolicyMutationStatus
	var retried bool
	if operation == "addRule" {
		result, _, retry, err := r.addRule(t.Context(), plan, input.create, mapping, &diags)
		require.NoError(t, err)
		status, retried = result.GetPolicy().GetWanNetwork().GetAddRule().GetStatus(), retry
	} else {
		input.update.ID = "rule-123"
		result, _, retry, err := r.updateRule(t.Context(), plan, prior, input.update, mapping, &diags)
		require.NoError(t, err)
		status, retried = result.GetPolicy().GetWanNetwork().GetUpdateRule().GetStatus(), retry
	}
	require.Empty(t, diags)
	require.Equal(t, wantRetry, retried)
	require.NotNil(t, status)
	if !wantRetry {
		require.Equal(t, cato_models.PolicyMutationStatusFailure, *status)
		require.Equal(t, 1, mutations)
		require.Zero(t, reads)
		return
	}
	require.Equal(t, cato_models.PolicyMutationStatusSuccess, *status)
	require.Equal(t, 2, mutations)
	if operation == "updateRule" {
		require.Equal(t, 1, reads)
	}
}

func wanNetworkCategoryRetryRule(t *testing.T, prior, mixed bool) Rule {
	t.Helper()
	references := func(id string) types.Set {
		set, diags := types.SetValueFrom(t.Context(), idname.RefObjectType, []idname.Ref{{ID: types.StringValue(id)}})
		require.Empty(t, diags)
		return set
	}
	var exceptions []attr.Value
	for _, fixture := range []struct{ ip, name string }{{"192.0.2.2", "API B"}, {"192.0.2.1", "API A"}} {
		name := types.StringUnknown()
		app := map[string]attr.Value{"custom_category": references("category-1")}
		if prior {
			name = types.StringValue(fixture.name)
			if mixed && fixture.name == "API A" {
				app = map[string]attr.Value{"group": references("group-1")}
			} else {
				app["mapped_groups"] = references("group-1")
			}
		}
		exceptions = append(exceptions, referenceTestObject(t, WanNetworkExceptionAttrTypes, map[string]attr.Value{
			"name": name,
			"source": referenceTestObject(t, WanNetworkSourceAttrTypes, map[string]attr.Value{
				"ip": types.ListValueMust(types.StringType, []attr.Value{types.StringValue(fixture.ip)}),
			}),
			"application": referenceTestObject(t, WanNetworkExceptionApplicationAttrTypes, app),
		}))
	}
	return Rule{
		At: referenceTestObject(t, policyrule.PositionAttrTypes, map[string]attr.Value{"position": types.StringValue("LAST_IN_POLICY")}),
		Rule: referenceTestObject(t, WanNetworkRuleRuleAttrTypes, map[string]attr.Value{
			"id": types.StringValue("rule-123"), "name": types.StringValue("test-rule"),
			"exceptions": types.SetValueMust(WanNetworkExceptionObjectType, exceptions),
		}),
	}
}

func assertWanNetworkCategoryMutation(t *testing.T, operationName string, variables map[string]json.RawMessage, operation string, first, mixed bool) {
	t.Helper()
	operationSuffix := "AddRule"
	if operation == "updateRule" {
		operationSuffix = "UpdateRule"
	}
	require.Equal(t, "policyWanNetwork"+operationSuffix, operationName)
	var input struct {
		ID   string
		Rule struct {
			Exceptions []struct {
				Source      struct{ IP []string }
				Application map[string]json.RawMessage
			}
		}
	}
	require.NoError(t, json.Unmarshal(variables["wanNetwork"+operationSuffix+"Input"], &input))
	if operation == "updateRule" {
		require.Equal(t, "rule-123", input.ID)
	}
	require.Len(t, input.Rule.Exceptions, 2)
	for _, exception := range input.Rule.Exceptions {
		require.Len(t, exception.Source.IP, 1)
		if first {
			require.JSONEq(t, `[{"by":"ID","input":"group-1"}]`, string(exception.Application["group"]))
			require.NotContains(t, exception.Application, "customCategory")
			continue
		}
		require.JSONEq(t, `[{"by":"ID","input":"category-1"}]`, string(exception.Application["customCategory"]))
		if operation == "updateRule" && (mixed || exception.Source.IP[0] == "192.0.2.1") {
			require.JSONEq(t, `[]`, string(exception.Application["group"]))
		} else {
			require.NotContains(t, exception.Application, "group")
		}
	}
}

func TestWanNetworkAssignedExceptionNamesWire(t *testing.T) {
	t.Parallel()
	const account = "account-123"
	transport := wanNetworkCategoryWireTransport(func(req *http.Request) (*http.Response, error) {
		require.Equal(t, account, req.Header.Get("x-account-id"))
		var body struct {
			OperationName string
			Variables     map[string]json.RawMessage
		}
		require.NoError(t, json.NewDecoder(req.Body).Decode(&body))
		switch body.OperationName {
		case "groupsCustomCategoryToGroupsMapping":
			return wanNetworkCategoryWireResponse(`{"data":{"groups":{"customCategoryToGroupsMapping":{"items":[
				{"customCategoryId":"category-1","customCategoryName":"Training","groupId":"group-1","groupAvailable":true},
				{"customCategoryId":"category-2","customCategoryName":"Research","groupId":"group-1","groupAvailable":true}
			]}}}}`)
		case "policyWanNetworkAddRule":
			assertWanNetworkCategoryMutation(t, body.OperationName, body.Variables, "addRule", true, false)
			return wanNetworkCategoryWireResponse(`{"data":{"policy":{"wanNetwork":{"addRule":{"status":"SUCCESS","rule":{"rule":{"id":"rule-123"}}}}}}}`)
		case "policyWanNetworkPublishPolicyRevision":
			return wanNetworkCategoryWireResponse(`{"data":{"policy":{"wanNetwork":{"publishPolicyRevision":{"status":"SUCCESS"}}}}}`)
		case "wanNetworkPolicy":
			return wanNetworkCategoryWireResponse(`{"data":{"policy":{"wanNetwork":{"policy":{"rules":[{"rule":{
				"id":"rule-123","name":"test-rule","exceptions":[
					{"name":"API A","source":{"ip":["192.0.2.1"]},"application":{"group":[{"id":"group-1","name":"Advanced Training"}]}},
					{"name":"API B","source":{"ip":["192.0.2.2"]},"application":{"group":[{"id":"group-1","name":"Advanced Training"}]}}
				]
			}}]}}}}}`)
		default:
			t.Fatalf("unexpected operation %q", body.OperationName)
			return nil, nil
		}
	})
	client, err := cato.New("https://cato.example/api", "test-token", account, &http.Client{Transport: transport}, nil)
	require.NoError(t, err)
	r := &wanNetworkRuleResource{client: &catoclient.Service{Catov2: catoclient.NewProviderSDKClient(client), AccountId: account}}
	var schemaResp resource.SchemaResponse
	r.Schema(t.Context(), resource.SchemaRequest{}, &schemaResp)
	plan := tfsdk.Plan{Schema: schemaResp.Schema}
	require.Empty(t, plan.Set(t.Context(), wanNetworkAssignedNamesPlan(t)))
	response := resource.CreateResponse{State: tfsdk.State{Schema: schemaResp.Schema}}
	r.Create(t.Context(), resource.CreateRequest{Plan: plan}, &response)
	require.Empty(t, response.Diagnostics)
	assertWanNetworkAssignedNamesState(t, response.State)

	read := resource.ReadResponse{State: response.State}
	r.Read(t.Context(), resource.ReadRequest{State: response.State}, &read)
	require.Empty(t, read.Diagnostics)
	assertWanNetworkAssignedNamesState(t, read.State)
}

func wanNetworkAssignedNamesPlan(t *testing.T) Rule {
	t.Helper()
	plan := wanNetworkCategoryRetryRule(t, false, false)
	rule := plan.Rule.Attributes()
	exceptions := rule["exceptions"].(types.Set).Elements()
	// The exceptions share a group on the wire, so only their selectors
	// distinguish which configured category belongs to each assigned name.
	first := exceptions[0].(types.Object)
	attrs := first.Attributes()
	category, diags := types.SetValueFrom(t.Context(), idname.RefObjectType, []idname.Ref{{ID: types.StringValue("category-2")}})
	require.Empty(t, diags)
	attrs["application"] = referenceTestObject(t, WanNetworkExceptionApplicationAttrTypes, map[string]attr.Value{"custom_category": category})
	exceptions[0] = types.ObjectValueMust(WanNetworkExceptionAttrTypes, attrs)
	rule["exceptions"] = types.SetValueMust(WanNetworkExceptionObjectType, exceptions)
	plan.Rule = types.ObjectValueMust(WanNetworkRuleRuleAttrTypes, rule)
	return plan
}

func assertWanNetworkAssignedNamesState(t *testing.T, state tfsdk.State) {
	t.Helper()
	var actual Rule
	require.Empty(t, state.Get(t.Context(), &actual))
	exceptions := actual.Rule.Attributes()["exceptions"].(types.Set)
	require.Len(t, exceptions.Elements(), 2)
	var names []string
	expected := map[string]idname.Ref{
		"API A": {ID: types.StringValue("category-1"), Name: types.StringValue("Training")},
		"API B": {ID: types.StringValue("category-2"), Name: types.StringValue("Research")},
	}
	for _, element := range exceptions.Elements() {
		exception := element.(types.Object)
		name := exception.Attributes()["name"].(types.String).ValueString()
		names = append(names, name)
		app := categorygroup.Application(exception).Attributes()
		var categories []idname.Ref
		require.Empty(t, app["custom_category"].(types.Set).ElementsAs(t.Context(), &categories, false))
		require.Equal(t, []idname.Ref{expected[name]}, categories)
		require.Empty(t, app["group"].(types.Set).Elements())
		assertMappedApplicationGroups(t, app, true, "group-1", "Advanced Training")
	}
	require.ElementsMatch(t, []string{"API A", "API B"}, names)
}

type wanNetworkCategoryWireTransport func(*http.Request) (*http.Response, error)

func (f wanNetworkCategoryWireTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func wanNetworkCategoryWireResponse(body string) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
}
