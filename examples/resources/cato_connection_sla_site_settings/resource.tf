resource "cato_connection_sla_site_settings" "example" {
  site_id = "9876"

  # Only configured groups are managed. Other groups retain their existing settings.
  active_passive_thresholds = {
    mode = "SMART"
  }

  active_active_thresholds = {
    latency_ms = 250
    # exclude_link               = true
    # exclusion_duration_seconds = 60
  }

  last_resort_link = {
    activate_after_seconds = 0
  }

  # keepalive = {
  #   primary_interval_seconds = 5
  # }

  # reconnect_to_preferred_pop = {
  #   enabled          = true
  #   interval_minutes = 60
  # }
}
