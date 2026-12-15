package ifrule

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/require"

	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/idname"
)

func TestInternetFirewallActionSchema(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	var schemaResponse resource.SchemaResponse
	NewInternetFwRuleResource().Schema(ctx, resource.SchemaRequest{}, &schemaResponse)
	require.False(t, schemaResponse.Diagnostics.HasError(), "%v", schemaResponse.Diagnostics)
	actionPath := path.Root("rule").AtName("action")
	attribute, diags := schemaResponse.Schema.AttributeAtPath(ctx, actionPath)
	require.False(t, diags.HasError(), "%v", diags)
	action := attribute.(schema.StringAttribute)
	require.NotEmpty(t, action.Validators)
	for _, tc := range []struct {
		name      string
		value     types.String
		wantError bool
	}{
		{name: "ALLOW", value: types.StringValue("ALLOW")},
		{name: "BLOCK", value: types.StringValue("BLOCK")},
		{name: "PROMPT", value: types.StringValue("PROMPT")},
		{name: "RBI", value: types.StringValue("RBI")},
		{name: "CAPTIVE_PORTAL", value: types.StringValue("CAPTIVE_PORTAL")},
		{name: "SUB_POLICY", value: types.StringValue("SUB_POLICY"), wantError: true},
		{name: "invalid", value: types.StringValue("INVALID"), wantError: true},
		{name: "empty", value: types.StringValue(""), wantError: true},
		{name: "null", value: types.StringNull()},
		{name: "unknown", value: types.StringUnknown()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var response validator.StringResponse
			for _, v := range action.Validators {
				v.ValidateString(t.Context(), validator.StringRequest{
					Path: actionPath, ConfigValue: tc.value,
				}, &response)
			}
			require.Equal(t, tc.wantError, response.Diagnostics.HasError(), "%v", response.Diagnostics)
		})
	}
}

func TestInternetFirewallDestinationCategoryOrGroup(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s := GetInternetFwRuleSchema(ctx, t)
	rule := s.Attributes["rule"].(schema.SingleNestedAttribute)
	exception := rule.Attributes["exceptions"].(schema.SetNestedAttribute)
	for _, test := range []struct {
		name        string
		destination schema.SingleNestedAttribute
	}{
		{name: "rule", destination: rule.Attributes["destination"].(schema.SingleNestedAttribute)},
		{name: "exception", destination: exception.NestedObject.Attributes["destination"].(schema.SingleNestedAttribute)},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			category := test.destination.Attributes["custom_category"].(schema.SetNestedAttribute)
			require.Equal(t, "Use 'group' instead", category.DeprecationMessage)
			group := test.destination.Attributes["group"].(schema.SetNestedAttribute)
			require.True(t, group.Optional && group.Computed)
			require.NotEmpty(t, group.PlanModifiers)
			require.Equal(t, types.SetType{ElemType: idname.RefObjectType}, group.GetType())
			mapped := test.destination.Attributes["mapped_groups"].(schema.SetNestedAttribute)
			require.True(t, mapped.Computed)
			require.False(t, mapped.Optional || mapped.Required)
			require.Equal(t, types.SetType{ElemType: idname.RefObjectType}, mapped.GetType())
			for _, tc := range []struct {
				name            string
				category, group types.Set
				conflict        bool
			}{
				{name: "empty", category: types.SetNull(idname.RefObjectType), group: emptyDestinationRefs(t)},
				{name: "category", category: knownDestinationRefs(t), group: emptyDestinationRefs(t)},
				{name: "group", category: emptyDestinationRefs(t), group: knownDestinationRefs(t)},
				{name: "unknown", category: types.SetUnknown(idname.RefObjectType), group: knownDestinationRefs(t)},
				{name: "both", category: knownDestinationRefs(t), group: knownDestinationRefs(t), conflict: true},
			} {
				t.Run(tc.name, func(t *testing.T) {
					t.Parallel()
					attrs := emptyIfwDestinationObject().Attributes()
					attrs["custom_category"], attrs["group"] = tc.category, tc.group
					var resp validator.ObjectResponse
					for _, v := range test.destination.Validators {
						v.ValidateObject(ctx, validator.ObjectRequest{
							ConfigValue: types.ObjectValueMust(IfwDestAttrTypes, attrs),
						}, &resp)
					}
					require.Equal(t, tc.conflict, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
				})
			}
		})
	}
}

func knownDestinationRefs(t *testing.T) types.Set {
	t.Helper()
	return destinationWithRefs(t, "group", idname.Ref{ID: types.StringValue("ref-123")}).Attributes()["group"].(types.Set)
}

func emptyDestinationRefs(t *testing.T) types.Set {
	t.Helper()
	return destinationWithRefs(t, "group").Attributes()["group"].(types.Set)
}
