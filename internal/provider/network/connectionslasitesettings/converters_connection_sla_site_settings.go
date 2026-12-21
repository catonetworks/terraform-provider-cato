package connectionslasitesettings

import (
	cato "github.com/catonetworks/cato-go-sdk"
	models "github.com/catonetworks/cato-go-sdk/models"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"

	nc "github.com/catonetworks/terraform-provider-cato/internal/provider/shared/networkconfig"
)

func readGroups(item *cato.NetworkConfigConnectionSlaSiteSettings_NetworkConfig_ConnectionSLA_SiteSettings) nc.SLAGroups {
	groups := make(map[nc.SLAGroup]map[string]attr.Value)
	if value := item.ActivePassiveThresholds; value != nil {
		groups[nc.SLAActivePassive] = map[string]attr.Value{
			"mode":                                slaModeValue(value.Mode),
			"evaluation_period_seconds":           types.Int64PointerValue(value.EvaluationPeriodSeconds),
			"packet_loss_percent":                 types.Int64PointerValue(value.PacketLossPercent),
			"packet_loss_time_window_percent":     types.Int64PointerValue(value.PacketLossTimeWindowPercent),
			"average_latency_ms":                  types.Int64PointerValue(value.AverageLatencyMs),
			"average_latency_time_window_percent": types.Int64PointerValue(value.AverageLatencyTimeWindowPercent),
		}
	}
	if value := item.ActiveActiveThresholds; value != nil {
		groups[nc.SLAActiveActive] = map[string]attr.Value{
			"mode":                       slaModeValue(value.Mode),
			"packet_loss_percent":        types.Int64PointerValue(value.PacketLossPercent),
			"latency_ms":                 types.Int64PointerValue(value.LatencyMs),
			"jitter_ms":                  types.Int64PointerValue(value.JitterMs),
			"exclude_link":               types.BoolValue(value.ExcludeLink),
			"exclusion_duration_seconds": types.Int64PointerValue(value.ExclusionDurationSeconds),
		}
	}
	if value := item.Keepalive; value != nil {
		groups[nc.SLAKeepalive] = map[string]attr.Value{
			"primary_interval_seconds":     types.Int64PointerValue(value.PrimaryIntervalSeconds),
			"secondary_interval_seconds":   types.Int64PointerValue(value.SecondaryIntervalSeconds),
			"last_resort_interval_seconds": types.Int64PointerValue(value.LastResortIntervalSeconds),
		}
	}
	if value := item.LastResortLink; value != nil {
		groups[nc.SLALastResort] = map[string]attr.Value{
			"activate_after_seconds": types.Int64PointerValue(value.ActivateAfterSeconds),
		}
	}
	if value := item.ReconnectToPreferredPop; value != nil {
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

func buildSitePatch(
	siteID string, config, previous, current nc.SLAGroups,
) (models.NetworkConfigConnectionSLAUpdateSiteSettingsInput, bool) {
	site := &models.NetworkConfigConnectionSLASiteSettingsUpdateInput{
		Site: &models.SiteRefInput{By: models.ObjectRefByID, Input: siteID},
	}
	configured, managed, remote := config.Objects(), previous.Objects(), current.Objects()
	changed := false
	if override, patch := siteGroupPatch(
		configured[nc.SLAActivePassive], managed[nc.SLAActivePassive], remote[nc.SLAActivePassive],
	); override != nil {
		site.ActivePassiveThresholds = &models.NetworkConfigConnectionSLASiteActivePassiveThresholdsInput{
			OverrideAccount:                 override,
			Mode:                            nc.SLAModePointer(patch["mode"]),
			EvaluationPeriodSeconds:         nc.SLAIntPointer(patch["evaluation_period_seconds"]),
			PacketLossPercent:               nc.SLAIntPointer(patch["packet_loss_percent"]),
			PacketLossTimeWindowPercent:     nc.SLAIntPointer(patch["packet_loss_time_window_percent"]),
			AverageLatencyMs:                nc.SLAIntPointer(patch["average_latency_ms"]),
			AverageLatencyTimeWindowPercent: nc.SLAIntPointer(patch["average_latency_time_window_percent"]),
		}
		changed = true
	}
	if override, patch := siteGroupPatch(
		configured[nc.SLAActiveActive], managed[nc.SLAActiveActive], remote[nc.SLAActiveActive],
	); override != nil {
		site.ActiveActiveThresholds = &models.NetworkConfigConnectionSLASiteActiveActiveThresholdsInput{
			OverrideAccount:          override,
			Mode:                     nc.SLAModePointer(patch["mode"]),
			PacketLossPercent:        nc.SLAIntPointer(patch["packet_loss_percent"]),
			LatencyMs:                nc.SLAIntPointer(patch["latency_ms"]),
			JitterMs:                 nc.SLAIntPointer(patch["jitter_ms"]),
			ExcludeLink:              nc.SLABoolPointer(patch["exclude_link"]),
			ExclusionDurationSeconds: nc.SLAIntPointer(patch["exclusion_duration_seconds"]),
		}
		changed = true
	}
	if override, patch := siteGroupPatch(
		configured[nc.SLAKeepalive], managed[nc.SLAKeepalive], remote[nc.SLAKeepalive],
	); override != nil {
		site.Keepalive = &models.NetworkConfigConnectionSLASiteKeepaliveInput{
			OverrideAccount:           override,
			PrimaryIntervalSeconds:    nc.SLAIntPointer(patch["primary_interval_seconds"]),
			SecondaryIntervalSeconds:  nc.SLAIntPointer(patch["secondary_interval_seconds"]),
			LastResortIntervalSeconds: nc.SLAIntPointer(patch["last_resort_interval_seconds"]),
		}
		changed = true
	}
	if override, patch := siteGroupPatch(
		configured[nc.SLALastResort], managed[nc.SLALastResort], remote[nc.SLALastResort],
	); override != nil {
		site.LastResortLink = &models.NetworkConfigConnectionSLASiteLastResortLinkInput{
			OverrideAccount:      override,
			ActivateAfterSeconds: nc.SLAIntPointer(patch["activate_after_seconds"]),
		}
		changed = true
	}
	if override, patch := siteGroupPatch(
		configured[nc.SLAReconnect], managed[nc.SLAReconnect], remote[nc.SLAReconnect],
	); override != nil {
		site.ReconnectToPreferredPop = &models.NetworkConfigConnectionSLASiteReconnectToPreferredPopInput{
			OverrideAccount: override,
			Enabled:         nc.SLABoolPointer(patch["enabled"]),
			IntervalMinutes: nc.SLAIntPointer(patch["interval_minutes"]),
		}
		changed = true
	}
	return models.NetworkConfigConnectionSLAUpdateSiteSettingsInput{
		SiteSettings: []*models.NetworkConfigConnectionSLASiteSettingsUpdateInput{site},
	}, changed
}

func siteGroupPatch(config, previous, current types.Object) (override *bool, patch map[string]attr.Value) {
	if config.IsNull() {
		if !previous.IsNull() && !current.IsNull() {
			inherit := false
			return &inherit, nil
		}
		return nil, nil
	}
	patch = nc.SLAPatch(config, current)
	if len(patch) == 0 && !current.IsNull() {
		return nil, nil
	}
	enable := true
	return &enable, patch
}

// projectGroups keeps only previously managed or newly configured override groups.
func projectGroups(current, managed nc.SLAGroups) nc.SLAGroups {
	groups := make(map[nc.SLAGroup]map[string]attr.Value)
	owned := managed.Objects()
	for name, group := range current.Objects() {
		if !owned[name].IsNull() && !group.IsNull() {
			groups[name] = group.Attributes()
		}
	}
	return nc.SLAObjects(groups)
}

func hasOverrides(groups nc.SLAGroups) bool {
	for _, group := range groups.Objects() {
		if !group.IsNull() {
			return true
		}
	}
	return false
}
