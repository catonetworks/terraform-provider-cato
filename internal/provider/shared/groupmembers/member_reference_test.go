package groupmembers

import (
	"encoding/json"
	"testing"

	cato_models "github.com/catonetworks/cato-go-sdk/models"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/require"

	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/utils"
)

func TestSupportedMemberTypesMatchesSDK(t *testing.T) {
	t.Parallel()
	require.ElementsMatch(t, utils.ToStrings(cato_models.AllGroupMemberRefType), SupportedMemberTypes())
}

func TestContentMemberEnumSerialization(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"APPLICATION", "APPLICATION_CATEGORY", "CUSTOM_APPLICATION", "DOMAIN", "FQDN", "SERVICE"} {
		require.Contains(t, SupportedMemberTypes(), name)
		value := cato_models.GroupMemberRefType(name)
		encoded, err := json.Marshal(value)
		require.NoError(t, err)
		require.JSONEq(t, `"`+name+`"`, string(encoded))
		var decoded cato_models.GroupMemberRefType
		require.NoError(t, json.Unmarshal(encoded, &decoded))
		require.Equal(t, value, decoded)
	}
}

func TestDomainAndFQDNReferencesRequireName(t *testing.T) {
	t.Parallel()
	for _, memberType := range []string{"DOMAIN", "FQDN"} {
		var diagnostics diag.Diagnostics
		ref := MemberReference(Member{
			Type: types.StringValue(memberType),
			ID:   types.StringValue("generated-id"),
			Name: types.StringUnknown(),
		}, &diagnostics)
		require.Nil(t, ref)
		require.True(t, diagnostics.HasError())
		require.Contains(t, diagnostics[0].Detail(), "require a value in 'name'")
	}
}
