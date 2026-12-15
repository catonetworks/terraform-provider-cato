package categorygroup

import (
	"testing"

	cato_models "github.com/catonetworks/cato-go-sdk/models"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/require"

	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/idname"
)

func TestStateReferencesPreservesSelectedCategories(t *testing.T) {
	t.Parallel()
	mapping := Mapping{
		{CustomCategoryID: "other", CustomCategoryName: "Other", GroupID: "shared", GroupAvailable: true},
		{CustomCategoryID: "one", CustomCategoryName: "One", GroupID: "shared", GroupAvailable: true},
		{CustomCategoryID: "two", CustomCategoryName: "Two", GroupID: "shared", GroupAvailable: true},
		{CustomCategoryID: "unconfigured", CustomCategoryName: "Unconfigured", GroupID: "external", GroupAvailable: true},
	}
	requested := testReferences(t, idname.Ref{ID: types.StringValue("one")}, idname.Ref{Name: types.StringValue("Two")})
	groups := testReferences(t, testReference("shared", "Shared"), testReference("external", "Added outside Terraform"))
	var diags diag.Diagnostics
	categories, direct, mapped := mapping.StateReferences(t.Context(), requested, testReferences(t), groups, &diags)
	require.Empty(t, diags)
	require.True(t, categories.Equal(testReferences(t, testReference("one", "One"), testReference("two", "Two"))), "%v", categories)
	require.True(t, direct.Equal(testReferences(t, testReference("external", "Added outside Terraform"))), "%v", direct)
	require.True(t, mapped.Equal(testReferences(t, testReference("shared", "Shared"))), "%v", mapped)
}

func TestGroupInputsDeduplicateCategoriesMappedToSameGroup(t *testing.T) {
	t.Parallel()
	mapping := Mapping{
		{CustomCategoryID: "one", CustomCategoryName: "One", GroupID: "shared", GroupName: new("Shared"), GroupAvailable: true},
		{CustomCategoryID: "two", CustomCategoryName: "Two", GroupID: "shared", GroupName: new("Shared"), GroupAvailable: true},
	}
	var diags diag.Diagnostics
	groups := mapping.GroupInputs([]*cato_models.CustomCategoryRefInput{
		{By: cato_models.ObjectRefByName, Input: "One"},
		{By: cato_models.ObjectRefByID, Input: "two"},
	}, "rule.application.custom_category", &diags)
	require.Empty(t, diags)
	require.Equal(t, []*cato_models.GroupRefInput{{By: cato_models.ObjectRefByName, Input: "Shared"}}, groups)
}

func TestGroupInputsRejectAmbiguousCategoryName(t *testing.T) {
	t.Parallel()
	mapping := Mapping{
		{CustomCategoryID: "one", CustomCategoryName: "Duplicate", GroupID: "shared", GroupAvailable: true},
		{CustomCategoryID: "two", CustomCategoryName: "Duplicate", GroupID: "shared", GroupAvailable: true},
	}
	var diags diag.Diagnostics
	groups := mapping.GroupInputs([]*cato_models.CustomCategoryRefInput{
		{By: cato_models.ObjectRefByName, Input: "Duplicate"},
	}, "rule.application.custom_category", &diags)
	require.Empty(t, groups)
	require.True(t, diags.HasError())
}

func TestMutationReferencesClearLegacyCategories(t *testing.T) {
	t.Parallel()
	prior := types.ObjectValueMust(map[string]attr.Type{
		"custom_category": types.SetType{ElemType: idname.RefObjectType},
	}, map[string]attr.Value{"custom_category": testReferences(t, testReference("old-category", "Old"))})
	var diags diag.Diagnostics
	var mapping Mapping
	categories, groups := mapping.MutationReferences(t.Context(), testReferences(t), testReferences(t), prior, "application", &diags)
	require.Empty(t, diags)
	require.Equal(t, []*cato_models.CustomCategoryRefInput{}, categories)
	require.Nil(t, groups)
}

func testReference(id, name string) idname.Ref {
	return idname.Ref{ID: types.StringValue(id), Name: types.StringValue(name)}
}

func testReferences(t *testing.T, refs ...idname.Ref) types.Set {
	t.Helper()
	set, diags := types.SetValueFrom(t.Context(), idname.RefObjectType, refs)
	require.Empty(t, diags)
	return set
}

func TestMutationReferencesClearCategoriesReplacedByGroups(t *testing.T) {
	t.Parallel()
	prior := types.ObjectValueMust(map[string]attr.Type{
		"custom_category": types.SetType{ElemType: idname.RefObjectType},
	}, map[string]attr.Value{"custom_category": testReferences(t, testReference("old-category", "Old"))})
	for name, mapping := range map[string]Mapping{
		"older account":  nil,
		"mapped account": {{CustomCategoryID: "old-category", CustomCategoryName: "Old", GroupID: "old-group", GroupAvailable: true}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var diags diag.Diagnostics
			categories, groups := mapping.MutationReferences(t.Context(), testReferences(t),
				testReferences(t, idname.Ref{ID: types.StringValue("new-group")}), prior, "application", &diags)
			require.Empty(t, diags)
			require.Equal(t, []*cato_models.CustomCategoryRefInput{}, categories)
			require.Equal(t, []*cato_models.GroupRefInput{{By: cato_models.ObjectRefByID, Input: "new-group"}}, groups)
		})
	}
}

func TestMutationReferencesClearStoredCategoriesWhenMapped(t *testing.T) {
	t.Parallel()
	mapping := Mapping{{CustomCategoryID: "old-category", CustomCategoryName: "Old", GroupID: "old-group", GroupAvailable: true}}
	configured := testReferences(t, idname.Ref{ID: types.StringValue("old-category")})
	for name, prior := range map[string]types.Object{
		"create":                     types.ObjectNull(map[string]attr.Type{"custom_category": types.SetType{ElemType: idname.RefObjectType}}),
		"update with prior category": types.ObjectValueMust(map[string]attr.Type{"custom_category": types.SetType{ElemType: idname.RefObjectType}}, map[string]attr.Value{"custom_category": configured}),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var diags diag.Diagnostics
			categories, groups := mapping.MutationReferences(t.Context(), configured, testReferences(t), prior, "application", &diags)
			require.Empty(t, diags)
			require.Equal(t, []*cato_models.GroupRefInput{{By: cato_models.ObjectRefByID, Input: "old-group"}}, groups)
			if prior.IsNull() {
				require.Nil(t, categories)
			} else {
				require.Equal(t, []*cato_models.CustomCategoryRefInput{}, categories)
			}
		})
	}
}
