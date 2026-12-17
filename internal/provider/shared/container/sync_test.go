package container

import (
	"context"
	"encoding/base64"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/require"

	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/idname"
)

func TestDecodeMembers(t *testing.T) {
	valid := func(s string) bool { return s == "a" || s == "b" }
	for _, text := range []string{"a\nb", ""} {
		var d diag.Diagnostics
		got := DecodeMembers(base64.StdEncoding.EncodeToString([]byte(text)), valid, &d)
		require.False(t, d.HasError())
		require.NotNil(t, got)
	}
	for _, text := range []string{"a\na", "invalid", "\xff"} {
		var d diag.Diagnostics
		require.Nil(t, DecodeMembers(base64.StdEncoding.EncodeToString([]byte(text)), valid, &d))
		require.True(t, d.HasError())
	}
}
func TestURLValidation(t *testing.T) {
	require.True(t, ValidURL("https://example.com/list.csv"))
	for _, url := range []string{"http://example.com", "https://user:pass@example.com", "https:///x", "https://example.com/#fragment"} {
		require.False(t, ValidURL(url))
	}
	require.True(t, ValidInterval(1))
	require.False(t, ValidInterval(0))
	require.False(t, ValidInterval(2147483648))
	var d diag.Diagnostics
	require.Nil(t, BuildSync(types.StringNull(), types.ObjectNull(SyncAttributeTypes), &d))
	require.True(t, d.HasError())
}

// TestBuildSyncRequiresNotification pins the Cato API contract: a URL-synced
// container must carry at least one notification destination. The API rejects an
// empty set with "At least one notification method must be provided", so BuildSync
// must fail fast (nil + diagnostic) on absent/null/unknown/all-empty notifications
// and succeed only when a destination is present.
func TestBuildSyncRequiresNotification(t *testing.T) {
	syncWith := func(notifications attr.Value) types.Object {
		return types.ObjectValueMust(SyncAttributeTypes, map[string]attr.Value{
			"notifications": notifications,
			"time_interval": types.Int64Value(1),
			"time_unit":     types.StringValue("HOUR"),
			"url":           types.StringValue("https://example.com/list.csv"),
		})
	}
	emptySet := types.SetValueMust(ReferenceType, []attr.Value{})
	allEmpty := types.ObjectValueMust(NotificationAttributeTypes, map[string]attr.Value{
		"mailing_list": emptySet, "subscription_group": emptySet, "webhook": emptySet,
	})

	rejected := map[string]types.Object{
		"null notifications":     syncWith(types.ObjectNull(NotificationAttributeTypes)),
		"unknown notifications":  syncWith(types.ObjectUnknown(NotificationAttributeTypes)),
		"all-empty notification": syncWith(allEmpty),
	}
	for name, sync := range rejected {
		t.Run(name, func(t *testing.T) {
			var d diag.Diagnostics
			require.Nil(t, BuildSync(types.StringValue("CSV"), sync, &d))
			require.True(t, d.HasError(), "expected a missing-notification diagnostic")
		})
	}

	t.Run("one mailing list succeeds", func(t *testing.T) {
		ref := types.ObjectValueMust(idname.RefAttrTypes, map[string]attr.Value{
			"id": types.StringNull(), "name": types.StringValue("All Admins"),
		})
		withRef := types.ObjectValueMust(NotificationAttributeTypes, map[string]attr.Value{
			"mailing_list":       types.SetValueMust(ReferenceType, []attr.Value{ref}),
			"subscription_group": emptySet,
			"webhook":            emptySet,
		})
		var d diag.Diagnostics
		got := BuildSync(types.StringValue("CSV"), syncWith(withRef), &d)
		require.False(t, d.HasError(), "unexpected diagnostics: %+v", d)
		require.NotNil(t, got)
		require.Len(t, got.Notifications.MailingList, 1)
		require.Equal(t, "https://example.com/list.csv", got.URL)
	})
}

func TestNormalizeComputedReferences(t *testing.T) {
	value := types.ObjectValueMust(map[string]attr.Type{"ref": types.StringType}, map[string]attr.Value{"ref": types.StringUnknown()})
	result := NormalizeObject(value)
	require.False(t, result.Attributes()["ref"].IsUnknown())
	require.Equal(t, "", result.Attributes()["ref"].(types.String).ValueString())
	var d diag.Diagnostics
	set := ReferenceSet(types.SetUnknown(ReferenceType), &d)
	require.Empty(t, set)
	require.True(t, d.HasError())
	d = nil
	ParseSync(context.Background(), nil, &d)
	require.True(t, d.HasError())
}

func TestValidateSyncDataNotificationsRejectsUnexpectedShape(t *testing.T) {
	t.Parallel()

	syncPath := path.Root("sync_data")
	emptySet := types.SetValueMust(ReferenceType, nil)
	for _, tc := range []struct {
		name     string
		syncData types.Object
	}{
		{
			"missing notifications",
			types.ObjectValueMust(map[string]attr.Type{"url": types.StringType},
				map[string]attr.Value{"url": types.StringValue("https://example.com/list.csv")}),
		},
		{
			"notifications is not an object",
			types.ObjectValueMust(map[string]attr.Type{"notifications": types.StringType},
				map[string]attr.Value{"notifications": types.StringValue("webhook")}),
		},
		{
			"destination is not a set",
			types.ObjectValueMust(
				map[string]attr.Type{"notifications": types.ObjectType{AttrTypes: map[string]attr.Type{
					"mailing_list": types.SetType{ElemType: ReferenceType},
					"webhook":      types.StringType,
				}}},
				map[string]attr.Value{"notifications": types.ObjectValueMust(
					map[string]attr.Type{"mailing_list": types.SetType{ElemType: ReferenceType}, "webhook": types.StringType},
					map[string]attr.Value{"mailing_list": emptySet, "webhook": types.StringValue("w1")},
				)},
			),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var d diag.Diagnostics
			require.NotPanics(t, func() { ValidateSyncDataNotifications(tc.syncData, syncPath, &d) })
			require.Len(t, d, 1)
			require.True(t, d.HasError())
			require.Equal(t, syncPath.AtName("notifications"), d[0].(diag.DiagnosticWithPath).Path())
		})
	}
}
