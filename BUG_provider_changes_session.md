# Provider changes — bug writeups (Jira-ready)

Covers every `terraform-provider-cato` change made while getting faithful live
tenant exports to create/import cleanly. Built and tested against the **published
`cato-go-sdk v1.3.2`** (no `replace`/local-SDK mod required). Two of the changes
already have standalone writeups; the rest are below.

| # | Area | Standalone writeup |
|---|------|--------------------|
| 1 | App-control rule drops alert recipients | `BUG_apc_tracking_alert_recipients.md` |
| 2 | LAN interface translated-subnet inconsistent result | `BUG-lan-interface-translated-subnet-inconsistent-result.md` |
| 3 | Wi-Fi SSID forces a DHCP block (bridged SSID impossible) | below |
| 4 | DHCP_RELAY drops a known relay-group id on update | below |
| 5 | Bulk LAN move-rule: LAST_IN_SECTION with empty ref | below |
| 6 | Socket-site native-range translated-subnet size mismatch | below |

---

## 3. Wi-Fi SSID resource forces its own DHCP block — a bridged (DHCP-less) SSID cannot be created

**Severity:** High for brownfield replication of sites whose Wi-Fi SSID is bridged onto an existing
network (shares the native/LAN range's subnet with its own DHCP disabled).
**Component:** `internal/provider/network/wifissid/` — `schema_wifi_ssid.go`, `converters_wifi_ssid.go`, `validators_wifi_ssid.go`.

**Symptom.** Creating a `cato_wifi_ssid` whose subnet matches an existing range on the site fails:
`Ranges in the same site cannot have overlapping DHCP ranges`. There was no way to create the SSID
*without* its own DHCP: the `dhcp` attribute was `Optional` only, a plan that omitted it still led
the converter to send a DHCP input, and the validator hard-errored on an unknown `dhcp`.

**Root cause.** `dhcp` was `Optional` (not `Computed`), so an omitted block planned as unknown; the
converter sent `in.Dhcp` whenever `!p.Dhcp.IsNull()` (true for unknown), and `validateDHCP` rejected
unknown outright. The API, meanwhile, reports a `dhcp_subnet` back, so even a deliberately omitted
block produced a phantom diff.

**Fix.** Make `dhcp` `Optional + Computed`; in `buildCreate` send a DHCP input only when `dhcp` is
**neither null nor unknown** (omitted ⇒ no DHCP input, API decides what it reports); relax
`validateDHCP` to treat unknown == omitted (nothing to validate). A bridged SSID is now expressed by
omitting `dhcp`; the live DHCP definition stays on the native/LAN range, and no overlapping second
DHCP range is created.

**Repro.** Site with a native range `X/24` (DHCP enabled) and a Wi-Fi SSID on `WBR1` at the same
`X/24` with DHCP disabled → `terraform apply` → overlapping-DHCP error before the fix; clean after,
with `dhcp` omitted on the SSID.

**Acceptance.** `cato_wifi_ssid` with no `dhcp` block creates successfully and shows no phantom diff
on re-plan when the API reports a `dhcp_subnet`; an explicit `dhcp` block still works unchanged.

---

## 4. DHCP_RELAY drops a known relay-group id, sending DHCP_RELAY with no relay group

**Severity:** Medium–High (any update of a `DHCP_RELAY` range/interface that already has a resolved
relay-group id but no name in config).
**Component:** `internal/provider/shared/dhcp/dhcp_settings.go` (`PrepareDHCPSettings`).

**Symptom.** A range/interface configured as `DHCP_RELAY` by relay-group **id** (id present, name
absent) is submitted to the API with no relay group — the server rejects it or silently loses the
relay binding.

**Root cause.** `input.RelayGroupID` was only ever set **inside** the by-name lookup branch
(`dhcpType == DHCP_RELAY && !HasValue(RelayGroupID)`). When the id was already known, that branch was
skipped and the id was never copied onto the input.

**Fix.** Restructure to a `switch`: use the known `RelayGroupID` when present; else resolve from
`RelayGroupName`; else error `"DHCP settings of type DHCP_RELAY require a relay group id or name"`.

**Repro.** `DHCP_RELAY` range with `relay_group_id` set and `relay_group_name` empty → update →
relay group dropped before the fix; carried through after.

**Acceptance.** A `DHCP_RELAY` config with only an id round-trips the id; name-only still resolves;
neither present still errors.

---

## 5. Bulk LAN move-rule positions main-policy-root items as LAST_IN_SECTION with an empty ref

**Severity:** High for LAN firewall policies that are sectionless or have rules/sub-policies at the
policy root (no enclosing section).
**Component:** `internal/provider/policy/lan/lanindex/converters_bulk_lf_move_rule.go`
(`convertMoveNetRuleToPositionValues`, `convertMoveSubPolicyToPositionValues`).

**Symptom.** Applying a LAN firewall policy whose rules/sub-policies live at the main-policy root
fails at apply with `Section does not exist` (the move mutation referenced an empty section id).

**Root cause.** When positioning the last item in its container, the converter unconditionally used
`PolicyRulePositionEnumLastInSection` with `Ref = parentSectionID`. For a main-policy-root item,
`parentSectionID` is `""` (there is no section entity), so the API got `LAST_IN_SECTION` + empty ref
→ `Section does not exist`.

**Fix.** When `parentSectionID == ""`, position at `PolicyRulePositionEnumLastInPolicy` with no ref;
otherwise keep `LAST_IN_SECTION` + ref. Mirrors the sub-policy section-move converter which already
only sets a ref for a real parent.

**Repro.** LAN firewall export with a sectionless policy (or a sub-policy-root rule) → apply →
`Section does not exist` before the fix; clean ordering after.

**Acceptance.** Sectionless, sectioned, and nested (section + sub-policy) LAN firewall policies all
apply with correct ordering and no section-ref error.

---

## 6. Socket-site native-range update fails on auto-assigned translated-subnet size mismatch

**Severity:** Medium (re-apply / adoption of sites whose native range has a server-assigned
translated subnet of a different size).
**Component:** `internal/provider/network/socketsite/resource_socket_site.go` (`updateNetworkRange`).

**Symptom.** Updating a site's native range fails: `Real IP range and translated IP range must have
the exact same subnet size`, even though the config sets no translated subnet.

**Root cause.** The API retains/auto-assigns a translated subnet on the native range; when its size
differs from the real subnet (subnet resize, or a stale translated left by a prior apply), the update
is rejected. (Same class as writeup #2, which covers the standalone `cato_lan_interface`.)

**Fix.** On that specific error, when no translated subnet was sent, retry once sending an identity
translated subnet (`== subnet`, same size) to realign it.

**Repro.** Native range resized (or stale translated present) → update → size-mismatch error before
the fix; succeeds after via the identity retry.

**Acceptance.** Native-range update succeeds without the operator having to hand-set a translated
subnet; an explicitly configured translated subnet is untouched.

---

### Scope note — Wi-Fi-radio-as-native-interface (deferred to a future API change)
Writeup #3 above (the Wi-Fi SSID DHCP change) is **kept as a standalone wireless-settings fix** — a
bridged, DHCP-less SSID is a legitimate config on its own, independent of any native-range concern.

A broader attempt to *reproduce a site whose default/native interface is the Wi-Fi radio (`WBR*`)*
was **reverted**. That work had tried, in the `terraform-cato-socket-bulk-sites` module, to never
assign a `WBR*` index to the native range (PROMOTE a wired interface's native range, or FALLBACK to
the default wired port). It is reverted because a Wi-Fi interface **cannot** be a site's native range,
and that scenario is a genuinely **uncommon, currently-unsupported** topology: there is no public-API
way to designate a Wi-Fi interface as a site's default/native interface (`exchangeSocketPorts` refuses
Wi-Fi interfaces, and `addSocketSite` always lands the native range on the model's default wired
port). This is slated for a **future API change** that will accommodate the config; until then the
provider and the socket-bulk-sites module are left as they were (no WBR native-range handling).
