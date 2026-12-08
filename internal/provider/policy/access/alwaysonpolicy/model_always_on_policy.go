package alwaysonpolicy

import (
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/timetypes"
)

// PolicyModel is the Terraform model for the account's existing Always On policy.
type PolicyModel struct {
	Enabled       types.Bool                  `tfsdk:"enabled"`
	PublishedTime timetypes.FlexibleTimestamp `tfsdk:"published_time"`
	PublishedBy   types.String                `tfsdk:"published_by"`
	RevisionID    types.String                `tfsdk:"revision_id"`
	RevisionName  types.String                `tfsdk:"revision_name"`
}
