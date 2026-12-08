// Package timetypes provides a Terraform custom string type for Cato policy
// timestamps whose semantic equality compares the parsed instant rather than the
// literal spelling. The Cato API is asymmetric about timestamp formatting: it
// requires a Z-qualified value on write (a timezone-less value returns an internal
// server error) but returns a timezone-less millisecond value on read
// (e.g. "2099-12-31T00:00:00.000"). Without instant-based equality a resource that
// stores the read value and compares it against the written/config value drifts on
// every plan. See the linked API bug for the server-side fix.
package timetypes

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/utils"
)

// FlexibleTimestampType is a string type whose semantic equality compares the
// parsed instant, not the literal spelling, so equivalent timestamps
// ("2099-12-31T00:00:00.000" / "...000Z" / "...Z" / offset forms) never produce a
// plan diff. We intentionally do NOT use the strict RFC3339 timetypes from
// terraform-plugin-framework-timetypes because the Cato API returns an offsetless
// value on read, which strict RFC3339 rejects.
type FlexibleTimestampType struct{ basetypes.StringType }

var _ basetypes.StringTypable = FlexibleTimestampType{}

func (t FlexibleTimestampType) String() string { return "timetypes.FlexibleTimestampType" }

func (t FlexibleTimestampType) ValueType(context.Context) attr.Value { return FlexibleTimestamp{} }

func (t FlexibleTimestampType) Equal(o attr.Type) bool {
	other, ok := o.(FlexibleTimestampType)
	if !ok {
		return false
	}
	return t.StringType.Equal(other.StringType)
}

func (t FlexibleTimestampType) ValueFromString(_ context.Context, in basetypes.StringValue) (basetypes.StringValuable, diag.Diagnostics) {
	return FlexibleTimestamp{StringValue: in}, nil
}

func (t FlexibleTimestampType) ValueFromTerraform(ctx context.Context, in tftypes.Value) (attr.Value, error) {
	av, err := t.StringType.ValueFromTerraform(ctx, in)
	if err != nil {
		return nil, err
	}
	sv, ok := av.(basetypes.StringValue)
	if !ok {
		return nil, fmt.Errorf("unexpected value type %T", av)
	}
	return FlexibleTimestamp{StringValue: sv}, nil
}

// FlexibleTimestamp is the value type for FlexibleTimestampType.
type FlexibleTimestamp struct{ basetypes.StringValue }

var _ basetypes.StringValuableWithSemanticEquals = FlexibleTimestamp{}

func (v FlexibleTimestamp) Type(context.Context) attr.Type { return FlexibleTimestampType{} }

func (v FlexibleTimestamp) Equal(o attr.Value) bool {
	other, ok := o.(FlexibleTimestamp)
	if !ok {
		return false
	}
	return v.StringValue.Equal(other.StringValue)
}

// StringSemanticEquals reports equality by parsed instant, regardless of spelling,
// precision, or offset. Null/unknown/unparseable operands defer to the framework's
// default (literal) handling.
func (v FlexibleTimestamp) StringSemanticEquals(_ context.Context, newValuable basetypes.StringValuable) (bool, diag.Diagnostics) {
	var diags diag.Diagnostics
	nv, ok := newValuable.(FlexibleTimestamp)
	if !ok {
		diags.AddError("Semantic Equality Check Error", fmt.Sprintf("expected %T, got %T", v, newValuable))
		return false, diags
	}
	if v.IsNull() || v.IsUnknown() || nv.IsNull() || nv.IsUnknown() {
		return false, diags
	}
	oldT, err := utils.ParseFlexibleTimeString(v.ValueString())
	if err != nil {
		return false, diags
	}
	newT, err := utils.ParseFlexibleTimeString(nv.ValueString())
	if err != nil {
		return false, diags
	}
	return oldT.UTC().Equal(newT.UTC()), diags
}

// NewValue wraps a string in a FlexibleTimestamp.
func NewValue(s string) FlexibleTimestamp {
	return FlexibleTimestamp{StringValue: basetypes.NewStringValue(s)}
}

// NewNull returns a null FlexibleTimestamp.
func NewNull() FlexibleTimestamp {
	return FlexibleTimestamp{StringValue: basetypes.NewStringNull()}
}
