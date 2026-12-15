package categorygroup

import (
	"context"
	"strings"

	cato_models "github.com/catonetworks/cato-go-sdk/models"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// RejectedMappedGroups identifies validation failures that can be retried with
// the original custom categories. Only provider-generated groups are eligible.
func RejectedMappedGroups[T interface{ GetErrorMessage() *string }](
	mapping Mapping, rule types.Object, status *cato_models.PolicyMutationStatus, errors []T,
) bool {
	if status == nil || *status != cato_models.PolicyMutationStatusFailure || len(errors) == 0 {
		return false
	}
	if mapping == nil || !RuleHasReferences(rule, "custom_category") || RuleHasReferences(rule, "group") {
		return false
	}
	for _, entry := range errors {
		message := entry.GetErrorMessage()
		if message == nil {
			return false
		}
		field, detail, _ := strings.Cut(*message, ": ")
		if (field != "application.group" && !strings.HasSuffix(field, ".application.group")) ||
			!rejectsApplicationGroup(field, detail) {
			return false
		}
	}
	return true
}

func rejectsApplicationGroup(field, detail string) bool {
	const rejection = "Application group list should be empty"
	if detail == rejection {
		return true
	}
	return (field == "exceptions.application.group" || strings.HasPrefix(field, "exceptions[")) &&
		strings.HasPrefix(detail, "Exception '") && strings.HasSuffix(detail, "': "+rejection)
}

const groupWriteFallbackKey = "category_group_write_fallback"

type migrationStateReader interface {
	GetKey(context.Context, string) ([]byte, diag.Diagnostics)
}

func ForReadAfterGroupWrite(
	ctx context.Context, api Client, accountID string, rule types.Object, private migrationStateReader, diags *diag.Diagnostics,
) Mapping {
	if private != nil {
		fallback, privateDiags := private.GetKey(ctx, groupWriteFallbackKey)
		diags.Append(privateDiags...)
		if len(fallback) > 0 || diags.HasError() {
			return nil
		}
	}
	return ForRead(ctx, api, accountID, rule, diags)
}

// SaveGroupWriteFallback keeps refresh from recommending groups after a policy
// rejected them. A later successful mapped mutation restores those suggestions.
func SaveGroupWriteFallback(
	ctx context.Context, private migrationStateWriter, fallback, mapped bool, diags *diag.Diagnostics,
) {
	if diags.HasError() {
		return
	}
	if fallback {
		diags.Append(private.SetKey(ctx, groupWriteFallbackKey, []byte("true"))...)
	} else if mapped {
		diags.Append(private.SetKey(ctx, groupWriteFallbackKey, nil)...)
	}
}
