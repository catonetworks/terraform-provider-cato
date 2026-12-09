package parulebulk

import (
	"context"
	"encoding/json"
	"testing"

	clientv2 "github.com/Yamashou/gqlgenc/clientv2"
	sdk "github.com/catonetworks/cato-go-sdk"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/require"

	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/catoclient"
)

type driftReadClient struct {
	ResourceClient
	result *sdk.PolicyReadPrivateAccessPolicy
}

func (c driftReadClient) PolicyReadPrivateAccessPolicy(
	context.Context, string, ...clientv2.RequestInterceptor,
) (*sdk.PolicyReadPrivateAccessPolicy, error) {
	return c.result, nil
}

func TestReadRetainsStateOnRuleMembershipDrift(t *testing.T) {
	for _, rules := range []string{
		"[]",
		"[{\"rule\":{\"id\":\"1\",\"name\":\"expected\"}},{\"rule\":{\"id\":\"2\",\"name\":\"extra\"}}]",
		"[{\"rule\":{\"id\":\"2\",\"name\":\"renamed\"}}]",
	} {
		t.Run(rules, func(t *testing.T) {
			var result sdk.PolicyReadPrivateAccessPolicy
			require.NoError(t, json.Unmarshal([]byte(
				"{\"policy\":{\"privateAccess\":{\"policy\":{\"rules\":"+rules+"}}}}",
			), &result))
			r := &privAccessRuleBulkResource{
				client:    &catoclient.Service{AccountId: "test"},
				apiClient: driftReadClient{result: &result},
			}
			ctx := context.Background()
			var schemaResp resource.SchemaResponse
			r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
			state := tfsdk.State{Schema: schemaResp.Schema}
			model := PrivateAccessRuleBulkModel{
				ID:      types.StringValue("0"),
				Publish: types.Int64Value(0),
				RuleData: types.MapValueMust(types.ObjectType{AttrTypes: PrivateAccessBulkRuleTypes}, map[string]attr.Value{
					"expected": types.ObjectValueMust(PrivateAccessBulkRuleTypes, map[string]attr.Value{
						"id": types.StringValue("1"), "name": types.StringValue("expected"), "index": types.Int64Value(1),
					}),
				}),
			}
			require.False(t, state.Set(ctx, &model).HasError())
			resp := resource.ReadResponse{State: state}
			r.Read(ctx, resource.ReadRequest{State: state}, &resp)
			require.True(t, resp.Diagnostics.HasError())
			require.True(t, state.Raw.Equal(resp.State.Raw))
		})
	}
}
