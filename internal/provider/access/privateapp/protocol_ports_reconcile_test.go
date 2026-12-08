package privateapp

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// makeProtocolPort builds a single protocol_ports object (ports only, no range).
func makeProtocolPort(ctx context.Context, t *testing.T, proto string, ports []int64) types.Object {
	t.Helper()

	portSet := types.SetNull(types.Int64Type)
	if ports != nil {
		vals := make([]types.Int64, 0, len(ports))
		for _, p := range ports {
			vals = append(vals, types.Int64Value(p))
		}
		s, d := types.SetValueFrom(ctx, types.Int64Type, vals)
		if d.HasError() {
			t.Fatalf("building port set: %+v", d)
		}
		portSet = s
	}

	obj, d := types.ObjectValueFrom(ctx, ProtocolPortTypes, ProtocolPort{
		PortRange: types.ObjectNull(PortRangeTypes),
		Ports:     portSet,
		Protocol:  types.StringValue(proto),
	})
	if d.HasError() {
		t.Fatalf("building protocol port object: %+v", d)
	}
	return obj
}

func makeProtocolPortsSet(ctx context.Context, t *testing.T, objs ...types.Object) types.Set {
	t.Helper()

	s, d := types.SetValueFrom(ctx, types.ObjectType{AttrTypes: ProtocolPortTypes}, objs)
	if d.HasError() {
		t.Fatalf("building protocol ports set: %+v", d)
	}
	return s
}

// TestReconcileProtocolPortsKeepsGroupedWhenEquivalent is the regression test
// for the "inconsistent result after apply" bug: the API flattens a grouped
// multi-port entry into one entry per port, which must not replace the author's
// grouped representation when the two are semantically equal.
func TestReconcileProtocolPortsKeepsGroupedWhenEquivalent(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	reference := makeProtocolPortsSet(ctx, t,
		makeProtocolPort(ctx, t, "TCP", []int64{443, 8443}),
	)
	apiFlattened := makeProtocolPortsSet(ctx, t,
		makeProtocolPort(ctx, t, "TCP", []int64{443}),
		makeProtocolPort(ctx, t, "TCP", []int64{8443}),
	)

	var diags diag.Diagnostics
	got := reconcileProtocolPorts(ctx, apiFlattened, reference, &diags)
	if diags.HasError() {
		t.Fatalf("unexpected diagnostics: %+v", diags)
	}
	if !got.Equal(reference) {
		t.Fatalf("expected reconciled set to equal the grouped reference\n got: %s\nwant: %s", got, reference)
	}
}

func TestReconcileProtocolPortsUsesAPIWhenDifferent(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	reference := makeProtocolPortsSet(ctx, t,
		makeProtocolPort(ctx, t, "TCP", []int64{443}),
	)
	apiSet := makeProtocolPortsSet(ctx, t,
		makeProtocolPort(ctx, t, "TCP", []int64{443, 8443}),
	)

	var diags diag.Diagnostics
	got := reconcileProtocolPorts(ctx, apiSet, reference, &diags)
	if diags.HasError() {
		t.Fatalf("unexpected diagnostics: %+v", diags)
	}
	if !got.Equal(apiSet) {
		t.Fatalf("expected reconciled set to equal the API set on real drift\n got: %s\nwant: %s", got, apiSet)
	}
}

func TestReconcileProtocolPortsNilReferenceReturnsAPI(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	apiSet := makeProtocolPortsSet(ctx, t,
		makeProtocolPort(ctx, t, "TCP", []int64{443}),
	)
	reference := types.SetNull(types.ObjectType{AttrTypes: ProtocolPortTypes})

	var diags diag.Diagnostics
	got := reconcileProtocolPorts(ctx, apiSet, reference, &diags)
	if diags.HasError() {
		t.Fatalf("unexpected diagnostics: %+v", diags)
	}
	if !got.Equal(apiSet) {
		t.Fatalf("expected API set when reference is null\n got: %s\nwant: %s", got, apiSet)
	}
}
