package laninterface

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestHydrateLanInterfaceAPITranslatedSubnet(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		translatedSubnet types.String
		wantNil          bool
		wantValue        string
	}{
		"null_omitted": {
			translatedSubnet: types.StringNull(),
			wantNil:          true,
		},
		"empty_omitted": {
			translatedSubnet: types.StringValue(""),
			wantNil:          true,
		},
		"value_set": {
			translatedSubnet: types.StringValue("172.16.30.0/24"),
			wantValue:        "172.16.30.0/24",
		},
	}

	for name, tt := range tests {
		tt := tt
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			plan := LanInterface{
				Name:             types.StringValue("lan-1"),
				DestType:         types.StringValue("LAN"),
				LocalIP:          types.StringValue("10.30.30.1"),
				Subnet:           types.StringValue("10.30.30.0/24"),
				TranslatedSubnet: tt.translatedSubnet,
				VrrpType:         types.StringNull(),
			}
			cfg := plan

			input := hydrateLanInterfaceAPI(context.Background(), cfg, plan)
			if input.Lan == nil {
				t.Fatal("expected LAN input")
			}
			assertTranslatedSubnetPointer(t, input.Lan.TranslatedSubnet, tt.wantNil, tt.wantValue)
		})
	}
}

func TestHydrateLanInterfaceAPIOmitTranslatedSubnetWhenNotInConfig(t *testing.T) {
	t.Parallel()

	plan := LanInterface{
		Name:             types.StringValue("lan-1"),
		DestType:         types.StringValue("LAN"),
		LocalIP:          types.StringValue("10.12.62.1"),
		Subnet:           types.StringValue("10.12.62.0/24"),
		TranslatedSubnet: types.StringValue("10.12.62.0/24"),
		VrrpType:         types.StringNull(),
	}
	cfg := plan
	cfg.TranslatedSubnet = types.StringNull()

	input := hydrateLanInterfaceAPI(context.Background(), cfg, plan)
	if input.Lan == nil {
		t.Fatal("expected LAN input")
	}
	assertTranslatedSubnetPointer(t, input.Lan.TranslatedSubnet, true, "")
}

func TestResolveTranslatedSubnetState(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		apiTranslatedSubnet string
		subnet              string
		userConfigured      bool
		wantNull            bool
		wantValue           string
	}{
		// The core regression: the API auto-assigned the site native range as a
		// VLAN-trunk interface's translated subnet, but the practitioner
		// configured none. Must be dropped to null so Terraform does not report
		// "Provider produced inconsistent result after apply".
		"api_autoassigned_not_configured": {
			apiTranslatedSubnet: "10.200.35.0/24",
			subnet:              "10.203.35.0/24",
			userConfigured:      false,
			wantNull:            true,
		},
		"api_empty_not_configured": {
			apiTranslatedSubnet: "",
			subnet:              "10.203.35.0/24",
			userConfigured:      false,
			wantNull:            true,
		},
		// Practitioner configured a real NAT translation -> surface it.
		"configured_real_nat": {
			apiTranslatedSubnet: "172.16.30.0/24",
			subnet:              "10.30.30.0/24",
			userConfigured:      true,
			wantValue:           "172.16.30.0/24",
		},
		// Identity NAT (translated == real) is "no translation" -> null even when configured.
		"configured_identity_is_null": {
			apiTranslatedSubnet: "10.30.30.0/24",
			subnet:              "10.30.30.0/24",
			userConfigured:      true,
			wantNull:            true,
		},
		"configured_but_api_empty": {
			apiTranslatedSubnet: "",
			subnet:              "10.30.30.0/24",
			userConfigured:      true,
			wantNull:            true,
		},
	}

	for name, tt := range tests {
		tt := tt
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got := resolveTranslatedSubnetState(tt.apiTranslatedSubnet, tt.subnet, tt.userConfigured)
			if tt.wantNull {
				if !got.IsNull() {
					t.Fatalf("expected null translated subnet, got %q", got.ValueString())
				}
				return
			}
			if got.IsNull() {
				t.Fatalf("expected translated subnet %q, got null", tt.wantValue)
			}
			if got.ValueString() != tt.wantValue {
				t.Fatalf("expected translated subnet %q, got %q", tt.wantValue, got.ValueString())
			}
		})
	}
}

func assertTranslatedSubnetPointer(t *testing.T, got *string, wantNil bool, wantValue string) {
	t.Helper()

	if wantNil {
		if got != nil {
			t.Fatalf("expected translated subnet to be nil, got %q", *got)
		}
		return
	}

	if got == nil {
		t.Fatalf("expected translated subnet %q, got nil", wantValue)
		return
	}
	if *got != wantValue {
		t.Fatalf("expected translated subnet %q, got %q", wantValue, *got)
	}
}
