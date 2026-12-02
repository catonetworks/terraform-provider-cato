package wfpolicy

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
		case "policyWanFirewallUpdatePolicy":
			assert.Equal(t, map[string]any{"state": "ENABLED"}, request.Variables["wanFirewallPolicyUpdateInput"])
			assert.Nil(t, request.Variables["wanFirewallPolicyMutationInput"])
			_, err := io.WriteString(w, `{"data":{"policy":{"wanFirewall":{"updatePolicy":{"status":"SUCCESS"}}}}}`)
			assert.NoError(t, err)
		case "wanFirewallPolicy":
			_, err := io.WriteString(w, `{"data":{"policy":{"wanFirewall":{"policy":{"enabled":true,"revision":{"id":"existing-draft-id","name":"Pending rule edits"}}}}}}`)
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
	r := &wanFirewallPolicyResource{client: &catoclient.Service{Catov2: catoclient.NewProviderSDKClient(sdk), AccountId: "123"}}
	var schemaResp resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
	plan := tfsdk.Plan{Schema: schemaResp.Schema}
	require.Empty(t, plan.Set(ctx, WanFirewallPolicyModel{Enabled: types.BoolValue(true)}))

	resp := resource.UpdateResponse{State: tfsdk.State{Schema: schemaResp.Schema}}
	r.Update(ctx, resource.UpdateRequest{Plan: plan}, &resp)
	close(requests)
	var operations []string
	for operation := range requests {
		operations = append(operations, operation)
	}
	require.Equal(t, []string{"policyWanFirewallUpdatePolicy", "wanFirewallPolicy"}, operations)
	require.Empty(t, resp.Diagnostics)

	var result WanFirewallPolicyModel
	require.Empty(t, resp.State.Get(ctx, &result))
	require.Equal(t, types.BoolValue(true), result.Enabled)
	require.Equal(t, types.StringValue("existing-draft-id"), result.RevisionID)
}
