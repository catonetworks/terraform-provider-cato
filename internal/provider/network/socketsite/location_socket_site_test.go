package socketsite

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestCountryChangeClearsOmittedStateCode(t *testing.T) {
	ctx := context.Background()
	attrTypes := map[string]attr.Type{"country_code": types.StringType, "state_code": types.StringType}
	obj := func(country string, state types.String) types.Object {
		return types.ObjectValueMust(attrTypes, map[string]attr.Value{"country_code": types.StringValue(country), "state_code": state})
	}
	for _, tc := range []struct {
		name, country string
		configured    types.String
		want          types.String
	}{
		{"new country", "FR", types.StringNull(), types.StringNull()},
		{"same country", "US", types.StringNull(), types.StringValue("US-CA")},
		{"explicit state", "FR", types.StringValue("FR-IDF"), types.StringValue("FR-IDF")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			planned := tc.configured
			if planned.IsNull() {
				planned = types.StringValue("US-CA")
			}
			req := planmodifier.ObjectRequest{ConfigValue: obj(tc.country, tc.configured), StateValue: obj("US", types.StringValue("US-CA")), PlanValue: obj(tc.country, planned)}
			resp := &planmodifier.ObjectResponse{PlanValue: req.PlanValue}
			countryStateModifier{}.PlanModifyObject(ctx, req, resp)
			if !resp.PlanValue.Attributes()["state_code"].Equal(tc.want) {
				t.Fatalf("unexpected state code: %s", resp.PlanValue)
			}
		})
	}
}

func TestUpdateLocationClearsNullStateCode(t *testing.T) {
	var d diag.Diagnostics
	// Use the resource schema's complete location type.
	r := &socketSiteResource{}
	location := r.schemaSiteLocation()
	attrTypes := location.GetType().(types.ObjectType).AttrTypes
	attrs := map[string]attr.Value{}
	for name := range attrTypes {
		attrs[name] = types.StringNull()
	}
	attrs["country_code"] = types.StringValue("FR")
	attrs["timezone"] = types.StringValue("Europe/Paris")
	plan := &SocketSite{SiteLocation: types.ObjectValueMust(attrTypes, attrs)}
	input := prepareUpdateSocketSiteGeneralDetailsInput(context.Background(), plan, &d)
	if d.HasError() {
		t.Fatal(d)
	}
	if input.SiteLocation.StateCode == nil || *input.SiteLocation.StateCode != "" {
		t.Fatal("clearing a state must send an explicit empty string")
	}
}
