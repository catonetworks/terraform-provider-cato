package privateapp

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestPrivateAppProbingUpdateOmitsUnconfiguredDefaults(t *testing.T) {
	ctx := context.Background()
	r := &privateAppResource{}
	planned := types.ObjectValueMust(ProbingTypes, map[string]attr.Value{
		"id": types.StringValue("computed-probe"), "type": types.StringValue("ICMP_PING"),
		"interval": types.Int64Value(5), "fault_threshold_down": types.Int64Value(5),
	})
	var d diag.Diagnostics
	got := r.preparePrivateAppProbingUpdate(ctx, planned, types.ObjectNull(ProbingTypes), &d)
	if d.HasError() {
		t.Fatal(d)
	}
	if got != nil {
		t.Fatal("an unrelated app update must not resubmit computed probing defaults")
	}
	got = r.preparePrivateAppProbingUpdate(ctx, planned, planned, &d)
	if d.HasError() {
		t.Fatal(d)
	}
	if got == nil || got.ID == nil || *got.ID != "computed-probe" {
		t.Fatal("configured probing must retain its planned identity")
	}
}
