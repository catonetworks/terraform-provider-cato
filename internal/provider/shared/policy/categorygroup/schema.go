package categorygroup

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"

	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/idname"
)

func ApplicationSchema(app schema.SingleNestedAttribute) schema.SingleNestedAttribute {
	category := app.Attributes["custom_category"].(schema.SetNestedAttribute)
	category.DeprecationMessage = "Use 'group' instead"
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
	app.PlanModifiers = append(app.PlanModifiers, MappedGroupsPlanModifier())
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
