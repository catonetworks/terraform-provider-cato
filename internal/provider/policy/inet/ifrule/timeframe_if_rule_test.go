package ifrule

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/require"

	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/policyschedule"
)

func TestReconcileIfwTimeframe(t *testing.T) {
	ctx := context.Background()
	frame := func(from string) types.Object {
		return types.ObjectValueMust(policyschedule.CustomTimeframeAttrTypes, map[string]attr.Value{
			"from": types.StringValue(from), "to": types.StringValue("2026-02-20T03:04:00Z"),
		})
	}
	schedule := func(reference types.Object) types.Object {
		return types.ObjectValueMust(policyschedule.ScheduleAttrTypes, map[string]attr.Value{
			"active_on": types.StringValue("ALWAYS"), "custom_timeframe": reference,
			"custom_recurring": types.ObjectNull(policyschedule.FromToDaysAttrTypes),
		})
	}
	for _, tc := range []struct{ name, actual, prior, want string }{
		{"timezone omitted by API", "2026-02-20T01:02:00.000", "2026-02-20T01:02:00Z", "2026-02-20T01:02:00Z"},
		{"configured offset preserved", "2026-02-20T01:02:00.000", "2026-02-20T03:02:00+02:00", "2026-02-20T03:02:00+02:00"},
		{"fractional drift remains visible", "2026-02-20T01:02:00.123", "2026-02-20T01:02:00Z", "2026-02-20T01:02:00.123Z"},
		{"real drift remains visible", "2026-02-21T01:02:00.000", "2026-02-20T01:02:00Z", "2026-02-21T01:02:00Z"},
		{"malformed response remains visible", "invalid", "2026-02-20T01:02:00Z", "invalid"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			actual := reconcileIfwTimeframe(ctx, frame(tc.actual), schedule(frame(tc.prior)))
			require.Equal(t, types.StringValue(tc.want), actual.Attributes()["from"])
		})
	}
	imported := reconcileIfwTimeframe(ctx, frame("2026-02-20T01:02:00.000"), types.ObjectNull(policyschedule.ScheduleAttrTypes))
	require.Equal(t, types.StringValue("2026-02-20T01:02:00Z"), imported.Attributes()["from"])
	missing := types.ObjectNull(policyschedule.CustomTimeframeAttrTypes)
	require.Equal(t, missing, reconcileIfwTimeframe(ctx, missing, schedule(frame("2026-02-20T01:02:00Z"))))
}
