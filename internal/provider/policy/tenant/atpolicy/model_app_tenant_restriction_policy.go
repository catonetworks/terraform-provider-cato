package atpolicy

import (
	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/timetypes"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// AppTenantRestrictionPolicyModel holds account-level App Tenant Restriction policy toggles.
type AppTenantRestrictionPolicyModel struct {
	ID            types.String                `tfsdk:"id"`
	Enabled       types.Bool                  `tfsdk:"enabled"`
	PublishedTime timetypes.FlexibleTimestamp `tfsdk:"published_time"`
	PublishedBy   types.String                `tfsdk:"published_by"`
	RevisionID    types.String                `tfsdk:"revision_id"`
	RevisionName  types.String                `tfsdk:"revision_name"`
}
