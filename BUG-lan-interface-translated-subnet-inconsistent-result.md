# Bug: `cato_lan_interface` produces "inconsistent result after apply" for VLAN-trunk interfaces (auto-assigned translated_subnet)

## Summary

Creating a `cato_lan_interface` on a VLAN-trunk LAN interface **without** a `translated_subnet`
fails post-apply with:

```
Error: Provider produced inconsistent result after apply

When applying changes to ...cato_lan_interface.interface["INT_5"], provider
"registry.terraform.io/catonetworks/cato" produced an unexpected new value:
.translated_subnet: was null, but now cty.StringVal("10.200.35.0/24").

This is a bug in the provider, which should be reported in the provider's own issue tracker.
```

The interface itself is created successfully on the tenant — only Terraform's post-apply
consistency check fails, leaving the resource in an errored/partial state.

## Environment

- Provider: `catonetworks/cato` (dev build, Dec 2026).
- Resource: `cato_lan_interface`.
- Scenario: bulk tenant build (socket-bulk-sites / tenant-config modules) creating socket sites whose
  `INT_5` is a VLAN-trunk LAN interface. Account 24720 (`badev5`). Reproduced on ≥2 sites
  (Milwaukee `10.200.35.0/24`, Commerce `10.200.38.0/24`).

## Root cause

The Cato API **auto-assigns the site's native range as the interface's translated (NAT) subnet** for
VLAN-trunk LAN interfaces, even when the `UpdateSocketInterfaceInput` carries no `translatedSubnet`.

On create, the provider:
1. Sends the interface update with `translated_subnet = null` (practitioner configured none).
2. Hydrates state by querying `siteRange` and copying the API-reported `translatedSubnet` into
   `state.translated_subnet` whenever it is non-empty and differs from the interface subnet
   (`convertHydrateLanInterfaceStateValues7` in
   `internal/provider/network/laninterface/converters_lan_interface.go`).

Because the API auto-assigned the native range (e.g. `10.200.35.0/24`), which differs from the
interface's own subnet, the provider stores a non-null value — but the **planned** value was `null`
(the config set none), so Terraform core rejects the apply as inconsistent.

`translated_subnet` is already `Optional + Computed` with `UseStateForUnknown`, but that is not
sufficient: the module/config supplies an explicit (known) `null`, so the planned value is a known
`null` rather than unknown, and any non-null applied value trips the consistency check.

## Expected behavior

When the practitioner did not configure a `translated_subnet`, the provider should not surface the
API's auto-generated native-range translation as resource state (it is a server-side artifact, not a
requested NAT). State should remain `null`, keeping create consistent and avoiding a perpetual diff.

## Fix applied (local)

`internal/provider/network/laninterface/`:

- Added pure helper `resolveTranslatedSubnetState(apiTranslatedSubnet, subnet string, userConfigured bool) types.String`
  (`converters_lan_interface.go`):
  - `userConfigured == false` → always `null` (ignore the API auto-assignment).
  - `userConfigured == true` → surface the API value, except when it is empty or identical to the
    real subnet (identity NAT = "no translation") → `null`.
- `hydrateLanInterfaceState` (`resource_lan_interface.go`) captures `userConfiguredTranslatedSubnet`
  from the incoming plan/state **before** hydration overwrites it, and threads it into
  `convertHydrateLanInterfaceStateValues7`.
- Unit tests: `TestResolveTranslatedSubnetState` (`resource_lan_interface_test.go`) covering the
  auto-assigned-not-configured regression, real NAT round-trip, identity NAT, and empty cases. All
  pass (`go test -mod=mod ./internal/provider/network/laninterface/`).

## Alternative considered

Surface the auto-assigned value as a fully `Computed` attribute (plan it as unknown when config is
null). Rejected: it would show the practitioner a NAT subnet they never asked for and risks diffs if
the interface subnet later changes. Dropping it to `null` matches the resource's existing identity-NAT
heuristic (translated == subnet ⇒ null).

## Related (NOT this provider bug)

A separate, harder failure on a sibling site (Mississauga, native `10.200.32.0/23`) surfaces as a real
API error — `"Real IP range and translated IP range must have the exact same subnet size"` — because
the upstream `terraform-cato-socket-bulk-sites` module assigns INT_5 the **wrong** untagged subnet (it
promotes the first tagged VLAN `10.203.32.0/24` instead of the site native range). The API forces the
translated subnet to the native range (`/23`), which can never match a `/24` real subnet, so the
provider's identity-retry cannot rescue it. That is a module/data fix, tracked separately.
