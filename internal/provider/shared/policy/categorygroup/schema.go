package categorygroup

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"

	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/idname"
)

const MigrationDescription = "The provider uses the original custom categories when a rule or exception category " +
	"has no available group mapping. " +
	"An update clears previously applied groups when it falls back to custom categories or removes the mapped criteria. " +
	"On older policy schemas without the group field, updates keep the configured legacy custom categories. " +
	"Removing the last legacy category clears it directly when there are no applied groups. " +
	"When prior state contains matching mapped_groups, Terraform plan shows the replacement group configuration using the configured " +
	"reference style (name or ID). With older state, run `terraform plan` with refresh enabled to recover the category-to-group pairings " +
	"for mixed name and ID references."

const GroupWriteFallbackDescription = "\n\nThe provider retries the rule with its configured custom categories when a validation error " +
	"identifies an application group derived from those categories."

func ApplicationSchema(app schema.SingleNestedAttribute, categoryModifiers ...planmodifier.Set) schema.SingleNestedAttribute {
	category := app.Attributes["custom_category"].(schema.SetNestedAttribute)
	category.DeprecationMessage = "Use 'group' instead"
	if len(categoryModifiers) > 0 {
		category.Description += " " + MigrationDescription
		category.PlanModifiers = append(category.PlanModifiers, categoryModifiers...)
	}
	app.Attributes["custom_category"] = category
	app.Attributes["group"] = schema.SetNestedAttribute{
		Description:   "Group",
		Optional:      true,
		Computed:      true,
		Validators:    []validator.Set{setvalidator.SizeAtLeast(1)},
		NestedObject:  schema.NestedAttributeObject{Attributes: idname.SchemaNameID("Group")},
		PlanModifiers: []planmodifier.Set{idname.SetPlanModifier()},
	}
	app.Attributes["mapped_groups"] = MappedGroupsAttribute()
	app.PlanModifiers = append(app.PlanModifiers, EmptyMappedGroupsPlanModifier())
	app.Validators = append(app.Validators, exclusiveReferences{})
	return app
}

func MappedGroupsAttribute() schema.SetNestedAttribute {
	return schema.SetNestedAttribute{
		Description:  "groups matching custom_categories",
		Computed:     true,
		NestedObject: schema.NestedAttributeObject{Attributes: idname.SchemaNameID("Mapped group")},
	}
}

type exclusiveReferences struct{}

func (exclusiveReferences) Description(context.Context) string {
	return "Specify at most one of custom_category and group."
}

func (v exclusiveReferences) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v exclusiveReferences) ValidateObject(ctx context.Context, req validator.ObjectRequest, resp *validator.ObjectResponse) {
	if HasReferences(req.ConfigValue, "custom_category") && HasReferences(req.ConfigValue, "group") {
		resp.Diagnostics.AddAttributeError(req.Path, "Conflicting application references", v.Description(ctx))
	}
}
