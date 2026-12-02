//go:build acctest

package policy_toggles

import (
	"context"
	"errors"
	"fmt"
	"time"

	cato "github.com/catonetworks/cato-go-sdk"

	"github.com/catonetworks/terraform-provider-cato/internal/acctests/acc"
)

type policyAPI struct {
	client *cato.Client
	field  string
}

type policySnapshot struct {
	Enabled  bool
	Revision *struct{ ID string }
	Sections []struct {
		Section struct {
			ID   string
			Name string
		}
	}
}

func (p *policySnapshot) RevisionID() string {
	if p.Revision == nil {
		return ""
	}
	return p.Revision.ID
}

func (p *policySnapshot) SectionID(name string) string {
	for _, entry := range p.Sections {
		if entry.Section.Name == name {
			return entry.Section.ID
		}
	}
	return ""
}

func (p policyAPI) read(revisionType string) (*policySnapshot, error) {
	const operation = "acceptanceReadTogglePolicy"
	document := fmt.Sprintf(`query %s($accountId: ID!, $revisionType: PolicyRevisionType!) {
		policy(accountId: $accountId) { family: %s {
			policy(input: {revision: {type: $revisionType}}) {
				enabled revision { id } sections { section { id name } }
			}
		} }
	}`, operation, p.field)
	var response struct {
		Policy struct {
			Family struct{ Policy *policySnapshot }
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := p.client.Client.Post(ctx, operation, document, &response, map[string]any{
		"accountId": acc.CatoAccountID, "revisionType": revisionType,
	}); err != nil {
		return nil, fmt.Errorf("read %s %s policy: %w", p.field, revisionType, err)
	}
	snapshot := response.Policy.Family.Policy
	if snapshot == nil {
		return nil, fmt.Errorf("no %s %s policy in API response", p.field, revisionType)
	}
	return snapshot, nil
}

type mutationResult struct {
	Status  string
	Errors  []struct{ ErrorCode, ErrorMessage string }
	Section *struct{ Section struct{ ID string } }
	Policy  *struct{ Revision *struct{ ID string } }
}

// mutate takes GraphQL snippets defined by the test. Fixture values are passed as variables.
func (p policyAPI) mutate(revisionID, declarations, mutation, extraFields string, vars map[string]any) (*mutationResult, error) {
	const operation = "acceptanceMutateTogglePolicy"
	family := p.field
	vars["accountId"] = acc.CatoAccountID
	if revisionID != "" {
		declarations = "$revisionId: ID! " + declarations
		vars["revisionId"] = revisionID
		family += "(input: {revision: {id: $revisionId}})"
	}
	document := fmt.Sprintf(`mutation %s($accountId: ID! %s) {
		policy(accountId: $accountId) { family: %s {
			result: %s { status errors { errorCode errorMessage } %s }
		} }
	}`, operation, declarations, family, mutation, extraFields)
	var response struct {
		Policy struct {
			Family struct{ Result *mutationResult }
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := p.client.Client.Post(ctx, operation, document, &response, vars); err != nil {
		return nil, fmt.Errorf("%s %s: %w", p.field, mutation, err)
	}
	result := response.Policy.Family.Result
	if result == nil || result.Status != "SUCCESS" || len(result.Errors) != 0 {
		return nil, fmt.Errorf("%s %s failed: %+v", p.field, mutation, result)
	}
	return result, nil
}

func (p policyAPI) checkPublished(enabled bool, marker string) error {
	live, err := p.read("PUBLIC")
	if err != nil {
		return err
	}
	if live.Enabled != enabled {
		return fmt.Errorf("published policy enabled=%t, want %t", live.Enabled, enabled)
	}
	if live.SectionID(marker) != "" {
		return fmt.Errorf("draft section %q appeared in the published policy", marker)
	}
	return nil
}

func (p policyAPI) restoreToggle(original bool) error {
	live, err := p.read("PUBLIC")
	if err != nil || live.Enabled == original {
		return err
	}
	state := "DISABLED"
	if original {
		state = "ENABLED"
	}
	_, err = p.mutate("", "$state: PolicyToggleState!", "updatePolicy(input: {state: $state})", "",
		map[string]any{"state": state})
	if err != nil {
		return err
	}
	live, err = p.read("PUBLIC")
	if err == nil && live.Enabled != original {
		return fmt.Errorf("published policy enabled=%t, want %t", live.Enabled, original)
	}
	return err
}

func (p policyAPI) cleanupMarker(marker string) error {
	draft, err := p.read("PRIVATE")
	if err != nil {
		return err
	}
	if id := draft.RevisionID(); id != "" && draft.SectionID(marker) != "" {
		if err := p.discard(id); err != nil {
			return err
		}
	}
	live, err := p.read("PUBLIC")
	if err != nil {
		return err
	}
	if id := live.SectionID(marker); id != "" {
		return p.removePublishedMarker(marker, id)
	}
	return nil
}

func (p policyAPI) discard(revisionID string) error {
	_, err := p.mutate(revisionID, "$id: ID!", "discardPolicyRevision(input: {id: $id})", "",
		map[string]any{"id": revisionID})
	return err
}

// If a regression publishes the fixture, remove only the test section through a fresh revision.
func (p policyAPI) removePublishedMarker(marker, sectionID string) error {
	created, err := p.mutate("", "$name: String!", "createPolicyRevision(input: {name: $name})",
		"policy { revision { id } }", map[string]any{"name": marker + "-cleanup"})
	if err != nil {
		return err
	}
	if created.Policy == nil || created.Policy.Revision == nil || created.Policy.Revision.ID == "" {
		return errors.New("cleanup revision did not return an ID")
	}
	revisionID := created.Policy.Revision.ID
	_, err = p.mutate(revisionID, "$id: ID!", "removeSection(input: {id: $id})", "", map[string]any{"id": sectionID})
	if err == nil {
		_, err = p.mutate(revisionID, "", "publishPolicyRevision", "", map[string]any{})
	}
	if err != nil {
		return errors.Join(err, p.discard(revisionID))
	}
	return nil
}
