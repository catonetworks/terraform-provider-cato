package idname

import (
	"context"
	"fmt"

	cato_models "github.com/catonetworks/cato-go-sdk/models"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"

	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/utils"
)

type idRefTypes interface {
	~struct {
		ID   string `json:"id" graphql:"id"`
		Name string `json:"name" graphql:"name"`
	}
}

type idRefInputs interface {
	~struct {
		By    cato_models.ObjectRefBy `json:"by"`
		Input string                  `json:"input"`
	}
}

// ParseIDName parses the ID reference object for the given type T and returns a Terraform Object value
func ParseIDName[T idRefTypes](ctx context.Context, ref T, diags *diag.Diagnostics) types.Object {
	type idn struct {
		ID   string `json:"id" tfsdk:"id"`
		Name string `json:"name" tfsdk:"name"`
	}

	// make IDNameRefModel Object
	obj, valueDiag := types.ObjectValueFrom(ctx, RefAttrTypes, idn(ref))
	if utils.CheckErr(diags, valueDiag) {
		return types.ObjectNull(RefAttrTypes)
	}
	return obj
}

// ParseIDNameFields projects a reference with additional metadata onto the Terraform ID/name object.
func ParseIDNameFields(ctx context.Context, id, name string, diags *diag.Diagnostics) types.Object {
	ref := struct {
		ID   string `json:"id" graphql:"id"`
		Name string `json:"name" graphql:"name"`
	}{ID: id, Name: name}
	return ParseIDName(ctx, ref, diags)
}

// ParseIDNameSet parses a set of ID reference objects for the given type T and returns a types.Set of Terraform Object values
func ParseIDNameSet[T idRefTypes](ctx context.Context, items []*T, diags *diag.Diagnostics) types.Set {
	type idn struct{ ID, Name string }

	// null value
	if items == nil {
		items = []*T{}
	}

	seen := make(map[string]struct{})

	refObjects := make([]attr.Value, 0, len(items))
	for _, i := range items {
		if i == nil {
			continue
		}
		// make IDNameRefModel struct
		val := idn(*i)
		if _, ok := seen[val.ID]; ok {
			diags.AddWarning("Duplicate Set Element", fmt.Sprintf("Set element with id=%s, name=%s", val.ID, val.Name))
			continue
		}
		seen[val.ID] = struct{}{}
		ref := Ref{ID: types.StringValue(val.ID), Name: types.StringValue(val.Name)}
		// make IDNameRefModel Object
		obj, valueDiag := types.ObjectValueFrom(ctx, RefAttrTypes, ref)
		if utils.CheckErr(diags, valueDiag) {
			return types.SetNull(types.ObjectType{AttrTypes: RefAttrTypes})
		}
		// append to Object slice
		refObjects = append(refObjects, obj)
	}
	// make Set value
	setValues, valueDiag := types.SetValue(types.ObjectType{AttrTypes: RefAttrTypes}, refObjects)
	diags.Append(valueDiag...)

	return setValues
}

// ParseIDNameList parses a slice of ID reference objects for the given type T and returns a Terraform List value
func ParseIDNameList[T idRefTypes](ctx context.Context, items []*T, diags *diag.Diagnostics) types.List {
	type idn struct{ ID, Name string }

	// null value
	if items == nil {
		return types.ListNull(types.ObjectType{AttrTypes: RefAttrTypes})
	}

	refObjects := make([]attr.Value, 0, len(items))
	for _, i := range items {
		if i == nil {
			continue
		}
		// make IDNameRefModel struct
		val := idn(*i)
		ref := Ref{ID: types.StringValue(val.ID), Name: types.StringValue(val.Name)}
		// make IDNameRefModel Object
		obj, valueDiag := types.ObjectValueFrom(ctx, RefAttrTypes, ref)
		if utils.CheckErr(diags, valueDiag) {
			return types.ListNull(types.ObjectType{AttrTypes: RefAttrTypes})
		}
		// append to Object slice
		refObjects = append(refObjects, obj)
	}
	// make List value
	list, valueDiag := types.ListValue(types.ObjectType{AttrTypes: RefAttrTypes}, refObjects)
	diags.Append(valueDiag...)

	return list
}

func PrepareIDName[T idRefInputs](ctx context.Context, tfObj types.Object, diags *diag.Diagnostics) (sdkRef *T) {
	refBy, refInput, isSet := prepareIDName(ctx, tfObj, diags)
	if !isSet {
		return nil
	}
	return &T{By: refBy, Input: refInput}
}

// PrepareIDNameSet always returns a non-nil slice, including for null/unknown sets and conversion errors.
func PrepareIDNameSet[T idRefInputs](ctx context.Context, tfSet types.Set, diags *diag.Diagnostics) (sdkList []*T) {
	if !utils.HasValue(tfSet) {
		return []*T{}
	}

	sdkList = make([]*T, 0, len(tfSet.Elements()))
	for _, idName := range tfSet.Elements() {
		refBy, refInput, isSet := prepareIDName(ctx, idName.(types.Object), diags)
		if diags.HasError() {
			return []*T{}
		}
		if isSet {
			sdkList = append(sdkList, &T{By: refBy, Input: refInput})
		}
	}
	return sdkList
}

// PrepareIDNameList is the types.List counterpart of PrepareIDNameSet. It always returns a
// non-nil slice, including for null/unknown lists and conversion errors. Ref collections that
// accept name-only references (Computed id -> Unknown at plan) must be modeled as List rather
// than Set: Terraform correlates List elements by index, so an Unknown nested value resolves
// cleanly after apply, whereas a Set element containing an Unknown cannot be correlated
// ("Provider produced inconsistent result after apply").
func PrepareIDNameList[T idRefInputs](ctx context.Context, tfList types.List, diags *diag.Diagnostics) (sdkList []*T) {
	if !utils.HasValue(tfList) {
		return []*T{}
	}

	sdkList = make([]*T, 0, len(tfList.Elements()))
	for _, idName := range tfList.Elements() {
		refBy, refInput, isSet := prepareIDName(ctx, idName.(types.Object), diags)
		if diags.HasError() {
			return []*T{}
		}
		if isSet {
			sdkList = append(sdkList, &T{By: refBy, Input: refInput})
		}
	}
	return sdkList
}

// prepareIDName prepares the id and name input for the Cato API
// on error it sets the diagnostics error
func prepareIDName(ctx context.Context, idName types.Object, diags *diag.Diagnostics,
) (by cato_models.ObjectRefBy, input string, isSet bool) {
	var tfIDName Ref
	if idName.IsNull() {
		return by, input, false
	}
	if idName.IsUnknown() {
		diags.AddError("Invalid ID/name reference", "Each reference must contain a known, non-empty ID or name.")
		return by, input, false
	}
	if utils.CheckErr(diags, idName.As(ctx, &tfIDName, basetypes.ObjectAsOptions{})) {
		return by, input, false
	}

	// ref by ID
	if utils.HasValue(tfIDName.ID) && tfIDName.ID.ValueString() != "" {
		return cato_models.ObjectRefByID, tfIDName.ID.ValueString(), true
	}

	// ref by Name
	if utils.HasValue(tfIDName.Name) && tfIDName.Name.ValueString() != "" {
		return cato_models.ObjectRefByName, tfIDName.Name.ValueString(), true
	}

	diags.AddError("Invalid ID/name reference", "Each reference must contain a known, non-empty ID or name.")
	return by, input, false
}
