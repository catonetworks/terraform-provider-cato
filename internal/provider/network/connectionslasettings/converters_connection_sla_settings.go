package connectionslasettings

import (
	cato "github.com/catonetworks/cato-go-sdk"
	models "github.com/catonetworks/cato-go-sdk/models"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"

	nc "github.com/catonetworks/terraform-provider-cato/internal/provider/shared/networkconfig"
)

func readGroups(item *cato.NetworkConfigConnectionSlaSettings_NetworkConfig_ConnectionSLA_Settings) nc.SLAGroups {
	groups := make(map[nc.SLAGroup]map[string]attr.Value)
	{
		value := item.ActivePassiveThresholds
		groups[nc.SLAActivePassive] = map[string]attr.Value{
			"mode":                                slaModeValue(value.Mode),
			"evaluation_period_seconds":           types.Int64PointerValue(value.EvaluationPeriodSeconds),
			"packet_loss_percent":                 types.Int64PointerValue(value.PacketLossPercent),
			"packet_loss_time_window_percent":     types.Int64PointerValue(value.PacketLossTimeWindowPercent),
			"average_latency_ms":                  types.Int64PointerValue(value.AverageLatencyMs),
			"average_latency_time_window_percent": types.Int64PointerValue(value.AverageLatencyTimeWindowPercent),
		}
	}
	{
		value := item.ActiveActiveThresholds
		groups[nc.SLAActiveActive] = map[string]attr.Value{
			"mode":                       slaModeValue(value.Mode),
			"packet_loss_percent":        types.Int64PointerValue(value.PacketLossPercent),
			"latency_ms":                 types.Int64PointerValue(value.LatencyMs),
			"jitter_ms":                  types.Int64PointerValue(value.JitterMs),
			"exclude_link":               types.BoolValue(value.ExcludeLink),
			"exclusion_duration_seconds": types.Int64PointerValue(value.ExclusionDurationSeconds),
		}
	}
	{
		value := item.Keepalive
		groups[nc.SLAKeepalive] = map[string]attr.Value{
			"primary_interval_seconds":     types.Int64PointerValue(value.PrimaryIntervalSeconds),
			"secondary_interval_seconds":   types.Int64PointerValue(value.SecondaryIntervalSeconds),
			"last_resort_interval_seconds": types.Int64PointerValue(value.LastResortIntervalSeconds),
		}
	}
	{
		value := item.LastResortLink
		groups[nc.SLALastResort] = map[string]attr.Value{
			"activate_after_seconds": types.Int64PointerValue(value.ActivateAfterSeconds),
		}
	}
	{
		value := item.ReconnectToPreferredPop
		groups[nc.SLAReconnect] = map[string]attr.Value{
			"enabled":          types.BoolValue(value.Enabled),
			"interval_minutes": types.Int64PointerValue(value.IntervalMinutes),
		}
	}
	return nc.SLAObjects(groups)
}

func slaModeValue(value *models.NetworkConfigConnectionSLAMode) types.String {
	if value == nil {
		return types.StringNull()
	}
	return types.StringValue(string(*value))
}

func buildSettingsPatch(config, current nc.SLAGroups) (models.NetworkConfigConnectionSLAUpdateSettingsInput, bool) {
	var input models.NetworkConfigConnectionSLAUpdateSettingsInput
	configured, remote := config.Objects(), current.Objects()
	changed := false
	if patch := nc.SLAPatch(configured[nc.SLAActivePassive], remote[nc.SLAActivePassive]); len(patch) != 0 {
		input.ActivePassiveThresholds = &models.NetworkConfigConnectionSLAActivePassiveThresholdsInput{
			Mode:                            nc.SLAModePointer(patch["mode"]),
			EvaluationPeriodSeconds:         nc.SLAIntPointer(patch["evaluation_period_seconds"]),
			PacketLossPercent:               nc.SLAIntPointer(patch["packet_loss_percent"]),
			PacketLossTimeWindowPercent:     nc.SLAIntPointer(patch["packet_loss_time_window_percent"]),
			AverageLatencyMs:                nc.SLAIntPointer(patch["average_latency_ms"]),
			AverageLatencyTimeWindowPercent: nc.SLAIntPointer(patch["average_latency_time_window_percent"]),
		}
		changed = true
	}
	if patch := nc.SLAPatch(configured[nc.SLAActiveActive], remote[nc.SLAActiveActive]); len(patch) != 0 {
		input.ActiveActiveThresholds = &models.NetworkConfigConnectionSLAActiveActiveThresholdsInput{
			Mode:                     nc.SLAModePointer(patch["mode"]),
			PacketLossPercent:        nc.SLAIntPointer(patch["packet_loss_percent"]),
			LatencyMs:                nc.SLAIntPointer(patch["latency_ms"]),
			JitterMs:                 nc.SLAIntPointer(patch["jitter_ms"]),
			ExcludeLink:              nc.SLABoolPointer(patch["exclude_link"]),
			ExclusionDurationSeconds: nc.SLAIntPointer(patch["exclusion_duration_seconds"]),
		}
		changed = true
	}
	if patch := nc.SLAPatch(configured[nc.SLAKeepalive], remote[nc.SLAKeepalive]); len(patch) != 0 {
		input.Keepalive = &models.NetworkConfigConnectionSLAKeepaliveInput{
			PrimaryIntervalSeconds:    nc.SLAIntPointer(patch["primary_interval_seconds"]),
			SecondaryIntervalSeconds:  nc.SLAIntPointer(patch["secondary_interval_seconds"]),
			LastResortIntervalSeconds: nc.SLAIntPointer(patch["last_resort_interval_seconds"]),
		}
		changed = true
	}
	if patch := nc.SLAPatch(configured[nc.SLALastResort], remote[nc.SLALastResort]); len(patch) != 0 {
		input.LastResortLink = &models.NetworkConfigConnectionSLALastResortLinkInput{
			ActivateAfterSeconds: nc.SLAIntPointer(patch["activate_after_seconds"]),
		}
		changed = true
	}
	if patch := nc.SLAPatch(configured[nc.SLAReconnect], remote[nc.SLAReconnect]); len(patch) != 0 {
		input.ReconnectToPreferredPop = &models.NetworkConfigConnectionSLAReconnectToPreferredPopInput{
			Enabled:         nc.SLABoolPointer(patch["enabled"]),
			IntervalMinutes: nc.SLAIntPointer(patch["interval_minutes"]),
		}
		changed = true
	}
	return input, changed
}
