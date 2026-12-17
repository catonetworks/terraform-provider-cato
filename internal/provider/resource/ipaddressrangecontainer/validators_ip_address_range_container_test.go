package ipaddressrangecontainer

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

	syncPath := path.Root("sync_data")
	syncSchema := schemaFor(t).Attributes["sync_data"].(schema.SingleNestedAttribute)
	require.Len(t, syncSchema.Validators, 1)
	require.IsType(t, containerhelpers.SyncDataNotificationsValidator{}, syncSchema.Validators[0])

	p := urlModel()
	one := p.SyncData.Attributes()["notifications"].(types.Object).Attributes()["subscription_group"].(types.Set)
	second := types.ObjectValueMust(refType.AttrTypes, map[string]attr.Value{
		"id":   types.StringValue("ref-2"),
		"name": types.StringNull(),
	})
	two := types.SetValueMust(refType, append(one.Elements(), second))
	empty := types.SetValueMust(refType, nil)
	unknown := types.SetUnknown(refType)

	for _, tc := range []struct {
		name                               string
		mode                               string
		mailingList, subscription, webhook types.Set
		wantError                          bool
	}{
		{"URL with a mailing list", "URL", one, empty, empty, false},
		{"URL with a subscription group", "URL", empty, one, empty, false},
		{"URL with a webhook", "URL", empty, empty, one, false},
		{"URL with no destination", "URL", empty, empty, empty, true},
		{"URL with two mailing lists", "URL", two, empty, empty, true},
		{"URL with a mailing list and a webhook", "URL", one, empty, one, true},
		{"URL with an unknown set", "URL", empty, unknown, empty, false},
		{"URL with multiple destinations and an unknown set", "URL", one, unknown, one, true},
		{"INLINE with empty notifications", "INLINE", empty, empty, empty, false},
		{"INLINE with a notification", "INLINE", empty, one, empty, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			model := p
			model.Mode = types.StringValue(tc.mode)
			sync := model.SyncData.Attributes()
			sync["notifications"] = types.ObjectValueMust(notificationsAttrTypes, map[string]attr.Value{
				"mailing_list":       tc.mailingList,
				"subscription_group": tc.subscription,
				"webhook":            tc.webhook,
			})
			model.SyncData = types.ObjectValueMust(syncAttrTypes, sync)

			var resp validator.ObjectResponse
			syncSchema.Validators[0].ValidateObject(t.Context(), validator.ObjectRequest{
				Config:      tfsdk.Config(planFor(t, model)),
				ConfigValue: model.SyncData,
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

	p := urlModel()
	sync := p.SyncData.Attributes()
	notifications := sync["notifications"].(types.Object).Attributes()
	notifications["webhook"] = notifications["subscription_group"]
	sync["notifications"] = types.ObjectValueMust(notificationsAttrTypes, notifications)
	p.SyncData = types.ObjectValueMust(syncAttrTypes, sync)

	var diags diag.Diagnostics
	validateModel(t.Context(), p, &diags)
	require.True(t, diags.HasError())
	require.Len(t, diags, 1)
	require.Equal(t, path.Root("sync_data").AtName("notifications"), diags[0].(diag.DiagnosticWithPath).Path())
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
