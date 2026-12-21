package connectionslasitesettings

import (
	"github.com/hashicorp/terraform-plugin-framework/types"

	nc "github.com/catonetworks/terraform-provider-cato/internal/provider/shared/networkconfig"
)

type siteSettingsModel struct {
	ID        types.String `tfsdk:"id"`
	SiteID    types.String `tfsdk:"site_id"`
	AccountID types.String `tfsdk:"account_id"`
	nc.SLAGroups
}
