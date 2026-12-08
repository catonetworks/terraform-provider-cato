package socketlanpolicy

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"

	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/timetypes"
)

func (r *socketLanPolicyResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Account-level Socket LAN policy toggles (governs both Socket LAN firewall and network rules). " +
			"Changes to enabled take effect on the live policy without publishing drafts. " +
			"Destroy removes the resource from Terraform state and leaves the live enabled setting in place. " +
			"Underlying GraphQL is marked @beta.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "Fixed identifier for import. Use `" + policyID + "`.",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"enabled": schema.BoolAttribute{
				Description: "Whether the published Socket LAN policy is enabled",
				Required:    true,
			},
			"published_time": schema.StringAttribute{
				CustomType:  timetypes.FlexibleTimestampType{},
				Description: "Last published time from audit",
				Computed:    true,
			},
			"published_by": schema.StringAttribute{
				Description: "Last published by from audit",
				Computed:    true,
			},
			"revision_id": schema.StringAttribute{
				Description: "Active draft revision ID when present",
				Computed:    true,
			},
			"revision_name": schema.StringAttribute{
				Description: "Active draft revision name when present",
				Computed:    true,
			},
		},
	}
}
