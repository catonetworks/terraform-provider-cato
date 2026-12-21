package connectionslasitesettings

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"

	nc "github.com/catonetworks/terraform-provider-cato/internal/provider/shared/networkconfig"
)

func (r *siteSettingsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema.Description = "Manages configured Connection SLA override groups for one site. " +
		"Connection SLA VIEW permission is required for refresh and import, and EDIT permission is required for updates and destroy. " +
		"Import adopts every existing override group. " +
		"Removing an adopted group or destroying the resource restores inheritance for groups the resource manages. " +
		"Refresh detects drift in managed groups. " +
		"Other groups retain their existing overrides."
	resp.Schema.Attributes = nc.SLAAttributes(false)
	id := nc.IDAttribute()
	id.Description = "The numeric site ID used for import."
	resp.Schema.Attributes["id"] = id
	account := nc.IDAttribute()
	account.Description = "The provider account that owns the site."
	resp.Schema.Attributes["account_id"] = account
	resp.Schema.Attributes["site_id"] = schema.StringAttribute{
		Required: true, Description: "The numeric ID of the site.",
		Validators:    []validator.String{stringvalidator.RegexMatches(siteIDPattern, "Site ID must be numeric.")},
		PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
	}
}
