package connectionslasettings

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource"

	nc "github.com/catonetworks/terraform-provider-cato/internal/provider/shared/networkconfig"
)

func (r *settingsResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config settingsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if !resp.Diagnostics.HasError() {
		nc.ValidateSLAConfig(config.SLAGroups, false, &resp.Diagnostics)
	}
}
