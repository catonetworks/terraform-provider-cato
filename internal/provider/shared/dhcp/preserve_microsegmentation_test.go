package dhcp

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
)

func mustSettingsObj(ctx context.Context, t *testing.T, s Settings) types.Object {
	t.Helper()
	obj, d := types.ObjectValueFrom(ctx, SettingsAttrTypes, s)
	if d.HasError() {
		t.Fatalf("building dhcp settings object: %+v", d)
	}
	return obj
}

// TestPreservePlannedMicrosegmentationDefaultBranch is the regression test for the
// "dhcp_microsegmentation: was cty.False, but now null" inconsistent-result-after-apply
// bug. An ACCOUNT_DEFAULT range reports no microsegmentation from the API (parsed = null),
// but a config may legally set false; that planned false must survive hydration.
func TestPreservePlannedMicrosegmentationDefaultBranch(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	tests := map[string]struct {
		parsedMicro  types.Bool
		plannedMicro types.Bool
		wantMicro    types.Bool
	}{
		"planned false over default null is preserved": {
			parsedMicro:  types.BoolNull(),
			plannedMicro: types.BoolValue(false),
			wantMicro:    types.BoolValue(false),
		},
		"planned null stays null": {
			parsedMicro:  types.BoolNull(),
			plannedMicro: types.BoolNull(),
			wantMicro:    types.BoolNull(),
		},
		"parsed non-null wins (API authoritative for DHCP_RANGE)": {
			parsedMicro:  types.BoolValue(true),
			plannedMicro: types.BoolValue(false),
			wantMicro:    types.BoolValue(true),
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			parsed := mustSettingsObj(ctx, t, Settings{
				DhcpType:              types.StringValue("ACCOUNT_DEFAULT"),
				IPRange:               types.StringNull(),
				RelayGroupID:          types.StringNull(),
				RelayGroupName:        types.StringNull(),
				DhcpMicrosegmentation: tt.parsedMicro,
			})
			planned := mustSettingsObj(ctx, t, Settings{
				DhcpType:              types.StringValue("ACCOUNT_DEFAULT"),
				IPRange:               types.StringNull(),
				RelayGroupID:          types.StringNull(),
				RelayGroupName:        types.StringNull(),
				DhcpMicrosegmentation: tt.plannedMicro,
			})

			var diags diag.Diagnostics
			got := PreservePlannedMicrosegmentation(ctx, parsed, planned, &diags)
			if diags.HasError() {
				t.Fatalf("unexpected diagnostics: %+v", diags)
			}

			var out Settings
			if d := got.As(ctx, &out, basetypes.ObjectAsOptions{}); d.HasError() {
				t.Fatalf("decoding result: %+v", d)
			}
			if !out.DhcpMicrosegmentation.Equal(tt.wantMicro) {
				t.Fatalf("dhcp_microsegmentation: want %s, got %s", tt.wantMicro, out.DhcpMicrosegmentation)
			}
		})
	}
}
