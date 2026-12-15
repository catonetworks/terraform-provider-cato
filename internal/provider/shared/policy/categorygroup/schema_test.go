package categorygroup

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/require"

	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/idname"
)

func TestApplicationSchemaExclusiveReferences(t *testing.T) {
	t.Parallel()
	application := ApplicationSchema(schema.SingleNestedAttribute{Attributes: map[string]schema.Attribute{
		"custom_category": schema.SetNestedAttribute{Optional: true},
	}})
	require.Equal(t, "Use 'group' instead", application.Attributes["custom_category"].GetDeprecationMessage())
	mapped := application.Attributes["mapped_groups"].(schema.SetNestedAttribute)
	require.True(t, mapped.Computed)
	require.False(t, mapped.Optional || mapped.Required)
	require.Equal(t, types.SetType{ElemType: idname.RefObjectType}, mapped.GetType())
	shape := map[string]attr.Type{
		"group":           types.SetType{ElemType: idname.RefObjectType},
		"custom_category": types.SetType{ElemType: idname.RefObjectType},
	}
	values, diags := types.SetValueFrom(t.Context(), idname.RefObjectType, []idname.Ref{{ID: types.StringValue("id")}})
	require.False(t, diags.HasError(), "%v", diags)

	for _, tc := range []struct {
		name              string
		categories, group types.Set
		conflict          bool
	}{
		{"both configured", values, values, true},
		{"group only", types.SetNull(idname.RefObjectType), values, false},
		{"categories only", values, types.SetValueMust(idname.RefObjectType, nil), false},
		{"unknown group", values, types.SetUnknown(idname.RefObjectType), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var response validator.ObjectResponse
			application.Validators[0].ValidateObject(t.Context(), validator.ObjectRequest{
				Path: path.Root("rule").AtName("application"),
				ConfigValue: types.ObjectValueMust(shape, map[string]attr.Value{
					"custom_category": tc.categories, "group": tc.group,
				}),
			}, &response)
			require.Equal(t, tc.conflict, response.Diagnostics.HasError(), "%v", response.Diagnostics)
		})
	}
}
