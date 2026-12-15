// Add members to an existing group. `cato_group_members` manages membership of a
// group created elsewhere (e.g. a `cato_group` or an existing group), one member
// of every supported type below. Member `type` accepts all 14 types:
//   APPLICATION, APPLICATION_CATEGORY, CUSTOM_APPLICATION, DEVICE, DOMAIN,
//   FLOATING_SUBNET, FQDN, GLOBAL_IP_RANGE, HOST, NETWORK_INTERFACE, SERVICE,
//   SITE, SITE_NETWORK_SUBNET, VLAN.
// Each member is referenced by `id` OR `name` (not both); the other is computed.
resource "cato_group_members" "members" {
  group_name = "kitchen sink group"

  members = [
    # --- Application objects (advanced group member types) ---
    { name = "Netflix", type = "APPLICATION" },
    { name = "Botnets", type = "APPLICATION_CATEGORY" },
    { name = "My Custom App", type = "CUSTOM_APPLICATION" },
    { name = "HTTP", type = "SERVICE" },
    { name = "example.com", type = "DOMAIN" },
    { name = "host.example.com", type = "FQDN" },
    # --- Device posture ---
    { name = "Corporate Windows", type = "DEVICE" },
    # --- Network objects (shown here referenced by id) ---
    { id = "12345", type = "FLOATING_SUBNET" },
    { id = "12345", type = "GLOBAL_IP_RANGE" },
    { id = "12345", type = "HOST" },
    { id = "12345", type = "NETWORK_INTERFACE" },
    { id = "12345", type = "SITE" },
    { id = "AbCdE12345=", type = "SITE_NETWORK_SUBNET" },
    { id = "12345", type = "VLAN" },
  ]
}
