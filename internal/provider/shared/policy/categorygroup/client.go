package categorygroup

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	clientv2 "github.com/Yamashou/gqlgenc/clientv2"
	cato_models "github.com/catonetworks/cato-go-sdk/models"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/formatter"
	"github.com/vektah/gqlparser/v2/parser"

	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/idname"
)

// ApplicationWireFields omits unsupported or unused fields from full
// application inputs, whose generated JSON tags serialize nil slices as null.
// The resource uses the mutation status and ID, then reads the applied rule separately.
func ApplicationWireFields(variable string, update, clearGroup bool, clearExceptions map[int]bool) clientv2.RequestInterceptor {
	return ApplicationWireRequest(func(body map[string]any) {
		if variable != "" {
			rewriteApplications(body, variable, update, clearGroup, clearExceptions)
		}
	})
}

// ApplicationWireRequest omits application group selections and optionally rewrites mutation variables.
func ApplicationWireRequest(rewrite func(map[string]any)) clientv2.RequestInterceptor {
	return func(ctx context.Context, req *http.Request, info *clientv2.GQLRequestInfo, res any, next clientv2.RequestInterceptorFunc) error {
		var body map[string]any
		decoder := json.NewDecoder(req.Body)
		decoder.UseNumber()
		err := decoder.Decode(&body)
		_ = req.Body.Close()
		if err != nil {
			return err
		}

		query, _ := body["query"].(string)
		query, err = withoutApplicationGroupsDocument(query)
		if err != nil {
			return err
		}
		body["query"] = query
		info.Request.Query = query
		if rewrite != nil {
			rewrite(body)
		}

		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		req.Body = io.NopCloser(bytes.NewReader(raw))
		req.ContentLength = int64(len(raw))
		req.GetBody = func() (io.ReadCloser, error) {
			return io.NopCloser(bytes.NewReader(raw)), nil
		}
		return next(ctx, req, info, res)
	}
}

func rewriteApplications(body map[string]any, variable string, update, clearGroup bool, clearExceptions map[int]bool) {
	vars, _ := body["variables"].(map[string]any)
	input, _ := vars[variable].(map[string]any)
	rule, _ := input["rule"].(map[string]any)
	rewriteApplicationFields(rule, !update, clearGroup)
	exceptions, _ := rule["exceptions"].([]any)
	for i, item := range exceptions {
		exception, _ := item.(map[string]any)
		rewriteApplicationFields(exception, true, clearExceptions[i])
	}
}

// LegacyApplicationQuery omits application group selections from a policy response.
func LegacyApplicationQuery() clientv2.RequestInterceptor {
	return ApplicationWireRequest(nil)
}

var ErrGroupFieldUnavailable = errors.New("the policy schema does not support groups")

func MatchesGroupFieldError(err error, schemaType string) bool {
	return errors.Is(err, ErrGroupFieldUnavailable) ||
		MatchesSchemaError(err, fmt.Sprintf(`Cannot query field "group" on type %q.`, schemaType))
}

// ProbeGroupField reports the unsupported field without retrying the policy query.
func ProbeGroupField(schemaType string) clientv2.RequestInterceptor {
	return func(ctx context.Context, req *http.Request, info *clientv2.GQLRequestInfo, res any, next clientv2.RequestInterceptorFunc) error {
		err := next(ctx, req, info, res)
		if MatchesGroupFieldError(err, schemaType) {
			return ErrGroupFieldUnavailable
		}
		return err
	}
}

// IsGroupClear detects an explicit clear before the SDK serializes full inputs.
func IsGroupClear(group []*cato_models.GroupRefInput) bool {
	return group != nil && len(group) == 0
}

func rewriteApplicationFields(rule map[string]any, full, clearGroup bool) {
	app, _ := rule["application"].(map[string]any)
	if app == nil {
		return
	}
	groups, _ := app["group"].([]any)
	switch {
	case clearGroup:
		app["group"] = []any{}
	case len(groups) == 0:
		delete(app, "group")
	case full:
		delete(app, "customCategory")
	}
}

// withoutApplicationGroupsDocument preserves group selections in source and destination
// when a legacy schema rejects the application field in a generated policy query.
func withoutApplicationGroupsDocument(query string) (string, error) {
	doc, err := parser.ParseQuery(&ast.Source{Input: query})
	if err != nil {
		return "", err
	}
	for _, op := range doc.Operations {
		op.SelectionSet = withoutApplicationGroups(op.SelectionSet, false)
	}
	for _, fragment := range doc.Fragments {
		fragment.SelectionSet = withoutApplicationGroups(fragment.SelectionSet, false)
	}
	var out bytes.Buffer
	formatter.NewFormatter(&out).FormatQueryDocument(doc)
	return out.String(), nil
}

func withoutApplicationGroups(selections ast.SelectionSet, inApplication bool) ast.SelectionSet {
	kept := selections[:0]
	for _, selection := range selections {
		switch field := selection.(type) {
		case *ast.Field:
			if inApplication && field.Name == "group" {
				continue
			}
			field.SelectionSet = withoutApplicationGroups(field.SelectionSet, field.Name == "application")
		case *ast.InlineFragment:
			field.SelectionSet = withoutApplicationGroups(field.SelectionSet, inApplication)
		}
		kept = append(kept, selection)
	}
	return kept
}

type RuleGroups struct {
	Application []*cato_models.GroupRef
	Exceptions  map[string][]*cato_models.GroupRef
}

func GroupSet(ctx context.Context, groups []*cato_models.GroupRef, diags *diag.Diagnostics) types.Set {
	values := make([]attr.Value, 0, len(groups))
	for _, group := range groups {
		if group != nil {
			values = append(values, idname.ParseIDName(ctx, group, diags))
		}
	}
	set, setDiags := types.SetValue(idname.RefObjectType, values)
	diags.Append(setDiags...)
	return set
}
