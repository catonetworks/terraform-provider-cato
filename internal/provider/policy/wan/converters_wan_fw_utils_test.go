package wan

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/require"
)

func TestCorrelateWanExceptionsKeepsRenamedExceptionFromResponse(t *testing.T) {
	t.Parallel()
	shape := map[string]attr.Type{"name": types.StringType}
	exceptions := func(name string) types.Set {
		return types.SetValueMust(types.ObjectType{AttrTypes: shape}, []attr.Value{
			types.ObjectValueMust(shape, map[string]attr.Value{"name": types.StringValue(name)}),
		})
	}
	current := exceptions("Renamed outside Terraform")
	correlated := CorrelateWanExceptions(t.Context(), exceptions("Original"), current)
	require.NotNil(t, correlated)
	require.True(t, current.Equal(*correlated))
}
