package privateapp

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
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

func TestUnconfiguredProbingPlan(t *testing.T) {
	ctx := context.Background()
	var schemaResp resource.SchemaResponse
	(&privateAppResource{}).Schema(ctx, resource.SchemaRequest{}, &schemaResp)
	probe := types.ObjectValueMust(ProbingTypes, map[string]attr.Value{
		"id": types.StringValue("old-probe"), "type": types.StringValue("ICMP_PING"),
		"interval": types.Int64Value(5), "fault_threshold_down": types.Int64Value(5),
	})
	baseline := Model{
		Name: types.StringValue("test"), InternalAppAddress: types.StringValue("192.0.2.1"),
		AllowIcmpProtocol: types.BoolValue(false), ProbingEnabled: types.BoolValue(false), Published: types.BoolValue(false),
		ProtocolPorts:     types.SetNull(types.ObjectType{AttrTypes: ProtocolPortTypes}),
		PrivateAppProbing: types.ObjectNull(ProbingTypes), PublishedAppDomain: types.ObjectNull(PublishedAppDomainTypes),
	}
	for _, tc := range []struct {
		name     string
		previous types.Object
		change   bool
		want     types.Object
	}{
		{"retain absent defaults without changes", types.ObjectNull(ProbingTypes), false, types.ObjectNull(ProbingTypes)},
		{"retain known defaults without changes", probe, false, probe},
		{"allow API defaults to change on update", probe, true, types.ObjectUnknown(ProbingTypes)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prior, planned, configured := baseline, baseline, baseline
			prior.PrivateAppProbing = tc.previous
			planned.PrivateAppProbing = types.ObjectUnknown(ProbingTypes)
			// Other omitted computed fields can also be unknown before their modifiers run.
			planned.PublishedAppDomain = types.ObjectUnknown(PublishedAppDomainTypes)
			planned.ProtocolPorts = types.SetUnknown(types.ObjectType{AttrTypes: ProtocolPortTypes})
			if tc.change {
				planned.Name = types.StringValue("changed")
				configured.Name = planned.Name
			}
			raw := func(m Model) tftypes.Value {
				s := tfsdk.State{Schema: schemaResp.Schema}
				if d := s.Set(ctx, &m); d.HasError() {
					t.Fatal(d)
				}
				return s.Raw
			}
			req := planmodifier.ObjectRequest{
				ConfigValue: configured.PrivateAppProbing, StateValue: tc.previous, PlanValue: planned.PrivateAppProbing,
				Plan:   tfsdk.Plan{Schema: schemaResp.Schema, Raw: raw(planned)},
				State:  tfsdk.State{Schema: schemaResp.Schema, Raw: raw(prior)},
				Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: raw(configured)},
			}
			resp := &planmodifier.ObjectResponse{PlanValue: req.PlanValue}
			probingDefaultsModifier{}.PlanModifyObject(ctx, req, resp)
			if resp.Diagnostics.HasError() {
				t.Fatal(resp.Diagnostics)
			}
			if !resp.PlanValue.Equal(tc.want) {
				t.Fatalf("unexpected probing plan: %s", resp.PlanValue)
			}
		})
	}
}
