# cato_connection_sla_site_settings

- Package `connectionslasitesettings`. Site-scoped resource with a replacement-only numeric site ID under the configured account.
- Read and import use `networkConfig.connectionSla.siteSettings` with an exact ID reference. A null response at that field means full inheritance. Import takes a numeric site ID and adopts all existing override groups.
- Create and update use `networkConfig.connectionSla.updateSiteSettings` with one site. Configured groups own overrides, and omitted managed groups restore inheritance. Destroy clears only owned groups through the same mutation.
- Both resource schemas share the SLA fields in `internal/provider/shared/networkconfig/schema_connection_sla.go`. Site groups are optional, their fields are optional and computed, and each configured group needs at least one field. Refresh projects only owned groups. Create and update refuse to take over pre-existing unmanaged groups.
- The API derives the saved threshold mode. When confirmed read-back shows `SMART` after an explicit `CUSTOM` request, keep the observed owned groups in Terraform state and report the mismatch. The user can correct the configuration or destroy the resource without leaving an unmanaged override.
- For structured backend errors on the site lookup, verify parent absence with an exact account-scoped entity lookup. Permission, transient, and malformed responses preserve state and surface diagnostics.
- Refresh and import require Connection SLA VIEW. Writes and destroy require EDIT.
