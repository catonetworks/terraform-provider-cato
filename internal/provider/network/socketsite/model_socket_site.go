package socketsite

import (
	cato_models "github.com/catonetworks/cato-go-sdk/models"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/dhcp"
)

type SocketSite struct {
	ID               types.String `tfsdk:"id"`
	Name             types.String `tfsdk:"name"`
	ConnectionType   types.String `tfsdk:"connection_type"`
	SiteType         types.String `tfsdk:"site_type"`
	Description      types.String `tfsdk:"description"`
	IsCloudRouter    types.Bool   `tfsdk:"is_cloud_router"`
	NativeRange      types.Object `tfsdk:"native_range"`
	SiteLocation     types.Object `tfsdk:"site_location"`
	Sockets          types.Set    `tfsdk:"sockets"` // []Socket
	SocketAddOnCards types.List   `tfsdk:"socket_add_on_cards"`
}

type NativeRange struct {
	InterfaceIndex              types.String `tfsdk:"interface_index"`
	InterfaceID                 types.String `tfsdk:"interface_id"`
	InterfaceName               types.String `tfsdk:"interface_name"`
	NativeNetworkLanInterfaceID types.String `tfsdk:"native_network_lan_interface_id"`
	NativeNetworkRange          types.String `tfsdk:"native_network_range"`
	NativeNetworkRangeID        types.String `tfsdk:"native_network_range_id"`
	RangeName                   types.String `tfsdk:"range_name"`
	RangeID                     types.String `tfsdk:"range_id"`
	LocalIP                     types.String `tfsdk:"local_ip"`
	PrimaryManagementIP         types.String `tfsdk:"primary_management_ip"`
	SecondaryManagementIP       types.String `tfsdk:"secondary_management_ip"`
	TranslatedSubnet            types.String `tfsdk:"translated_subnet"`
	Gateway                     types.String `tfsdk:"gateway"`
	RangeType                   types.String `tfsdk:"range_type"`
	DhcpSettings                types.Object `tfsdk:"dhcp_settings"`
	Vlan                        types.Int64  `tfsdk:"vlan"`
	MdnsReflector               types.Bool   `tfsdk:"mdns_reflector"`
	LagMinLinks                 types.Int64  `tfsdk:"lag_min_links"`
	InterfaceDestType           types.String `tfsdk:"interface_dest_type"`
	// InternetOnly                types.Bool   `tfsdk:"internet_only"`
}

var SiteNativeRangeResourceAttrTypes = map[string]attr.Type{
	"interface_index":                 types.StringType,
	"interface_id":                    types.StringType,
	"interface_name":                  types.StringType,
	"native_network_lan_interface_id": types.StringType,
	"native_network_range":            types.StringType,
	"native_network_range_id":         types.StringType,
	"range_name":                      types.StringType,
	"range_id":                        types.StringType,
	"local_ip":                        types.StringType,
	"primary_management_ip":           types.StringType,
	"secondary_management_ip":         types.StringType,
	"translated_subnet":               types.StringType,
	"gateway":                         types.StringType,
	"range_type":                      types.StringType,
	"vlan":                            types.Int64Type,
	"mdns_reflector":                  types.BoolType,
	"lag_min_links":                   types.Int64Type,
	"interface_dest_type":             types.StringType,
	// "internet_only":                   types.BoolType,
	"dhcp_settings": types.ObjectType{AttrTypes: dhcp.SettingsAttrTypes},
}

type Socket struct {
	ID           types.String `tfsdk:"id"`
	SerialNumber types.String `tfsdk:"serial_number"`
	IsPrimary    types.Bool   `tfsdk:"is_primary"`
	Platform     types.String `tfsdk:"platform"`
}

var SocketTypes = map[string]attr.Type{
	"id":            types.StringType,
	"serial_number": types.StringType,
	"is_primary":    types.BoolType,
	"platform":      types.StringType,
}

type socketAddOnCard struct {
	ExpansionSlotNumber types.String `tfsdk:"expansion_slot_number"`
	Type                types.String `tfsdk:"type"`
}

var socketAddOnCardObjectType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"expansion_slot_number": types.StringType,
	"type":                  types.StringType,
}}

// InterfaceByConnType maps each socket site connection type to a default socket interface index.
// Note: InterfaceIndex (e.g. "LAN_1") is not the same as InterfaceID (e.g. 479631);  SocketInterfaceIDEnum is about Index, not ID.
var InterfaceByConnType = map[cato_models.SiteConnectionTypeEnum]cato_models.SocketInterfaceIDEnum{
	cato_models.SiteConnectionTypeEnumSocketAWS1500:  cato_models.SocketInterfaceIDEnumLan1,
	cato_models.SiteConnectionTypeEnumSocketAz1500:   cato_models.SocketInterfaceIDEnumLan1,
	cato_models.SiteConnectionTypeEnumSocketEsx1500:  cato_models.SocketInterfaceIDEnumLan1,
	cato_models.SiteConnectionTypeEnumSocketGCP1500:  cato_models.SocketInterfaceIDEnumLan1,
	cato_models.SiteConnectionTypeEnumSocketX1500:    cato_models.SocketInterfaceIDEnumLan1,
	cato_models.SiteConnectionTypeEnumSocketX1600:    cato_models.SocketInterfaceIDEnumInt5,
	cato_models.SiteConnectionTypeEnumSocketX1600Lte: cato_models.SocketInterfaceIDEnumInt5,
	cato_models.SiteConnectionTypeEnumSocketX1700:    cato_models.SocketInterfaceIDEnumInt3,
}

// NativeRangeInterfaceByConnType is the authoritative set of socket interface
// indexes a native range may be placed on, per connection type. It is defined
// only for models whose LAN port set is a known closed set; connection types
// absent from this map fall back to the coarse connTypesWithInterfaceIndex
// allow-list (plus the create-time rollback safety net).
//
// This exists to reject cross-model mistakes up front — e.g. an INT_5 index
// (the X1600/X1700 native-LAN default) copied onto a SOCKET_X1500, which has no
// INT_* ports and whose native LAN lives on LAN1/LAN2. Without this, such a
// config creates a site and only fails later at exchangeSocketPorts ("socket
// interface not found for interfaceId INT_5").
var NativeRangeInterfaceByConnType = map[cato_models.SiteConnectionTypeEnum][]cato_models.SocketInterfaceIDEnum{
	cato_models.SiteConnectionTypeEnumSocketX1500: {
		cato_models.SocketInterfaceIDEnumLan1,
		cato_models.SocketInterfaceIDEnumLan2,
	},
}

type nativeInterfaceDetails struct {
	interfaceIndex *string
	interfaceID    *string
	interfaceName  *string
	destType       *string
}
