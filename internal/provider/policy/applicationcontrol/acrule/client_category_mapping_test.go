package acrule

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	cato "github.com/catonetworks/cato-go-sdk"
	cato_models "github.com/catonetworks/cato-go-sdk/models"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/require"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"

	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/catoclient"
	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/idname"
)

func TestApplicationControlCategoryCreateWire(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, block, wireBlock  string
		ruleType                cato_models.ApplicationControlRuleType
		byName, legacy, missing bool
	}{
		{name: "APPLICATION maps by name", block: "application_rule", wireBlock: "applicationRule", ruleType: cato_models.ApplicationControlRuleTypeApplication, byName: true},
		{name: "DATA maps by ID", block: "data_rule", wireBlock: "dataRule", ruleType: cato_models.ApplicationControlRuleTypeData},
		{name: "FILE falls back on an older schema", block: "file_rule", wireBlock: "fileRule", ruleType: cato_models.ApplicationControlRuleTypeFile, legacy: true},
		{name: "FILE falls back when mapping is missing", block: "file_rule", wireBlock: "fileRule", ruleType: cato_models.ApplicationControlRuleTypeFile, missing: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			selector, wanted := "group", `{"by":"ID","input":"group-1"}`
			if tc.legacy || tc.missing {
				selector, wanted = "customCategory", `{"by":"ID","input":"category-1"}`
			}
			ref := idname.Ref{ID: types.StringValue("category-1")}
			if tc.byName {
				ref = idname.Ref{Name: types.StringValue("Category One")}
				wanted = `{"by":"NAME","input":"Group One"}`
			}
			var added bool
			server := newCategoryWireResource(t, func(body categoryWireRequest) (int, any) {
				if tc.legacy && selectsApplicationGroup(t, body.Query) {
					return legacyCategoryWireResponse()
				}
				switch body.OperationName {
				case "groupsCustomCategoryToGroupsMapping":
					return http.StatusOK, categoryWireMapping(tc.missing)
				case "policyApplicationControlAddRule":
					application := categoryWireInput(t, body, "applicationControlAddRuleInput", tc.wireBlock)
					require.Len(t, application, 2) // The matcher and the SDK's default applicationType.
					require.JSONEq(t, wanted, string(application[selector]))
					added = true
					return http.StatusOK, categoryWirePolicy("addRule", map[string]any{"status": "SUCCESS", "rule": map[string]any{
						"rule": map[string]string{"id": "rule-1"},
					}})
				case "applicationControlPolicy":
					var rules []any
					if added {
						rules = []any{categoryWireRule(tc.ruleType, tc.wireBlock, selector)}
					}
					return http.StatusOK, categoryWirePolicy("policy", map[string]any{"rules": rules})
				case "policyApplicationControlPublishPolicyRevision":
					return http.StatusOK, categoryWirePolicy("publishPolicyRevision", map[string]string{"status": "SUCCESS"})
				default:
					t.Fatalf("unexpected operation %q", body.OperationName)
					return 0, nil
				}
			})
			plan := categoryWirePlan(t, tc.ruleType, tc.block, "custom_category", ref)
			response := resource.CreateResponse{State: tfsdk.State{Schema: plan.Schema}}
			server.Create(ctx, resource.CreateRequest{Plan: plan}, &response)
			require.Empty(t, response.Diagnostics)
			require.True(t, added)
			var state ApplicationControlRule
			require.Empty(t, response.State.Get(ctx, &state))
			app := state.Rule.Attributes()[tc.block].(types.Object).Attributes()["application"].(types.Object)
			require.Len(t, app.Attributes()["custom_category"].(types.Set).Elements(), 1)
			require.Empty(t, app.Attributes()["group"].(types.Set).Elements())
			wantMappings := 0
			if selector == "group" {
				wantMappings = 1
			}
			require.Len(t, app.Attributes()["mapped_groups"].(types.Set).Elements(), wantMappings)
		})
	}
}

func TestApplicationControlCategoryUpdateWire(t *testing.T) {
	t.Parallel()
	for _, tc := range []categoryUpdateWireCase{
		{
			name: "mapped rule falls back when new category has no mapping", before: "group", after: "customCategory",
			want: `{"by":"ID","input":"category-2"}`, wantGroupClear: true,
		},
		{
			name: "a failed selector update cannot publish the draft", before: "group", after: "customCategory",
			want: `{"by":"ID","input":"category-2"}`, wantGroupClear: true, rejectUpdate: true,
		},
		{
			name: "complete mapping retains configured name on update", before: "customCategory", after: "group",
			want: `{"by":"NAME","input":"Group One"}`, byName: true, wantCategoryClear: true,
		},
		{
			name: "switch to an explicitly configured advanced group", before: "customCategory", after: "group",
			want: `{"by":"ID","input":"group-1"}`, explicitGroup: true, wantCategoryClear: true,
		},
		{
			name: "older schema keeps the desired custom category", before: "customCategory", after: "customCategory",
			want: `{"by":"ID","input":"category-1"}`, legacy: true,
		},
		{
			name: "older schema explicitly clears the removed custom category", before: "customCategory", after: "applicationType",
			want: `["CLOUD_APPLICATION"]`, legacy: true, wantCategoryClear: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			testApplicationControlCategoryUpdateWire(t, tc)
		})
	}
}

type categoryUpdateWireCase struct {
	name, before, after, want                                        string
	legacy, byName, explicitGroup, wantGroupClear, wantCategoryClear bool
	rejectUpdate                                                     bool
}

func testApplicationControlCategoryUpdateWire(t *testing.T, tc categoryUpdateWireCase) {
	t.Helper()
	ctx := t.Context()
	const ruleType = cato_models.ApplicationControlRuleTypeData
	const block = "data_rule"
	priorPlan := categoryWirePlan(t, ruleType, block, "custom_category",
		idname.Ref{ID: types.StringValue("category-1"), Name: types.StringValue("Category One")})
	appPath := path.Root("rule").AtName(block).AtName("application")
	if tc.before == "group" {
		group, diags := types.SetValueFrom(ctx, idname.RefObjectType, []idname.Ref{{ID: types.StringValue("group-1")}})
		require.Empty(t, diags)
		require.Empty(t, priorPlan.SetAttribute(ctx, appPath.AtName("mapped_groups"), group))
	}
	require.Empty(t, priorPlan.SetAttribute(ctx, path.Root("rule").AtName("id"), types.StringValue("rule-1")))
	ref := idname.Ref{ID: types.StringValue("category-1")}
	if tc.wantGroupClear {
		ref.ID = types.StringValue("category-2")
	}
	if tc.byName {
		ref.Name = types.StringValue("Category One")
	}
	field := "custom_category"
	if tc.after == "applicationType" {
		field = ""
	}
	if tc.explicitGroup {
		field, ref.ID = "group", types.StringValue("group-1")
	}
	plan := categoryWirePlan(t, ruleType, block, field, ref)
	require.Empty(t, plan.SetAttribute(ctx, path.Root("rule").AtName("id"), types.StringValue("rule-1")))
	config := tfsdk.Config(plan)
	if tc.byName {
		configured := categoryWirePlan(t, ruleType, block, field, idname.Ref{Name: ref.Name})
		config.Raw = configured.Raw
	}
	var updated bool
	server := newCategoryWireResource(t, func(body categoryWireRequest) (int, any) {
		return applicationCategoryUpdateResponse(t, tc, body, &updated)
	})
	prior := tfsdk.State(priorPlan)
	response := resource.UpdateResponse{State: prior}
	server.Update(ctx, resource.UpdateRequest{Config: config, Plan: plan, State: prior}, &response)
	if tc.rejectUpdate {
		require.True(t, updated)
		require.True(t, response.Diagnostics.HasError())
		require.Equal(t, "API error updating rule", response.Diagnostics[0].Summary())
		return
	}
	require.Empty(t, response.Diagnostics)
	require.True(t, updated)
	var got types.Set
	require.Empty(t, response.State.GetAttribute(ctx, appPath.AtName("custom_category"), &got))
	if tc.after == "applicationType" || tc.explicitGroup {
		require.Empty(t, got.Elements())
	} else {
		require.Len(t, got.Elements(), 1)
	}
	if tc.explicitGroup {
		require.Empty(t, response.State.GetAttribute(ctx, appPath.AtName("group"), &got))
		require.Len(t, got.Elements(), 1)
	}
}

func applicationCategoryUpdateResponse(
	t *testing.T, tc categoryUpdateWireCase, body categoryWireRequest, updated *bool,
) (status int, payload any) {
	t.Helper()
	const ruleType = cato_models.ApplicationControlRuleTypeData
	const wireBlock = "dataRule"
	if tc.legacy && selectsApplicationGroup(t, body.Query) {
		return legacyCategoryWireResponse()
	}
	switch body.OperationName {
	case "groupsCustomCategoryToGroupsMapping":
		require.False(t, tc.explicitGroup, "a configured group should bypass category mapping")
		return http.StatusOK, categoryWireMapping(false)
	case "applicationControlPolicy":
		selector := tc.before
		if *updated {
			selector = tc.after
		}
		rule := categoryWireRule(ruleType, wireBlock, selector)
		if *updated && tc.wantGroupClear {
			wireRule := rule["rule"].(map[string]any)
			wireRule[wireBlock] = map[string]any{"action": "MONITOR", "severity": "MEDIUM", "application": map[string]any{
				"customCategory": map[string]string{"id": "category-2", "name": "Category Two"},
			}}
		}
		return http.StatusOK, categoryWirePolicy("policy", map[string]any{"rules": []any{rule}})
	case "policyApplicationControlMoveRule":
		return http.StatusOK, categoryWirePolicy("moveRule", map[string]string{"status": "SUCCESS"})
	case "policyApplicationControlUpdateRule":
		app := categoryWireInput(t, body, "applicationControlUpdateRuleInput", wireBlock)
		require.JSONEq(t, tc.want, string(app[tc.after]))
		assertCategoryWireClear(t, app, "group", tc.after, tc.wantGroupClear)
		assertCategoryWireClear(t, app, "customCategory", tc.after, tc.wantCategoryClear)
		*updated = true
		if tc.rejectUpdate {
			return http.StatusOK, categoryWirePolicy("updateRule", map[string]string{"status": "FAILURE"})
		}
		return http.StatusOK, categoryWirePolicy("updateRule", map[string]string{"status": "SUCCESS"})
	case "policyApplicationControlPublishPolicyRevision":
		require.False(t, tc.rejectUpdate, "a failed update must not publish the policy")
		return http.StatusOK, categoryWirePolicy("publishPolicyRevision", map[string]string{"status": "SUCCESS"})
	default:
		t.Fatalf("unexpected operation %q", body.OperationName)
		return 0, nil
	}
}

func assertCategoryWireClear(t *testing.T, app map[string]json.RawMessage, field, selected string, clearField bool) {
	t.Helper()
	if clearField {
		require.Equal(t, "null", string(app[field]))
	} else if field != selected {
		require.NotContains(t, app, field)
	}
}

func legacyCategoryWireResponse() (status int, payload any) {
	return http.StatusBadRequest, map[string]any{"errors": []any{map[string]string{
		"message": `Cannot query field "group" on type "ApplicationControlApplication".`,
	}}}
}

func TestApplicationControlRefreshPopulatesCategoryMigration(t *testing.T) {
	t.Parallel()
	for _, applied := range []string{"customCategory", "group"} {
		t.Run(applied, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			const block, wireBlock = "file_rule", "fileRule"
			legacySchema := applied == "customCategory"
			server := newCategoryWireResource(t, func(body categoryWireRequest) (int, any) {
				switch body.OperationName {
				case "groupsCustomCategoryToGroupsMapping":
					return http.StatusOK, categoryWireMapping(false)
				case "applicationControlPolicy":
					if legacySchema && selectsApplicationGroup(t, body.Query) {
						return legacyCategoryWireResponse()
					}
					rule := categoryWireRule(cato_models.ApplicationControlRuleTypeFile, wireBlock, applied)
					return http.StatusOK, categoryWirePolicy("policy", map[string]any{"rules": []any{rule}})
				default:
					t.Fatalf("unexpected operation %q", body.OperationName)
					return 0, nil
				}
			})
			plan := categoryWirePlan(t, cato_models.ApplicationControlRuleTypeFile, block, "custom_category",
				idname.Ref{ID: types.StringValue("category-1"), Name: types.StringValue("Category One")})
			rulePath := path.Root("rule")
			require.Empty(t, plan.SetAttribute(ctx, rulePath.AtName("id"), types.StringValue("rule-1")))
			state := tfsdk.State(plan)
			response := resource.ReadResponse{State: state}
			server.Read(ctx, resource.ReadRequest{State: state}, &response)
			require.Empty(t, response.Diagnostics)
			var app types.Object
			require.Empty(t, response.State.GetAttribute(ctx, rulePath.AtName(block).AtName("application"), &app))
			require.Len(t, app.Attributes()["custom_category"].(types.Set).Elements(), 1)
			require.Empty(t, app.Attributes()["group"].(types.Set).Elements())
			require.Len(t, app.Attributes()["mapped_groups"].(types.Set).Elements(), 1)
		})
	}
}

type categoryWireRequest struct {
	OperationName string
	Query         string
	Variables     map[string]json.RawMessage
}

type categoryWireTransport func(*http.Request) (*http.Response, error)

func (f categoryWireTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func newCategoryWireResource(t *testing.T, respond func(categoryWireRequest) (int, any)) *applicationControlRuleResource {
	t.Helper()
	transport := categoryWireTransport(func(req *http.Request) (*http.Response, error) {
		require.Equal(t, "account-123", req.Header.Get("x-account-id"))
		var body categoryWireRequest
		require.NoError(t, json.NewDecoder(req.Body).Decode(&body))
		status, payload := respond(body)
		data, err := json.Marshal(payload)
		require.NoError(t, err)
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(string(data)))}, nil
	})
	client, err := cato.New("https://cato.example/api", "test-token", "account-123", &http.Client{Transport: transport}, nil)
	require.NoError(t, err)
	return &applicationControlRuleResource{client: &catoclient.Service{
		Catov2: catoclient.NewProviderSDKClient(client), AccountId: "account-123",
	}}
}

func categoryWirePlan(t *testing.T, ruleType cato_models.ApplicationControlRuleType, block, field string, ref idname.Ref) tfsdk.Plan {
	t.Helper()
	model := newMinimalApplicationControlRulePlan(ruleType, block)
	rule := model.Rule.Attributes()
	typed := rule[block].(types.Object).Attributes()
	app := typed["application"].(types.Object).Attributes()
	if field != "" {
		refs, diags := types.SetValueFrom(t.Context(), idname.RefObjectType, []idname.Ref{ref})
		require.Empty(t, diags)
		app[field] = refs
		app["application_type"] = types.ListNull(types.StringType)
	}
	typed["application"] = types.ObjectValueMust(acApplicationAttrTypes, app)
	rule[block] = types.ObjectValueMust(applicationControlTypedRuleAttrTypes, typed)
	model.Rule = types.ObjectValueMust(ApplicationControlRuleRuleAttrTypes, rule)
	plan := tfsdk.Plan{Schema: getApplicationControlRuleSchema(t.Context(), t)}
	require.Empty(t, plan.Set(t.Context(), model))
	return plan
}

func categoryWireInput(t *testing.T, body categoryWireRequest, variable, typedBlock string) map[string]json.RawMessage {
	t.Helper()
	var input struct{ Rule map[string]json.RawMessage }
	require.NoError(t, json.Unmarshal(body.Variables[variable], &input))
	var typed struct{ Application map[string]json.RawMessage }
	require.NoError(t, json.Unmarshal(input.Rule[typedBlock], &typed))
	return typed.Application
}

func categoryWireMapping(missing bool) map[string]any {
	items := []any{}
	if !missing {
		items = append(items, map[string]any{
			"customCategoryId": "category-1", "customCategoryName": "Category One",
			"groupId": "group-1", "groupName": "Group One", "groupAvailable": true,
		})
	}
	return map[string]any{"data": map[string]any{"groups": map[string]any{
		"customCategoryToGroupsMapping": map[string]any{"items": items},
	}}}
}

func categoryWirePolicy(field string, value any) map[string]any {
	return map[string]any{"data": map[string]any{"policy": map[string]any{
		"applicationControl": map[string]any{field: value},
	}}}
}

func categoryWireRule(ruleType cato_models.ApplicationControlRuleType, typed, selector string) map[string]any {
	id, name := "category-1", "Category One"
	if selector == "group" {
		id, name = "group-1", "Group One"
	}
	var selection any = map[string]string{"id": id, "name": name}
	if selector == "applicationType" {
		selection = []string{"CLOUD_APPLICATION"}
	}
	return map[string]any{"rule": map[string]any{
		"id": "rule-1", "name": "test-rule", "enabled": true, "ruleType": ruleType,
		typed: map[string]any{"action": "MONITOR", "severity": "MEDIUM", "application": map[string]any{selector: selection}},
	}}
}

func selectsApplicationGroup(t *testing.T, query string) bool {
	t.Helper()
	doc, err := parser.ParseQuery(&ast.Source{Input: query})
	require.NoError(t, err)
	var visits func(ast.SelectionSet, bool) bool
	visits = func(selection ast.SelectionSet, application bool) bool {
		for _, selection := range selection {
			if field, ok := selection.(*ast.Field); ok {
				if application && field.Name == "group" || visits(field.SelectionSet, field.Name == "application") {
					return true
				}
			}
		}
		return false
	}
	return visits(doc.Operations[0].SelectionSet, false)
}
