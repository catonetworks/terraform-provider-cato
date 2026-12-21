package networkconfig

import (
	models "github.com/catonetworks/cato-go-sdk/models"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// SLAPatch selects known, explicitly configured fields that differ from readback.
func SLAPatch(config, state types.Object) map[string]attr.Value {
	changes := make(map[string]attr.Value)
	old := state.Attributes()
	for key, value := range config.Attributes() {
		if !value.IsNull() && !value.IsUnknown() && !value.Equal(old[key]) {
			changes[key] = value
		}
	}
	return changes
}

// ValidateSLAConfig checks group constraints using configuration only.
func ValidateSLAConfig(groups SLAGroups, site bool, diags *diag.Diagnostics) {
	present := false
	objects := groups.Objects()
	for _, name := range slaGroups {
		group := objects[name]
		if group.IsNull() {
			continue
		}
		present = true
		if group.IsUnknown() {
			continue
		}
		fields := group.Attributes()
		mode, _ := fields["mode"].(types.String)
		configured := false
		for key, value := range fields {
			if value.IsNull() {
				continue
			}
			configured = true
			if mode.ValueString() == "SMART" && conflictsWithSMART(key, value) {
				diags.AddAttributeError(path.Root(string(name)).AtName(key), "Invalid SMART settings",
					"SMART resets the thresholds. Omit numeric fields and leave link exclusion disabled.")
			}
		}
		if site && !configured {
			diags.AddAttributeError(path.Root(string(name)), "Empty override", "Configure at least one field in this override.")
		}
	}
	if site && !present {
		diags.AddError("No Connection SLA overrides", "Configure at least one settings group.")
	}
}

func conflictsWithSMART(field string, value attr.Value) bool {
	if field == "mode" || value.IsUnknown() {
		return false
	}
	flag, ok := value.(types.Bool)
	return !ok || flag.ValueBool()
}

// CheckSLAMode reports when explicit CUSTOM settings resolve to SMART defaults.
func CheckSLAMode(config, result SLAGroups, diags *diag.Diagnostics) {
	requested, saved := config.Objects(), result.Objects()
	for _, name := range []SLAGroup{SLAActivePassive, SLAActiveActive} {
		want, _ := requested[name].Attributes()["mode"].(types.String)
		got, _ := saved[name].Attributes()["mode"].(types.String)
		if want.ValueString() == "CUSTOM" && got.ValueString() == "SMART" {
			diags.AddAttributeError(path.Root(string(name)).AtName("mode"), "Settings resolve to SMART",
				"The API derives SMART for default-equivalent thresholds. Omit mode or configure values that differ from the defaults.")
		}
	}
}

// SLAIntPointer preserves an explicitly configured zero in an SDK patch.
func SLAIntPointer(value attr.Value) *int64 {
	number, _ := value.(types.Int64)
	return number.ValueInt64Pointer()
}

// SLABoolPointer preserves an explicitly configured false in an SDK patch.
func SLABoolPointer(value attr.Value) *bool {
	flag, _ := value.(types.Bool)
	return flag.ValueBoolPointer()
}

// SLAModePointer converts a configured mode to the SDK enum.
func SLAModePointer(value attr.Value) *models.NetworkConfigConnectionSLAMode {
	mode, ok := value.(types.String)
	if !ok {
		return nil
	}
	result := models.NetworkConfigConnectionSLAMode(mode.ValueString())
	return &result
}

// ResolveSLAConfig resolves explicitly configured unknown fields from the apply plan.
// Computed fields absent from configuration remain absent from the patch.
func ResolveSLAConfig(config, plan SLAGroups, diags *diag.Diagnostics) SLAGroups {
	resolved := make(map[SLAGroup]map[string]attr.Value)
	objects, planned := config.Objects(), plan.Objects()
	for _, name := range slaGroups {
		object := objects[name]
		if object.IsUnknown() {
			diags.AddAttributeError(path.Root(string(name)), "Unresolved settings group",
				"Terraform must resolve the configured settings group before applying it.")
		}
		if object.IsNull() || object.IsUnknown() {
			continue
		}
		fields := object.Attributes()
		for key, field := range fields {
			if !field.IsUnknown() {
				continue
			}
			value := planned[name].Attributes()[key]
			if value == nil || value.IsUnknown() || value.IsNull() {
				diags.AddAttributeError(path.Root(string(name)).AtName(key), "Unresolved setting",
					"Terraform must resolve the configured value before applying it.")
				continue
			}
			fields[key] = value
		}
		resolved[name] = fields
	}
	return SLAObjects(resolved)
}
