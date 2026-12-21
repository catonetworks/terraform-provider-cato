resource "cato_connection_sla_settings" "example" {
  # SMART resets this group to automatic thresholds.
  active_passive_thresholds = {
    mode = "SMART"
  }

  # Numeric settings let the API derive the mode from the resulting values.
  active_active_thresholds = {
    latency_ms = 250
    # packet_loss_percent         = 10
    # jitter_ms                   = 50
    # exclude_link                = true
    # exclusion_duration_seconds  = 60
  }

  # keepalive = {
  #   primary_interval_seconds = 5
  # }

  # last_resort_link = {
  #   activate_after_seconds = 0
  # }

  # reconnect_to_preferred_pop = {
  #   enabled          = false
  #   interval_minutes = 60
  # }
}
