package connectionslasettings

import (
	"github.com/hashicorp/terraform-plugin-framework/types"

	nc "github.com/catonetworks/terraform-provider-cato/internal/provider/shared/networkconfig"
)

type settingsModel struct {
	ID         types.String `tfsdk:"id"`
	SettingsID types.String `tfsdk:"settings_id"`
	nc.SLAGroups
}
