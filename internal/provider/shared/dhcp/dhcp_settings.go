package dhcp

import (
	"context"
	"fmt"

	clientv2 "github.com/Yamashou/gqlgenc/clientv2"
	cato_go_sdk "github.com/catonetworks/cato-go-sdk"
	cato_models "github.com/catonetworks/cato-go-sdk/models"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"

	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/convert"
	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/utils"
)

type SdkClienter interface {
	EntityLookupMinimal(
		ctx context.Context,
		accountID string,
		typeArg cato_models.EntityType,
		limit *int64,
		from *int64,
		parent *cato_models.EntityInput,
		sort []*cato_models.SortInput,
		filters []*cato_models.LookupFilterInput,
		interceptors ...clientv2.RequestInterceptor,
	) (*cato_go_sdk.EntityLookup, error)
	AccountID() string
}

// PrepareDHCPSettings constructs the NetworkDhcpSettingsInput part of API input for SiteUpdateNetworkRange()
// from the Terraform plan data.
// It may add error(s) to the diagnostics if the input data is invalid.
func PrepareDHCPSettings(ctx context.Context, client SdkClienter, rangeType cato_models.SubnetType,
	dhcpSettings types.Object, diags *diag.Diagnostics,
) *cato_models.NetworkDhcpSettingsInput {
	var tfDhcpSettings Settings

	switch rangeType {
	case cato_models.SubnetTypeNative, cato_models.SubnetTypeVlan: // OK, allowed
	default:
		return nil // for other range types, DHCP settings are not relevant, ignore any provided settings
	}

	if !utils.HasValue(dhcpSettings) {
		return nil
	}

	if utils.CheckErr(diags, dhcpSettings.As(ctx, &tfDhcpSettings, basetypes.ObjectAsOptions{})) {
		return nil
	}
	if !utils.HasValue(tfDhcpSettings.DhcpType) {
		return nil
	}

	dhcpType := cato_models.DhcpType(tfDhcpSettings.DhcpType.ValueString())

	input := &cato_models.NetworkDhcpSettingsInput{
		DhcpType: dhcpType,
		IPRange:  convert.KnownStringPointer(tfDhcpSettings.IPRange),
	}

	// For DHCP_RELAY the API requires the relay group id. Use the known id when it
	// is already present (e.g. resolved on a prior apply and retained in state, or
	// supplied directly) -- previously it was only ever set inside the name-lookup
	// branch, so an update with a known id dropped it and sent DHCP_RELAY with no
	// relay group. Only resolve from the relay group name when no id is available.
	if dhcpType == cato_models.DhcpTypeDhcpRelay {
		switch {
		case utils.HasValue(tfDhcpSettings.RelayGroupID):
			input.RelayGroupID = convert.KnownStringPointer(tfDhcpSettings.RelayGroupID)
		case utils.HasValue(tfDhcpSettings.RelayGroupName):
			relayGroupID := getDhcpRelayGroupID(ctx, client, tfDhcpSettings.RelayGroupName.ValueString(), diags)
			if diags.HasError() {
				return nil
			}
			input.RelayGroupID = &relayGroupID
		default:
			diags.AddError("Missing DHCP relay group", "DHCP settings of type DHCP_RELAY require a relay group id or name to be specified.")
			return nil
		}
	}

	// Microsegmentation is only relevant for DHCP range
	if input.DhcpType == cato_models.DhcpTypeDhcpRange {
		input.DhcpMicrosegmentation = convert.KnownBoolPointer(tfDhcpSettings.DhcpMicrosegmentation)
	}

	return input
}

// getDhcpRelayGroupID looks up the DHCP relay group ID based on the provided relay group name.
func getDhcpRelayGroupID(ctx context.Context, client SdkClienter, relayGroupName string, diags *diag.Diagnostics,
) (groupID string) {
	// Lookup and validate the DHCP relay group exists
	dhcpRelayGroupResult := lookupDhcpRelayGroupID(ctx, client, diags)
	if diags.HasError() {
		return ""
	}

	// Check if the specified relay group exists
	for _, item := range dhcpRelayGroupResult.EntityLookup.Items {
		if namePtr := item.Entity.GetName(); namePtr != nil && *namePtr == relayGroupName {
			return item.Entity.GetID()
		}
	}

	// Relay group not found
	diags.AddError("Failed to lookup DHCP relay group", fmt.Sprintf("DHCP relay group: '%s' not found", relayGroupName))
	return ""
}

// lookupDhcpRelayGroupID looks up the DHCP relay groups
func lookupDhcpRelayGroupID(ctx context.Context, client SdkClienter, diags *diag.Diagnostics,
) *cato_go_sdk.EntityLookup {
	// Lookup and validate the DHCP relay group exists
	dhcpRelayGroupResult, err := client.EntityLookupMinimal(ctx, client.AccountID(), cato_models.EntityTypeDhcpRelayGroup,
		nil, nil, nil, nil, nil)
	if err != nil {
		diags.AddError("Failed to lookup DHCP relay group", fmt.Sprintf("An error was encountered when looking up DHCP relay group: %v", err))
		return nil
	}
	return dhcpRelayGroupResult
}

// SettingsDefault returns types.Object of dhcp.Settings, with type=ACCOUNT_DEFAULT, other fields null.
func SettingsDefault(ctx context.Context, diags *diag.Diagnostics) types.Object {
	return SettingsDefaultWithType(ctx, cato_models.DhcpTypeAccountDefault, diags)
}

// SettingsDefaultWithType returns a dhcp.Settings object carrying only the given dhcp_type
// (all other fields null). It mirrors the plan modifier's default selection so hydration can
// reproduce the exact sentinel the plan used (ACCOUNT_DEFAULT for native/VLAN ranges,
// DHCP_DISABLED for routed/direct ranges) and avoid an inconsistent result after apply.
func SettingsDefaultWithType(ctx context.Context, dhcpType cato_models.DhcpType, diags *diag.Diagnostics) types.Object {
	tfDhcpSettings := Settings{
		DhcpType:              types.StringValue(string(dhcpType)),
		IPRange:               types.StringNull(),
		RelayGroupID:          types.StringNull(),
		RelayGroupName:        types.StringNull(),
		DhcpMicrosegmentation: types.BoolNull(),
	}
	dhcpSettingsObj, objDiags := types.ObjectValueFrom(ctx, SettingsAttrTypes, tfDhcpSettings)
	diags.Append(objDiags...)
	if diags.HasError() {
		return types.ObjectNull(SettingsAttrTypes)
	}
	return dhcpSettingsObj
}

// SettingsDefaultForRangeType returns the default dhcp_settings object the plan modifier would
// pick for a range of the given type: ACCOUNT_DEFAULT for native/VLAN, DHCP_DISABLED otherwise.
func SettingsDefaultForRangeType(ctx context.Context, rangeType cato_models.SubnetType, diags *diag.Diagnostics) types.Object {
	switch rangeType {
	case cato_models.SubnetTypeNative, cato_models.SubnetTypeVlan:
		return SettingsDefaultWithType(ctx, cato_models.DhcpTypeAccountDefault, diags)
	default:
		return SettingsDefaultWithType(ctx, cato_models.DhcpTypeDhcpDisabled, diags)
	}
}

// ParseSettings converts API DHCP settings data to the types.Object of dhcp.Settings
func ParseSettings(ctx context.Context, client SdkClienter,
	dhcpSettings *cato_go_sdk.NetworkRange_Site_NetworkRange_DhcpSettings,
	diags *diag.Diagnostics,
) types.Object {
	tfDhcpSettings := Settings{
		DhcpType:              types.StringValue(string(dhcpSettings.DhcpType)),
		IPRange:               types.StringNull(),
		RelayGroupID:          types.StringNull(),
		RelayGroupName:        types.StringNull(),
		DhcpMicrosegmentation: types.BoolNull(),
	}

	switch dhcpSettings.DhcpType {
	case cato_models.DhcpTypeDhcpRelay:
		tfDhcpSettings.RelayGroupID = types.StringPointerValue(dhcpSettings.RelayGroupID)
		if dhcpSettings.RelayGroupID != nil {
			relayGroupName := GetRelayGroupName(ctx, client, *dhcpSettings.RelayGroupID, diags)
			tfDhcpSettings.RelayGroupName = types.StringPointerValue(relayGroupName)
		}

	case cato_models.DhcpTypeDhcpRange:
		tfDhcpSettings.IPRange = types.StringPointerValue(dhcpSettings.IPRange)
		tfDhcpSettings.DhcpMicrosegmentation = types.BoolValue(dhcpSettings.DhcpMicrosegmentation)

	case cato_models.DhcpTypeAccountDefault, cato_models.DhcpTypeDhcpDisabled:
		// nullValues

	default:
		diags.AddError("Unsupported DHCP type", "Unknown DHCP type from API: "+string(dhcpSettings.DhcpType))
		return types.ObjectNull(SettingsAttrTypes)
	}

	dhcpSettingsObj, objDiags := types.ObjectValueFrom(ctx, SettingsAttrTypes, tfDhcpSettings)
	diags.Append(objDiags...)
	if diags.HasError() {
		return types.ObjectNull(SettingsAttrTypes)
	}
	return dhcpSettingsObj
}

// PreservePlannedMicrosegmentation keeps an explicitly planned dhcp_microsegmentation value
// when the API view reports none. The API only materializes the flag for DHCP_RANGE, while a
// config may legally set it to false for any dhcp_type - writing the API's null over the
// planned false would be an inconsistent result after apply.
func PreservePlannedMicrosegmentation(ctx context.Context, parsedObj, plannedObj types.Object,
	diags *diag.Diagnostics,
) types.Object {
	if !utils.HasValue(plannedObj) || !utils.HasValue(parsedObj) {
		return parsedObj
	}
	var parsed, planned Settings
	if utils.CheckErr(diags, parsedObj.As(ctx, &parsed, basetypes.ObjectAsOptions{})) ||
		utils.CheckErr(diags, plannedObj.As(ctx, &planned, basetypes.ObjectAsOptions{})) {
		return parsedObj
	}
	if !parsed.DhcpMicrosegmentation.IsNull() ||
		planned.DhcpMicrosegmentation.IsNull() || planned.DhcpMicrosegmentation.IsUnknown() {
		return parsedObj
	}
	parsed.DhcpMicrosegmentation = planned.DhcpMicrosegmentation
	obj, objDiags := types.ObjectValueFrom(ctx, SettingsAttrTypes, parsed)
	diags.Append(objDiags...)
	if diags.HasError() {
		return parsedObj
	}
	return obj
}

// GetRelayGroupName looks up the DHCP relay group name based on the provided relay group ID.
func GetRelayGroupName(ctx context.Context, client SdkClienter, relayGroupID string, diags *diag.Diagnostics,
) (groupName *string) {
	// Lookup and validate the DHCP relay group exists
	dhcpRelayGroupResult := LookupRelayGroupID(ctx, client, diags)
	if diags.HasError() {
		return nil
	}

	// Check if the specified relay group exists
	for _, item := range dhcpRelayGroupResult.EntityLookup.Items {
		if item.Entity.GetID() == relayGroupID {
			return item.Entity.GetName()
		}
	}

	// Relay group not found
	diags.AddError("Failed to lookup DHCP relay group", fmt.Sprintf("DHCP relay group: '%s' not found", relayGroupID))
	return nil
}

// LookupRelayGroupID looks up the DHCP relay groups
func LookupRelayGroupID(ctx context.Context, client SdkClienter, diags *diag.Diagnostics,
) *cato_go_sdk.EntityLookup {
	// Lookup and validate the DHCP relay group exists
	dhcpRelayGroupResult, err := client.EntityLookupMinimal(ctx, client.AccountID(), cato_models.EntityTypeDhcpRelayGroup,
		nil, nil, nil, nil, nil)
	if err != nil {
		diags.AddError("Failed to lookup DHCP relay group", fmt.Sprintf("An error was encountered when looking up DHCP relay group: %v", err))
		return nil
	}
	return dhcpRelayGroupResult
}

// GetRelayGroupID looks up the DHCP relay group ID based on the provided relay group name.
func GetRelayGroupID(ctx context.Context, client SdkClienter, relayGroupName string, diags *diag.Diagnostics,
) (groupID string) {
	// Lookup and validate the DHCP relay group exists
	dhcpRelayGroupResult := LookupRelayGroupID(ctx, client, diags)
	if diags.HasError() {
		return ""
	}

	// Check if the specified relay group exists
	for _, item := range dhcpRelayGroupResult.EntityLookup.Items {
		if namePtr := item.Entity.GetName(); namePtr != nil && *namePtr == relayGroupName {
			return item.Entity.GetID()
		}
	}

	// Relay group not found
	diags.AddError("Failed to lookup DHCP relay group", fmt.Sprintf("DHCP relay group: '%s' not found", relayGroupName))
	return ""
}
