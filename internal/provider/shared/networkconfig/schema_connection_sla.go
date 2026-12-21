package networkconfig

import (
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type slaField struct {
	attribute schema.Attribute
	valueType attr.Type
}

func slaInt(minimum, maximum int64, description string) slaField {
	return slaField{schema.Int64Attribute{
		Optional: true, Computed: true, Description: fmt.Sprintf("%s Range %d–%d.", description, minimum, maximum),
		Validators: []validator.Int64{int64validator.Between(minimum, maximum)},
	}, types.Int64Type}
}

func slaBool(description string) slaField {
	return slaField{schema.BoolAttribute{Optional: true, Computed: true, Description: description}, types.BoolType}
}

var slaMode = slaField{schema.StringAttribute{
	Optional: true, Computed: true,
	Description: "SMART resets the group to automatic thresholds. CUSTOM uses supplied thresholds. " +
		"The API derives the mode from the resulting values.",
	Validators: []validator.String{stringvalidator.OneOf("SMART", "CUSTOM")},
}, types.StringType}

type SLAGroup string

const (
	SLAActivePassive SLAGroup = "active_passive_thresholds"
	SLAActiveActive  SLAGroup = "active_active_thresholds"
	SLAKeepalive     SLAGroup = "keepalive"
	SLALastResort    SLAGroup = "last_resort_link"
	SLAReconnect     SLAGroup = "reconnect_to_preferred_pop"
)

var slaGroups = []SLAGroup{SLAActivePassive, SLAActiveActive, SLAKeepalive, SLALastResort, SLAReconnect}

var slaFields = map[SLAGroup]map[string]slaField{
	SLAActivePassive: {
		"mode":                                slaMode,
		"evaluation_period_seconds":           slaInt(20, 8388607, "Evaluation period in seconds."),
		"packet_loss_percent":                 slaInt(1, 100, "Packet-loss threshold as a percentage."),
		"packet_loss_time_window_percent":     slaInt(1, 100, "Percentage of the evaluation window above the packet-loss threshold."),
		"average_latency_ms":                  slaInt(1, 8388607, "Average latency threshold in milliseconds."),
		"average_latency_time_window_percent": slaInt(1, 100, "Percentage of the evaluation window above the latency threshold."),
	},
	SLAActiveActive: {
		"mode":                       slaMode,
		"packet_loss_percent":        slaInt(1, 50, "Packet-loss threshold as a percentage."),
		"latency_ms":                 slaInt(10, 1000, "Latency threshold in milliseconds."),
		"jitter_ms":                  slaInt(10, 500, "Jitter threshold in milliseconds."),
		"exclude_link":               slaBool("Whether to exclude an impaired link. Disabling clears the exclusion duration."),
		"exclusion_duration_seconds": slaInt(10, 1200, "Exclusion duration in seconds. Required when link exclusion is enabled."),
	},
	SLAKeepalive: {
		"primary_interval_seconds":     slaInt(1, 32767, "Primary interval in seconds."),
		"secondary_interval_seconds":   slaInt(1, 32767, "Secondary interval in seconds."),
		"last_resort_interval_seconds": slaInt(1, 32767, "Last-resort interval in seconds."),
	},
	SLALastResort: {
		"activate_after_seconds": slaInt(0, 32767, "Time in seconds before activating the last-resort link."),
	},
	SLAReconnect: {
		"enabled":          slaBool("Whether to reconnect to the preferred PoP. Disabling preserves the interval."),
		"interval_minutes": slaInt(1, 139810, "Reconnection interval in minutes."),
	},
}

// SLAAttributes defines the SLA groups shared by the account and site resources.
func SLAAttributes(account bool) map[string]schema.Attribute {
	groups := make(map[string]schema.Attribute, len(slaGroups))
	for _, group := range slaGroups {
		fields := make(map[string]schema.Attribute, len(slaFields[group]))
		for name, field := range slaFields[group] {
			fields[name] = field.attribute
		}
		groups[string(group)] = schema.SingleNestedAttribute{
			Optional: true, Computed: account, Attributes: fields,
		}
	}
	return groups
}

// SLAGroups holds Terraform objects with the same shape in account and site state.
type SLAGroups struct {
	ActivePassive types.Object `tfsdk:"active_passive_thresholds"`
	ActiveActive  types.Object `tfsdk:"active_active_thresholds"`
	Keepalive     types.Object `tfsdk:"keepalive"`
	LastResort    types.Object `tfsdk:"last_resort_link"`
	Reconnect     types.Object `tfsdk:"reconnect_to_preferred_pop"`
}

// Objects returns the Terraform object values keyed by their group.
func (g SLAGroups) Objects() map[SLAGroup]types.Object {
	return map[SLAGroup]types.Object{
		SLAActivePassive: g.ActivePassive, SLAActiveActive: g.ActiveActive,
		SLAKeepalive: g.Keepalive, SLALastResort: g.LastResort, SLAReconnect: g.Reconnect,
	}
}

// SLAObjects creates state values from typed API fields. A nil field map means inherited.
func SLAObjects(groups map[SLAGroup]map[string]attr.Value) SLAGroups {
	return SLAGroups{
		ActivePassive: slaObject(SLAActivePassive, groups[SLAActivePassive]),
		ActiveActive:  slaObject(SLAActiveActive, groups[SLAActiveActive]),
		Keepalive:     slaObject(SLAKeepalive, groups[SLAKeepalive]),
		LastResort:    slaObject(SLALastResort, groups[SLALastResort]),
		Reconnect:     slaObject(SLAReconnect, groups[SLAReconnect]),
	}
}

func slaObject(group SLAGroup, values map[string]attr.Value) types.Object {
	fieldTypes := make(map[string]attr.Type, len(slaFields[group]))
	for name, field := range slaFields[group] {
		fieldTypes[name] = field.valueType
	}
	if values == nil {
		return types.ObjectNull(fieldTypes)
	}
	return types.ObjectValueMust(fieldTypes, values)
}
