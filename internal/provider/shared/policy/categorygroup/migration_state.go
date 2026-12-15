package categorygroup

import (
	"context"
	"encoding/json"

	cato_models "github.com/catonetworks/cato-go-sdk/models"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// MigrationMappings keeps the category-to-group association that the mapped_groups set cannot represent.
type MigrationMappings map[string]string

const MigrationMappingsKey = "category_group_ids"

type migrationStateWriter interface {
	SetKey(context.Context, string, []byte) diag.Diagnostics
}

// SaveMigrationMappings writes the pairs for the rule criteria and exceptions represented in state.
func (m Mapping) SaveMigrationMappings(
	ctx context.Context, state tfsdk.State, field string, private migrationStateWriter, diags *diag.Diagnostics,
) {
	var rule types.Object
	if m != nil && !diags.HasError() {
		diags.Append(state.GetAttribute(ctx, path.Root("rule"), &rule)...)
	}
	m.SaveRuleMigrationMappings(ctx, rule, field, private, diags)
}

// SaveRuleMigrationMappings records mappings from a rule whose criteria were extracted from a typed block.
func (m Mapping) SaveRuleMigrationMappings(
	ctx context.Context, rule types.Object, field string, private migrationStateWriter, diags *diag.Diagnostics,
) {
	if diags.HasError() {
		return
	}
	var data []byte
	if m != nil {
		ids := make(MigrationMappings)
		m.addMigrationMappings(ids, rule, field)
		exceptions, _ := rule.Attributes()["exceptions"].(types.Set)
		for _, exception := range exceptions.Elements() {
			m.addMigrationMappings(ids, exception.(types.Object), field)
		}
		if len(ids) > 0 {
			var err error
			data, err = json.Marshal(ids)
			if err != nil {
				diags.AddError("Cannot save category group mappings", err.Error())
				return
			}
		}
	}
	diags.Append(private.SetKey(ctx, MigrationMappingsKey, data)...)
}

func (m Mapping) addMigrationMappings(ids MigrationMappings, rule types.Object, field string) {
	criteria, _ := rule.Attributes()[field].(types.Object)
	if !HasReferences(criteria, "mapped_groups") {
		return
	}
	categories, _ := criteria.Attributes()["custom_category"].(types.Set)
	for _, value := range categories.Elements() {
		ref := value.(types.Object).Attributes()
		id, _ := ref["id"].(types.String)
		name, _ := ref["name"].(types.String)
		groupID := m.groupIDForCategory(cato_models.ObjectRefByID, id.ValueString())
		if groupID == "" {
			continue
		}
		ids["id:"+id.ValueString()] = groupID
		if m.groupIDForCategory(cato_models.ObjectRefByName, name.ValueString()) == groupID {
			ids["name:"+name.ValueString()] = groupID
		}
	}
}
