package ifpolicy

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	cato "github.com/catonetworks/cato-go-sdk"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/catoclient"
)

func TestUpdateLeavesExistingDraftUnpublished(t *testing.T) {
	t.Parallel()

	requests := make(chan string, 8)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var request struct {
			OperationName string         `json:"operationName"`
			Variables     map[string]any `json:"variables"`
		}
		if err := json.NewDecoder(req.Body).Decode(&request); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		requests <- request.OperationName
		assert.Equal(t, "123", request.Variables["accountId"])
		w.Header().Set("Content-Type", "application/json")
		switch request.OperationName {
		case "policyInternetFirewallUpdatePolicy":
			assert.Equal(t, map[string]any{"state": "ENABLED"}, request.Variables["internetFirewallPolicyUpdateInput"])
			assert.Nil(t, request.Variables["internetFirewallPolicyMutationInput"])
			_, err := io.WriteString(w, `{"data":{"policy":{"internetFirewall":{"updatePolicy":{"status":"SUCCESS"}}}}}`)
			assert.NoError(t, err)
		case "internetFirewallPolicy":
			_, err := io.WriteString(w, `{"data":{"policy":{"internetFirewall":{"policy":{"enabled":true,"revision":{"id":"existing-draft-id","name":"Pending rule edits"}}}}}}`)
			assert.NoError(t, err)
		default:
			_, err := io.WriteString(w, `{"errors":[{"message":"unexpected operation"}]}`)
			assert.NoError(t, err)
		}
	}))
	defer server.Close()

	ctx := t.Context()
	sdk, err := cato.New(server.URL, "test-token", "sdk-default-account", &http.Client{Timeout: 5 * time.Second}, nil)
	require.NoError(t, err)
	r := &internetFirewallPolicyResource{client: &catoclient.Service{Catov2: catoclient.NewProviderSDKClient(sdk), AccountId: "123"}}
	var schemaResp resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
	plan := tfsdk.Plan{Schema: schemaResp.Schema}
	require.Empty(t, plan.Set(ctx, InternetFirewallPolicyModel{Enabled: types.BoolValue(true)}))

	resp := resource.UpdateResponse{State: tfsdk.State{Schema: schemaResp.Schema}}
	r.Update(ctx, resource.UpdateRequest{Plan: plan}, &resp)
	close(requests)
	var operations []string
	for operation := range requests {
		operations = append(operations, operation)
	}
	require.Equal(t, []string{"policyInternetFirewallUpdatePolicy", "internetFirewallPolicy"}, operations)
	require.Empty(t, resp.Diagnostics)

	var result InternetFirewallPolicyModel
	require.Empty(t, resp.State.Get(ctx, &result))
	require.Equal(t, types.BoolValue(true), result.Enabled)
	require.Equal(t, types.StringValue("existing-draft-id"), result.RevisionID)
}

func TestImportStateRequiresFixedID(t *testing.T) {
	t.Parallel()
	r := &internetFirewallPolicyResource{}
	ctx := t.Context()
	var schemaResp resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
	initial := tfsdk.State{Schema: schemaResp.Schema}
	require.Empty(t, initial.Set(ctx, InternetFirewallPolicyModel{}))

	for _, invalidID := range []string{"", "wrong-policy"} {
		resp := resource.ImportStateResponse{State: initial}
		r.ImportState(ctx, resource.ImportStateRequest{ID: invalidID}, &resp)
		require.True(t, resp.Diagnostics.HasError(), "import ID %q must be rejected", invalidID)
		require.Equal(t, "Invalid import ID", resp.Diagnostics.Errors()[0].Summary())
		require.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "internet_firewall")
		require.Equal(t, initial.Raw, resp.State.Raw)
	}

	resp := resource.ImportStateResponse{State: initial}
	r.ImportState(ctx, resource.ImportStateRequest{ID: "internet_firewall"}, &resp)
	require.Empty(t, resp.Diagnostics)
	var imported InternetFirewallPolicyModel
	require.Empty(t, resp.State.Get(ctx, &imported))
	require.Equal(t, types.StringValue("internet_firewall"), imported.ID)
}
