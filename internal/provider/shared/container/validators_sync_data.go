package container

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

const (
	urlNotifications     = "URL mode requires exactly one notification (mailing_list, subscription_group, or webhook)."
	invalidSyncDataShape = "sync_data.notifications does not match the expected schema."
)

// SyncDataNotificationsValidator checks that URL mode configures exactly one notification.
// Other modes are rejected by the resource's sync_data conflict checks.
type SyncDataNotificationsValidator struct{}

func (SyncDataNotificationsValidator) Description(context.Context) string {
	return urlNotifications
}

func (v SyncDataNotificationsValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (SyncDataNotificationsValidator) ValidateObject(ctx context.Context, req validator.ObjectRequest, resp *validator.ObjectResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	var mode types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("mode"), &mode)...)
	if resp.Diagnostics.HasError() || !KnownString(mode) || mode.ValueString() != "URL" {
		return
	}

	ValidateSyncDataNotifications(req.ConfigValue, req.Path, &resp.Diagnostics)
}

// ValidateSyncDataNotifications checks that URL-mode sync data has exactly one known destination
// and defers the check while a destination set is still unknown.
func ValidateSyncDataNotifications(syncData types.Object, syncPath path.Path, diags *diag.Diagnostics) {
	if syncData.IsNull() || syncData.IsUnknown() {
		return
	}

	notificationsPath := syncPath.AtName("notifications")
	notifications, ok := syncData.Attributes()["notifications"].(types.Object)
	if !ok {
		diags.AddAttributeError(notificationsPath, "Invalid sync notifications", invalidSyncDataShape)
		return
	}
	if notifications.IsUnknown() {
		return
	}

	count := 0
	hasUnknownSet := false
	for _, value := range notifications.Attributes() {
		set, ok := value.(types.Set)
		if !ok {
			diags.AddAttributeError(notificationsPath, "Invalid sync notifications", invalidSyncDataShape)
			return
		}
		count += len(set.Elements())
		hasUnknownSet = hasUnknownSet || set.IsUnknown()
	}

	if count > 1 || (count == 0 && !hasUnknownSet) {
		diags.AddAttributeError(notificationsPath, "Invalid sync notifications", urlNotifications)
	}
}
