# Bug: Application Control rule converter drops alert recipients (mailingList/webhook/subscriptionGroup)

## Summary
The Terraform provider's Application Control rule resource (`cato_application_control_rule`)
silently discards the alert-tracking recipient sets. Any rule configured with
`tracking.alert.enabled = true` is sent to the API with an **enabled but empty** alert,
and the server rejects it. There is no configuration a user can supply to work around it —
`mailing_list`, `webhook`, and `subscription_group` are all dropped before the mutation is built.

## Severity
High — `tracking.alert` is unusable on Application Control rules. Blocks any policy
replication/import whose app-control rules enable alerting (common in production exports).

## Affected component
- Provider: `catonetworks/cato` (observed on dev build v2.0.2)
- File: `internal/provider/policy/applicationcontrol/acrule/converters_application_control_rule.go`
- Functions: `acTrackingAdd` (create) and `acTrackingUpdate` (update)
- Resource: `cato_application_control_rule` (APPLICATION / DATA / FILE typed rules)

## Error observed
On `terraform apply` when a rule has `tracking.alert.enabled = true`:

```
tracking: at least one of mailingList, webhook or subscriptionGroup must be set when alert is enabled
```

The message is in API (camelCase) wording — it is a **server-side** rejection at
rule-create time, not a Terraform schema validation error.

## Root cause
`acTrackingAdd` built the alert input copying only `Enabled` and `Frequency`:

```go
if !t.Alert.IsNull() && !t.Alert.IsUnknown() {
    al := wfrule.PolicyPolicyWanFirewallPolicyRulesRuleTrackingAlert{}
    diags.Append(t.Alert.As(ctx, &al, trackOpts)...)
    out.Alert.Enabled = al.Enabled.ValueBool()
    out.Alert.Frequency = cato_models.PolicyRuleTrackingFrequencyEnum(al.Frequency.ValueString())
    // subscription groups etc. omitted for brevity — extend as needed   <-- STUB
}
```

The `al` object decoded from the plan DOES carry the `subscription_group`, `webhook`, and
`mailing_list` sets (identical `{id,name}` shape to the WAN/Internet firewall rules), but
they were never mapped onto `out.Alert.{SubscriptionGroup,Webhook,MailingList}`.
`acTrackingUpdate` had the same omission — it rebuilt the update input from only
`Enabled` + `Frequency`.

Because the alert was emitted with `enabled=true` and all three recipient lists nil, the API
rejected every such rule regardless of the user's configuration. The data and the consuming
module were correct; the defect is entirely in the converter.

## Fix
Populate all three recipient sets in both converters, reusing the shared `refinput.FromSet`
helper already used by the WAN/Internet/LAN firewall rule converters (by-name preferred,
by-id fallback):

```go
out.Alert.SubscriptionGroup = refinput.FromSet(ctx, al.SubscriptionGroup, &diags, "subscription_group", refinput.SubscriptionGroup)
out.Alert.Webhook           = refinput.FromSet(ctx, al.Webhook, &diags, "webhook", refinput.SubscriptionWebhook)
out.Alert.MailingList       = refinput.FromSet(ctx, al.MailingList, &diags, "mailing_list", refinput.SubscriptionMailingList)
```

and in `acTrackingUpdate`, carry the same slices onto the `PolicyRuleTrackingAlertUpdateInput`
(`SubscriptionGroup` / `Webhook` / `MailingList`). Both input structs reuse the same
`[]*Subscription{MailingList,Group,Webhook}RefInput` element types, so the add-side result
can be copied straight through on update.

## Reproduction
1. Export (or author) an Application Control policy with any rule where
   `tracking.alert.enabled = true` and a `mailing_list` (or `webhook` / `subscription_group`).
2. `terraform apply`.
3. Rule create fails with the "at least one of mailingList…" server error.

Example (DATA rule, from a real export):
```json
"tracking": {
  "event": { "enabled": true },
  "alert": {
    "enabled": true, "frequency": "IMMEDIATE",
    "subscriptionGroup": [], "webhook": [],
    "mailingList": [{ "name": "Zurn Elkay IT Security" }]
  }
}
```

## Expected
The rule is created with the alert enabled and the configured mailing list / webhook /
subscription group attached.

## Regression test suggestion
Add a converter unit test (alongside `converters_application_control_rule_test.go`) asserting
that `acTrackingAdd` with `alert.enabled=true` and a non-empty `mailing_list` produces a
`PolicyTrackingInput` whose `Alert.MailingList` has length 1 with `By=NAME`. Repeat for
`webhook` and `subscription_group`, and an acceptance test that applies such a rule end-to-end.
