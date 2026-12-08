package privateapp

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// An unpublished application has no generated domain. Leaving its omitted
// Optional+Computed domain unknown otherwise schedules an update on every plan.
type unpublishedDomainModifier struct{}

func (unpublishedDomainModifier) Description(context.Context) string {
	return "An omitted domain remains null when the application is unpublished."
}
func (m unpublishedDomainModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}
func (unpublishedDomainModifier) PlanModifyObject(ctx context.Context, req planmodifier.ObjectRequest, resp *planmodifier.ObjectResponse) {
	if !req.ConfigValue.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	var published types.Bool
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("published"), &published)...)
	if resp.Diagnostics.HasError() || published.IsNull() || published.IsUnknown() || published.ValueBool() {
		return
	}
	resp.PlanValue = types.ObjectNull(PublishedAppDomainTypes)
}
