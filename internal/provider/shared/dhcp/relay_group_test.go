package dhcp

import (
	"context"
	"testing"

	cato_models "github.com/catonetworks/cato-go-sdk/models"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/require"
)

func TestPrepareDHCPSettingsPreservesKnownRelayGroup(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	settings := mustSettingsObj(ctx, t, Settings{
		DhcpType: types.StringValue("DHCP_RELAY"), RelayGroupID: types.StringValue("relay-123"),
		RelayGroupName: types.StringNull(), IPRange: types.StringNull(), DhcpMicrosegmentation: types.BoolNull(),
	})
	var diags diag.Diagnostics
	// A known ID must be forwarded without any name lookup.
	input := PrepareDHCPSettings(ctx, nil, cato_models.SubnetTypeVlan, settings, &diags)
	require.False(t, diags.HasError(), "%v", diags)
	require.NotNil(t, input)
	require.Equal(t, "relay-123", *input.RelayGroupID)
}
