package privateapp

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestUnpublishedDomainPlan(t *testing.T) {
	for _, tc := range []struct {
		name       string
		published  types.Bool
		configured bool
		wantNull   bool
	}{
		{"unpublished", types.BoolValue(false), false, true},
		{"published", types.BoolValue(true), false, false},
		{"unknown", types.BoolUnknown(), false, false},
		{"configured domain", types.BoolValue(false), true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			root := types.ObjectValueMust(map[string]attr.Type{"published": types.BoolType}, map[string]attr.Value{"published": tc.published})
			raw, err := root.ToTerraformValue(ctx)
			if err != nil {
				t.Fatal(err)
			}
			configured := types.ObjectNull(PublishedAppDomainTypes)
			if tc.configured {
				configured = types.ObjectUnknown(PublishedAppDomainTypes)
			}
			req := planmodifier.ObjectRequest{Plan: tfsdk.Plan{Raw: raw, Schema: schema.Schema{Attributes: map[string]schema.Attribute{"published": schema.BoolAttribute{Required: true}}}}, ConfigValue: configured}
			resp := &planmodifier.ObjectResponse{PlanValue: types.ObjectUnknown(PublishedAppDomainTypes)}
			unpublishedDomainModifier{}.PlanModifyObject(ctx, req, resp)
			if resp.Diagnostics.HasError() {
				t.Fatal(resp.Diagnostics)
			}
			if resp.PlanValue.IsNull() != tc.wantNull {
				t.Fatalf("unexpected domain plan: %s", resp.PlanValue)
			}
		})
	}
}
