package groupmembers

import (
	"context"
	"testing"

	cato_models "github.com/catonetworks/cato-go-sdk/models"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/require"

	sharedmembers "github.com/catonetworks/terraform-provider-cato/internal/provider/shared/groupmembers"
)

func TestGroupMembersContentInputs(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	plan := Members{Members: contentMemberSet(t,
		sharedmembers.Member{Type: types.StringValue("DOMAIN"), Name: types.StringValue("example.org")},
		sharedmembers.Member{Type: types.StringValue("APPLICATION"), ID: types.StringValue("app-id")},
		sharedmembers.Member{Type: types.StringValue("SERVICE"), Name: types.StringValue("HTTPS")},
	)}
	state := Members{Members: contentMemberSet(t,
		sharedmembers.Member{Type: types.StringValue("DOMAIN"), Name: types.StringValue("example.org"), ID: types.StringValue("domain-id")},
		sharedmembers.Member{Type: types.StringValue("FQDN"), Name: types.StringValue("old.example.org"), ID: types.StringValue("fqdn-id")},
		sharedmembers.Member{Type: types.StringValue("APPLICATION"), ID: types.StringValue("app-id"), Name: types.StringValue("app")},
	)}
	domain := &cato_models.GroupMemberRefTypedInput{Type: "DOMAIN", By: cato_models.ObjectRefByName, Input: "example.org"}
	fqdn := &cato_models.GroupMemberRefTypedInput{Type: "FQDN", By: cato_models.ObjectRefByName, Input: "old.example.org"}
	app := &cato_models.GroupMemberRefTypedInput{Type: "APPLICATION", By: cato_models.ObjectRefByID, Input: "app-id"}
	service := &cato_models.GroupMemberRefTypedInput{Type: "SERVICE", By: cato_models.ObjectRefByName, Input: "HTTPS"}

	var prior, diagnostics diag.Diagnostics
	input := convertCreateInput(ctx, &plan, &prior, "group-id", &diagnostics)
	require.False(t, diagnostics.HasError(), "%v", diagnostics)
	require.ElementsMatch(t, []*cato_models.GroupMemberRefTypedInput{domain, app, service}, input.MembersToAdd)

	added, removed := convertUpdateInput(ctx, &plan, &prior, state, "group-id", &diagnostics)
	require.False(t, diagnostics.HasError(), "%v", diagnostics)
	require.Equal(t, []*cato_models.GroupMemberRefTypedInput{service}, added)
	require.Equal(t, []*cato_models.GroupMemberRefTypedInput{fqdn}, removed)

	deleted := convertDeleteInput(ctx, state, &prior, &diagnostics)
	require.False(t, diagnostics.HasError(), "%v", diagnostics)
	require.ElementsMatch(t, []*cato_models.GroupMemberRefTypedInput{domain, fqdn, app}, deleted)
}

func contentMemberSet(t *testing.T, members ...sharedmembers.Member) types.Set {
	t.Helper()
	set, diagnostics := types.SetValueFrom(context.Background(), sharedmembers.MemberObjectType, members)
	require.False(t, diagnostics.HasError(), "%v", diagnostics)
	return set
}
