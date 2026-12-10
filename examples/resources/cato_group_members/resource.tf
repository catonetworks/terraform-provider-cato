// Add members to an existing group
resource "cato_group_members" "members" {
  group_name = "kitchen sink group"

  # Domains and FQDNs use their literal value as the name.
  members = [
    {
      id   = "12345"
      type = "FLOATING_SUBNET"
    },
    {
      id   = "12345"
      type = "GLOBAL_IP_RANGE"
    },
    {
      id   = "12345"
      type = "HOST"
    },
    {
      id   = "12345"
      type = "NETWORK_INTERFACE"
    },
    {
      id   = "12345"
      type = "SITE"
    },
    {
      id   = "AbCdE12345="
      type = "SITE_NETWORK_SUBNET"
    },
    # Optional content members for accounts with Advanced Group content enabled.
    # { type = "DOMAIN", name = "example.com" },
    # { type = "FQDN", name = "api.example.com" },
    # { type = "APPLICATION", id = "zoom" },
    # { type = "APPLICATION_CATEGORY", id = "business_systems" },
    # { type = "CUSTOM_APPLICATION", id = "custom-application-id" },
    # { type = "SERVICE", id = "ftp" },
  ]
}
