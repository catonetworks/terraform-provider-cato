# cato_connection_sla_settings

- Package `connectionslasettings`. Account-scoped singleton identified in Terraform by the provider account ID. The public API returns a separate opaque settings ID.
- Read and import use the public GraphQL query `networkConfig.connectionSla.settings`. Import accepts the provider account ID and performs no mutation.
- Create and update use `networkConfig.connectionSla.updateSettings`, followed by account read-back. Destroy drops Terraform ownership and preserves the saved settings.
- Both resource schemas share the field definitions in `internal/provider/shared/networkconfig/schema_connection_sla.go`. Account groups and their fields are optional and computed. Send only configured changes. Omission preserves the saved value, and explicit zero and false remain patch values.
- `SMART` resets thresholds, and the API derives the saved mode from the resulting values. Default-equivalent thresholds read as `SMART`. Disabling link exclusion clears its duration. Disabling reconnect preserves its interval.
- Refresh and import require Connection SLA VIEW. Writes require EDIT. The SDK must contain the generated account read.
