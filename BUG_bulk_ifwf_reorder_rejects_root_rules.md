# Bug: Bulk IF/WF move-rule rejects main-policy-root (sectionless) rules — "references section \"\" which does not exist"

## Summary
`cato_bulk_if_move_rule` and `cato_bulk_wf_move_rule` fail on any policy that has a rule at the
**main-policy root** (a sectionless policy, or a root rule in an otherwise-sectioned policy):

```
planned rule "RBI Default Rule" references section "" which does not exist in the policy   (IF)
planned rule "default rule"     references section "" which does not exist in the policy   (WF)
```

A main-policy-root rule carries `section_name = ""`. The shared reorder builder treats that as a
missing section and hard-errors — even though the API-side of the same helper already **skips** root
rules, and the LAN equivalent (`cato_bulk_lf_move_rule`) handles root rules correctly.

## Severity
High for policy replication / IaC of sectionless IF or WAN firewall policies (very common — e.g. a
policy that is just a default rule). The whole family apply fails; no user-correctable workaround.

## Components
Provider `catonetworks/cato`:
- `internal/provider/shared/policy/policy_reorder_bulk.go` — `BuildPolicyReorderInput`
- `internal/provider/policy/inet/ifindex/resource_bulk_if_move_rule.go`
- `internal/provider/policy/wan/wanindex/resource_bulk_wf_move_rule.go`

## Root cause
IF/WF ordering goes through one policy-wide `reorderPolicy` mutation built by the shared
`BuildPolicyReorderInput`. That function validates every *planned* rule's section against the live
section index and errors when it isn't found:

```go
for _, p := range planned {
    if _, ok := sectionNames[p.SectionName]; !ok {
        return ..., fmt.Errorf("planned rule %q references section %q which does not exist in the policy", p.RuleName, p.SectionName)
    }
}
```

A root rule's `SectionName` is `""`, which is never in `sectionNames`. The asymmetry: the same file
deliberately **drops** root rules on the live/API side —

```go
// Sub-policy child and cleanup rules are returned by the global rules index with no section...
if rw.SectionID == "" { continue }
```

— so a root rule's live row is ignored but its planned row is a fatal error. Compounding it, the SDK
`PolicyReorderInput` is **sections-only** (`Sections []*PolicyReorderSectionInput`, no root bucket), so
a root rule cannot be represented in a reorder mutation at all. (LAN avoids this entirely by using
per-rule `moveRule` with a `""` = policy-root bucket and `LAST_IN_POLICY` positioning.)

## Reproduction
1. Export/author an Internet or WAN firewall policy with no sections and at least one rule (e.g. a
   single default rule), or a root rule alongside sections.
2. `terraform apply` the `cato_bulk_if_move_rule` / `cato_bulk_wf_move_rule` resource.
3. Apply fails: `planned rule "..." references section "" which does not exist in the policy`.

Observed on account 25438 (IF "RBI Default Rule", WF "default rule"; both policies `sections: []`).

## Expected behavior
A main-policy-root rule (`section_name ""`) is valid and must be accepted, matching the live/API-side
skip and the LAN resource's behavior: exclude root rows from the sections-only reorder input and
position them at the policy root (`LAST_IN_POLICY`), preserving `index_in_section` order among multiple
root rules. Sectionless policies (root-only) and mixed section+root policies should both apply.

## Fix (implemented in the dev provider)
- `BuildPolicyReorderInput`: split planned rows into root (`SectionName == ""`) and non-root; run the
  section-existence check over non-root only; exclude root rows from the reorder input (mirroring the
  existing live-side `SectionID == ""` skip); return the root rows to the caller.
- IF/WF bulk resources: skip the `reorderPolicy` call when there are no sections; order root rules via
  per-rule `MoveRule` with `PolicyRulePositionEnumLastInPolicy` (no section ref), sorted by
  `index_in_section`. (SDK move mutations already exist; no SDK/schema change.)

## Acceptance criteria
- A sectionless IF and WAN firewall policy (single or multiple root rules) applies cleanly, with root
  rules in `index_in_section` order.
- A policy mixing sections and root rules applies; sectioned rules order via reorder, root rules append
  after.
- No drift on re-plan (`section_name ""` round-trips).
