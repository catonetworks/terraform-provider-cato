# Acceptance test prerequisites

PR validation requires every case listed in `acctest_required.json` to run and
pass. CI removes those cases from the inherited `TFACC_TEST_SKIP` setting, then
checks the actual Go test events. Missing tests, skipped tests (including skipped
subtests), and failed tests fail the acceptance group. The optional live Socket
password-rotation test is excluded because it changes a dedicated Socket's password.
It remains opt-in with the prerequisites below.

Live suites require `TF_ACC=1`, `DISABLE_POLICY_RULE_CLEANUP=true`,
`CATO_BASEURL`, `CATO_TOKEN`, and `CATO_ACCOUNT_ID`. Run the full suite with
`make acctest-flaky`, or select a package with `make acctest-flaky t=mailing_list`.

The Socket WebUI password test requires Terraform 1.14+, a dedicated connected
test Socket, and the `SOCKET_WEB_UI_PWD_MGMT_PHASE_1` account tag enabled for the
Socket WebUI password-management rollout. Confirm that the password-status API
is available for the test account before running the test.
Set `TFACC_ENABLE_SOCKET_WEBUI_PASSWORD_ROTATION=true`,
`TFACC_SOCKET_WEBUI_TEST_ACCOUNT_ID` to the dedicated account, and
`TFACC_SOCKET_WEBUI_TEST_SOCKET_ID` to the Socket ID. Supply valid, distinct
values for `CATO_SOCKET_WEBUI_CURRENT_PASSWORD` and
`CATO_SOCKET_WEBUI_NEW_PASSWORD` through the process environment. Run the test
once with `go test -tags=acctest -count=1 ./internal/acctests/socket_webui_password`.
The Socket retains the replacement password after the test.

Site Web Proxy, Socket Bypass, and Terminal Server suites check published-policy
access before creating fixtures. An explicit API permission denial for the selected
account and policy is reported as a skip. Those suites still need an authorized
account for live coverage. Network errors, incomplete responses, and other API
errors fail the prerequisite check.

Mailing-list membership clearing needs an existing `LOGIN` administrator in the
selected account. Fixture lookup pages through administrators and excludes service
principals, which cannot receive notification emails. A missing fixture fails with
an explicit prerequisite message.

Policy cleanup treats `PolicyRevisionNotFound` as an already-completed discard.
Other cleanup failures retain their API error codes and messages. Cleanup sends
matching revision IDs in both discard and policy-mutation inputs.

The retry runner does not retry permission or validation failures. It still
retries transient downstream/connection failures and concurrent policy-reorder
blocks. `make test` includes regression checks for this classification.

CI also runs acceptance helper tests against local HTTP fixtures, without making
Cato API calls, before starting live acceptance tests. To run those helper tests:

```sh
go test -tags=acctest ./internal/acctests/acc ./internal/acctests/mailing_list \
  -run '^Test(WithStableResourceID|CheckPolicyPlacement|RequireLiveSkipsBeforeFixtures|PolicyAccessDenied|RequirePolicyAccess|CleanupMutationErrors|DiscardWanFirewallPolicyRevision|EligibleMailingListAdmin|FindMailingListAdmin)$'
```

### Temporary STA acceptance exceptions

CI explicitly skips two tests in `acctest_required.py`, with reasons printed in
workflow logs and the Go skip messages:

- `TestAccInternetFw_IDName`: ENG-184283 — STA rejects mixed ID/name user
  references with `ruleHasInvalidEntity`. Restore required coverage after the
  backend fix is deployed.
- `TestAccLfSubPolicy`: the STA CI pool rejects LAN sub-policy creation based on
  role. Restore required coverage after the `LAN_FW_PPS_RBAC` rollout and
  main/sub-policy edit permissions are configured for every pool account.

These exceptions leave 62 related cases required to pass live validation. They
apply only to the CI environment preparation; local acceptance runs can verify
when the blockers are resolved. Remove each exception and restore its entry in
`acctest_required.json` together. Password rotation remains excluded separately.
