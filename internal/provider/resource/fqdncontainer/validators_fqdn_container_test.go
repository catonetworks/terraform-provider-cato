package fqdncontainer

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/require"

	containerhelpers "github.com/catonetworks/terraform-provider-cato/internal/provider/shared/container"
)

func TestSyncDataNotificationValidation(t *testing.T) {
	t.Parallel()

	empty := types.SetValueMust(refType, nil)
	first := notificationReference("ref-1")
	one := types.SetValueMust(refType, []attr.Value{first})
	two := types.SetValueMust(refType, []attr.Value{first, notificationReference("ref-2")})
	unknown := types.SetUnknown(refType)
	url := types.StringValue("URL")
	inline := types.StringValue("INLINE")
	allEmpty := syncNotifications(empty, empty, empty)
	syncPath := path.Root("sync_data")
	syncSchema := schemaFor(t).Attributes["sync_data"].(schema.SingleNestedAttribute)
	require.Len(t, syncSchema.Validators, 1)
	require.IsType(t, containerhelpers.SyncDataNotificationsValidator{}, syncSchema.Validators[0])

	for _, tc := range []struct {
		name          string
		mode          types.String
		notifications types.Object
		wantError     bool
	}{
		{"URL with a mailing list", url, syncNotifications(one, empty, empty), false},
		{"URL with a subscription group", url, syncNotifications(empty, one, empty), false},
		{"URL with a webhook", url, syncNotifications(empty, empty, one), false},
		{"URL with no destination", url, allEmpty, true},
		{"URL with null notifications", url, types.ObjectNull(notificationsAttrTypes), true},
		{"URL with two mailing lists", url, syncNotifications(two, empty, empty), true},
		{"URL with a mailing list and a webhook", url, syncNotifications(one, empty, one), true},
		{"URL with unknown notifications", url, types.ObjectUnknown(notificationsAttrTypes), false},
		{"URL with an unknown set", url, syncNotifications(unknown, empty, empty), false},
		{"URL with one known destination and an unknown set", url, syncNotifications(one, unknown, empty), false},
		{"URL with two known destinations and an unknown set", url, syncNotifications(two, unknown, empty), true},
		{"INLINE with empty notifications", inline, allEmpty, false},
		{"INLINE with null notifications", inline, types.ObjectNull(notificationsAttrTypes), false},
		{"INLINE with a mailing list", inline, syncNotifications(one, empty, empty), false},
		{"INLINE with a subscription group", inline, syncNotifications(empty, one, empty), false},
		{"INLINE with a webhook and an unknown set", inline, syncNotifications(unknown, empty, one), false},
		{"INLINE with an unknown set", inline, syncNotifications(empty, unknown, empty), false},
		{"unknown mode", types.StringUnknown(), allEmpty, false},
		{"null mode", types.StringNull(), allEmpty, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := urlModel()
			p.Mode = tc.mode
			p.SyncData = withSyncNotifications(p.SyncData, tc.notifications)
			plan := planFor(t, p)
			var resp validator.ObjectResponse
			syncSchema.Validators[0].ValidateObject(t.Context(), validator.ObjectRequest{
				Config:      tfsdk.Config(plan),
				ConfigValue: p.SyncData,
				Path:        syncPath,
			}, &resp)
			require.Equal(t, tc.wantError, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			if tc.wantError {
				require.Len(t, resp.Diagnostics, 1)
				require.Equal(t, syncPath.AtName("notifications"), resp.Diagnostics[0].(diag.DiagnosticWithPath).Path())
			}
		})
	}
}

func TestURLNotificationValidationBeforeApply(t *testing.T) {
	t.Parallel()

	empty := types.SetValueMust(refType, nil)
	one := types.SetValueMust(refType, []attr.Value{notificationReference("ref-1")})

	for _, tc := range []struct {
		name          string
		notifications types.Object
		wantError     bool
	}{
		{"one destination", syncNotifications(one, empty, empty), false},
		{"multiple destinations", syncNotifications(one, one, empty), true},
		{"no destinations", syncNotifications(empty, empty, empty), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := urlModel()
			p.SyncData = withSyncNotifications(p.SyncData, tc.notifications)

			var diags diag.Diagnostics
			validateModel(t.Context(), p, &diags)
			require.Equal(t, tc.wantError, diags.HasError(), "%v", diags)
		})
	}
}

func notificationReference(id string) types.Object {
	return types.ObjectValueMust(refType.AttrTypes, map[string]attr.Value{
		"id":   types.StringValue(id),
		"name": types.StringNull(),
	})
}

func syncNotifications(mailingList, subscriptionGroup, webhook types.Set) types.Object {
	return types.ObjectValueMust(notificationsAttrTypes, map[string]attr.Value{
		"mailing_list":       mailingList,
		"subscription_group": subscriptionGroup,
		"webhook":            webhook,
	})
}

func withSyncNotifications(syncData, notifications types.Object) types.Object {
	attrs := syncData.Attributes()
	attrs["notifications"] = notifications
	return types.ObjectValueMust(syncAttrTypes, attrs)
}

func TestInlineSyncDataReportsSingleError(t *testing.T) {
	t.Parallel()

	p := inlineModel()
	p.SyncData = urlModel().SyncData
	config := tfsdk.Config(planFor(t, p))

	var configResp resource.ValidateConfigResponse
	(&containerResource{}).ValidateConfig(t.Context(), resource.ValidateConfigRequest{Config: config}, &configResp)

	syncSchema := schemaFor(t).Attributes["sync_data"].(schema.SingleNestedAttribute)
	var validatorResp validator.ObjectResponse
	syncSchema.Validators[0].ValidateObject(t.Context(), validator.ObjectRequest{
		Config:      config,
		ConfigValue: p.SyncData,
		Path:        path.Root("sync_data"),
	}, &validatorResp)

	diags := configResp.Diagnostics
	diags.Append(validatorResp.Diagnostics...)
	require.Len(t, diags, 1, "%v", diags)
	require.Equal(t, "Invalid INLINE configuration", diags[0].Summary())
}
