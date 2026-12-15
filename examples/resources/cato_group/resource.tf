// Comprehensive "kitchen sink" group with one member of EVERY supported type,
// referenced by name. Member `type` accepts all 14 group member types:
//   APPLICATION, APPLICATION_CATEGORY, CUSTOM_APPLICATION, DEVICE, DOMAIN,
//   FLOATING_SUBNET, FQDN, GLOBAL_IP_RANGE, HOST, NETWORK_INTERFACE, SERVICE,
//   SITE, SITE_NETWORK_SUBNET, VLAN.
// Specify either `name` or `id` for each member (not both); the other is computed.
resource "cato_group" "group_by_name" {
  name        = "kitchen sink group by name"
  description = "Example group created via Terraform"

  members = [
    # --- Application objects (advanced group member types) ---
    {
      # id = "12345"
      name = "Netflix"
      type = "APPLICATION"
    },
    {
      # id = "botnets"
      name = "Botnets"
      type = "APPLICATION_CATEGORY"
    },
    {
      # id = "12345"
      name = "My Custom App"
      type = "CUSTOM_APPLICATION"
    },
    {
      # id = "12345"
      name = "HTTP"
      type = "SERVICE"
    },
    {
      # id = "12345"
      name = "example.com"
      type = "DOMAIN"
    },
    {
      # id = "12345"
      name = "host.example.com"
      type = "FQDN"
    },
    # --- Device posture ---
    {
      # id = "12345"
      name = "Corporate Windows"
      type = "DEVICE"
    },
    # --- Network objects ---
    {
      # id = "12345"
      name = "Floating Subnet 1"
      type = "FLOATING_SUBNET"
    },
    {
      # id = "12345"
      name = "My Global IP Range"
      type = "GLOBAL_IP_RANGE"
    },
    {
      # id = "12345"
      name = "DC01"
      type = "HOST"
    },
    {
      # id = "12345"
      name = "X1600 Site \\ LAN 01"
      type = "NETWORK_INTERFACE"
    },
    {
      # id = "12345"
      name = "X1600 Site"
      type = "SITE"
    },
    {
      # id = "AbCdE12345="
      name = "X1600 Site \\ LAN Subnet"
      type = "SITE_NETWORK_SUBNET"
    },
    {
      # id = "12345"
      name = "VLAN 100"
      type = "VLAN"
    },
  ]
}

// The same group referenced by id (specify `id` only; `name` is computed).
resource "cato_group" "group_by_id" {
  name        = "kitchen sink group by id"
  description = "Example group created via Terraform"

  members = [
    { id = "12345", type = "APPLICATION" },
    { id = "botnets", type = "APPLICATION_CATEGORY" },
    { id = "12345", type = "CUSTOM_APPLICATION" },
    { id = "12345", type = "SERVICE" },
    { id = "12345", type = "DOMAIN" },
    { id = "12345", type = "FQDN" },
    { id = "12345", type = "DEVICE" },
    { id = "12345", type = "FLOATING_SUBNET" },
    { id = "12345", type = "GLOBAL_IP_RANGE" },
    { id = "12345", type = "HOST" },
    { id = "12345", type = "NETWORK_INTERFACE" },
    { id = "12345", type = "SITE" },
    { id = "AbCdE12345=", type = "SITE_NETWORK_SUBNET" },
    { id = "12345", type = "VLAN" },
  ]
}
