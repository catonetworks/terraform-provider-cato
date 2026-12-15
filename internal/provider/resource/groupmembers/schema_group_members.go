package groupmembers

import (
	"context"

	cato_models "github.com/catonetworks/cato-go-sdk/models"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"

	utils "github.com/catonetworks/terraform-provider-cato/internal/provider/shared/utils"
)

func (r *groupMembersResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "The `cato_group_members` resource contains the configuration parameters necessary to manage a group. " +
			"Groups can contain various member types including sites, hosts, network ranges, and more. Documentation for the " +
			"underlying API used in this resource can be found at [mutation.groups.createGroup()]" +
			"(https://api.catonetworks.com/documentation/#mutation-groups.createGroup).",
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
					"You can specify either 'name' or 'id' when creating/updating; both will be populated in state. " +
					"At least one member is required.",
				Required: true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name": schema.StringAttribute{
							Description: "Member name (computed if not specified)",
							Optional:    true,
							Computed:    true,
							PlanModifiers: []planmodifier.String{
								stringplanmodifier.UseStateForUnknown(),
							},
						},
						"id": schema.StringAttribute{
							Description: "Member ID (computed if not specified)",
							Optional:    true,
							Computed:    true,
							PlanModifiers: []planmodifier.String{
								stringplanmodifier.UseStateForUnknown(),
							},
						},
						"type": schema.StringAttribute{
							Description: "Member type: APPLICATION, APPLICATION_CATEGORY, CUSTOM_APPLICATION, DEVICE, DOMAIN, " +
								"FLOATING_SUBNET, FQDN, GLOBAL_IP_RANGE, HOST, NETWORK_INTERFACE, SERVICE, SITE, " +
								"SITE_NETWORK_SUBNET, VLAN",
							Required: true,
							Validators: []validator.String{
								stringvalidator.OneOf(utils.ToStrings(cato_models.AllGroupMemberRefType)...),
							},
						},
					},
				},
			},
		},
	}
}
