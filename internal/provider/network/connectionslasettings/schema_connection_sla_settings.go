package connectionslasettings

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource"

	nc "github.com/catonetworks/terraform-provider-cato/internal/provider/shared/networkconfig"
)

func (r *settingsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema.Description = "Manages account Connection SLA settings. " +
		"Connection SLA VIEW permission is required for refresh and import, and EDIT permission is required for updates. " +
		"Refresh detects drift in configured fields. " +
		"Omitted fields are left unchanged. " +
		"Destroy stops management and preserves settings."
	resp.Schema.Attributes = nc.SLAAttributes(true)
	id := nc.IDAttribute()
	id.Description = "The provider account ID. Use it to import the resource."
	resp.Schema.Attributes["id"] = id
	settingsID := nc.IDAttribute()
	settingsID.Description = "The opaque Connection SLA settings ID returned by the API."
	resp.Schema.Attributes["settings_id"] = settingsID
}
