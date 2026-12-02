package group

import (
	"context"
	"testing"

	cato_models "github.com/catonetworks/cato-go-sdk/models"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/require"

	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/groupmembers"
)

func TestGroupContentMemberInputs(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	members, diagnostics := types.SetValueFrom(ctx, groupmembers.MemberObjectType, []groupmembers.Member{
		{Type: types.StringValue("DOMAIN"), Name: types.StringValue("example.org"), ID: types.StringValue("generated-domain-id")},
		{Type: types.StringValue("FQDN"), Name: types.StringValue("app.example.org"), ID: types.StringUnknown()},
		{Type: types.StringValue("APPLICATION"), ID: types.StringValue("app-id")},
		{Type: types.StringValue("APPLICATION_CATEGORY"), ID: types.StringValue("category-id")},
		{Type: types.StringValue("CUSTOM_APPLICATION"), ID: types.StringValue("custom-app-id")},
		{Type: types.StringValue("SERVICE"), Name: types.StringValue("HTTPS")},
	})
	require.False(t, diagnostics.HasError(), "%v", diagnostics)
	plan := Group{ID: types.StringValue("group-id"), Name: types.StringValue("content"), Members: members}
	want := []*cato_models.GroupMemberRefTypedInput{
		{Type: "DOMAIN", By: cato_models.ObjectRefByName, Input: "example.org"},
		{Type: "FQDN", By: cato_models.ObjectRefByName, Input: "app.example.org"},
		{Type: "APPLICATION", By: cato_models.ObjectRefByID, Input: "app-id"},
		{Type: "APPLICATION_CATEGORY", By: cato_models.ObjectRefByID, Input: "category-id"},
		{Type: "CUSTOM_APPLICATION", By: cato_models.ObjectRefByID, Input: "custom-app-id"},
		{Type: "SERVICE", By: cato_models.ObjectRefByName, Input: "HTTPS"},
	}
	var prior diag.Diagnostics
	create := convertCreateInput(ctx, plan, &prior, &diagnostics)
	require.False(t, diagnostics.HasError(), "%v", diagnostics)
	require.ElementsMatch(t, want, create.Members)

	update := convertUpdateInput(ctx, plan, &prior, plan, &diagnostics)
	require.False(t, diagnostics.HasError(), "%v", diagnostics)
	require.ElementsMatch(t, want, update.Members)
}
