package tlsrule

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	cato "github.com/catonetworks/cato-go-sdk"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/require"

	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/catoclient"
	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/idname"
)

func TestLegacyCategoryClearWire(t *testing.T) {
	t.Parallel()
	t.Run("clear on legacy schema", func(t *testing.T) { testLegacyCategoryClearWire(t, false, false) })
	t.Run("keep the remaining legacy category", func(t *testing.T) { testLegacyCategoryClearWire(t, false, true) })
	t.Run("clear with no applied groups", func(t *testing.T) { testLegacyCategoryClearWire(t, true, false) })
}

func testLegacyCategoryClearWire(t *testing.T, supportsGroups, keepCategory bool) {
	t.Helper()
	const account = "account-123"
	ctx := t.Context()
	var probes int
	transport := applicationWireTransport(func(req *http.Request) (*http.Response, error) {
		var body struct {
			OperationName string
			Variables     map[string]json.RawMessage
		}
		require.NoError(t, json.NewDecoder(req.Body).Decode(&body))
		status := http.StatusOK
		var payload string
		switch body.OperationName {
		case "groupsCustomCategoryToGroupsMapping":
			payload = `{"data":{"groups":{"customCategoryToGroupsMapping":{"items":[
				{"customCategoryId":"category-1","groupId":"group-1","groupAvailable":true}
			]}}}}`
		case "tlsinspectpolicy":
			probes++
			require.Equal(t, 1, probes)
			if supportsGroups {
				payload = `{"data":{"policy":{"tlsInspect":{"policy":{"rules":[{"rule":{"id":"rule-123","application":{"group":[]}}}]}}}}}`
			} else {
				status = http.StatusBadRequest
				payload = `{"errors":[{"message":"Cannot query field \"group\" on type \"TlsInspectApplication\"."}]}`
			}
		default:
			var input struct {
				Rule struct {
					Application map[string]json.RawMessage
				}
			}
			require.NoError(t, json.Unmarshal(body.Variables["tlsInspectUpdateRuleInput"], &input))
			want := "[]"
			if keepCategory {
				want = `[{"by":"ID","input":"category-1"}]`
			}
			require.JSONEq(t, want, string(input.Rule.Application["customCategory"]))
			require.NotContains(t, input.Rule.Application, "group")
			payload = `{"data":{}}`
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(payload))}, nil
	})
	client, err := cato.New("https://cato.example/api", "test-token", account, &http.Client{Transport: transport}, nil)
	require.NoError(t, err)
	r := &tlsInspectionRuleResource{
		client: &catoclient.Service{Catov2: catoclient.NewProviderSDKClient(client), AccountId: account},
	}
	refs := []idname.Ref{{ID: types.StringValue("category-1")}}
	if keepCategory {
		refs = append(refs, idname.Ref{ID: types.StringValue("category-2")})
	}
	categories, diags := types.SetValueFrom(ctx, idname.RefObjectType, refs)
	require.Empty(t, diags)
	prior := referenceTestObject(t, TLSInspectionRuleRuleAttrTypes, map[string]attr.Value{
		"id": types.StringValue("rule-123"),
		"application": referenceTestObject(t, TLSApplicationAttrTypes, map[string]attr.Value{
			"custom_category": categories,
		}),
	})
	plannedValues := map[string]attr.Value{
		"id": types.StringValue("rule-123"),
	}
	if keepCategory {
		remaining, refDiags := types.SetValueFrom(ctx, idname.RefObjectType, refs[:1])
		require.Empty(t, refDiags)
		plannedValues["application"] = referenceTestObject(t, TLSApplicationAttrTypes, map[string]attr.Value{"custom_category": remaining})
	}
	plan := InspectionRule{Rule: referenceTestObject(t, TLSInspectionRuleRuleAttrTypes, plannedValues)}
	var updateDiags diag.Diagnostics
	input, mapping := r.prepareMutation(ctx, plan, prior, &updateDiags)
	require.Empty(t, updateDiags)
	require.Equal(t, supportsGroups, mapping != nil)
	input.update.ID = "rule-123"
	_, err = r.resourceAPI().PolicyTLSInspectUpdateRule(ctx, input.update, account)
	require.NoError(t, err)
	require.Equal(t, 1, probes)
}

type applicationWireTransport func(*http.Request) (*http.Response, error)

func (f applicationWireTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}
