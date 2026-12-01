package groupmembers

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"

	sharedmembers "github.com/catonetworks/terraform-provider-cato/internal/provider/shared/groupmembers"
)

func (r *groupMembersResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "The `cato_group_members` resource adds and removes members on an existing Advanced Group. " +
			"Groups can contain various member types including sites, hosts, network ranges, and more. Documentation for the " +
			"underlying API used in this resource can be found at [mutation.groups.updateGroup()]" +
			"(https://api.catonetworks.com/documentation/#mutation-groups.updateGroup).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "Group ID",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"group_name": schema.StringAttribute{
				Description: "Group Name",
				Required:    true,
			},
			"members": schema.SetNestedAttribute{
				Description: "List of group members. Each member has 'name', 'id', and 'type' fields. " +
					"Use 'name' for DOMAIN and FQDN members. Other member types accept 'name' or 'id'. " +
					"The API populates both fields in state. Content member types require account support. " +
					"At least one member is required.",
				Required: true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name": schema.StringAttribute{
							Description: "Member name (computed if not specified)",
							Optional:    true,
							Computed:    true,
						},
						"id": schema.StringAttribute{
							Description: "Member ID (computed if not specified)",
							Optional:    true,
							Computed:    true,
						},
						"type": schema.StringAttribute{
							Description: sharedmembers.MemberTypeDescription(),
							Required:    true,
							Validators: []validator.String{
								stringvalidator.OneOf(sharedmembers.SupportedMemberTypes()...),
							},
						},
					},
				},
			},
		},
	}
}
