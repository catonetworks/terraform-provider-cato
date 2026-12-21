package connectionslasitesettings

import (
	"context"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"

	nc "github.com/catonetworks/terraform-provider-cato/internal/provider/shared/networkconfig"
)

var siteIDPattern = regexp.MustCompile(`^[1-9][0-9]*$`)

func (r *siteSettingsResource) ValidateConfig(
	ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse,
) {
	var config siteSettingsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if !resp.Diagnostics.HasError() {
		nc.ValidateSLAConfig(config.SLAGroups, true, &resp.Diagnostics)
	}
}

func checkSiteID(id string, diags *diag.Diagnostics) bool {
	if !siteIDPattern.MatchString(id) {
		diags.AddError("Invalid site ID", "Provide a positive numeric site ID.")
		return false
	}
	return true
}

func checkExistingOverrides(config, previous, current nc.SLAGroups, diags *diag.Diagnostics) {
	managed, remote := previous.Objects(), current.Objects()
	for group, wanted := range config.Objects() {
		if !wanted.IsNull() && managed[group].IsNull() && !remote[group].IsNull() {
			diags.AddAttributeError(path.Root(string(group)), "Site override already exists",
				"Import the site overrides or reconcile the existing group before managing it here.")
		}
	}
}

func checkOverridesWritten(configured, previous, current nc.SLAGroups, diags *diag.Diagnostics) {
	old, saved := previous.Objects(), current.Objects()
	for name, group := range configured.Objects() {
		if group.IsNull() && old[name].IsNull() {
			continue
		}
		if group.IsNull() != saved[name].IsNull() {
			diags.AddAttributeError(path.Root(string(name)), "Site override did not reconcile",
				"The API did not return the requested override state. Refresh the site settings before trying again.")
		}
	}
}
