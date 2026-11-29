terraform {
  required_version = ">= 1.5"

  required_providers {
    cato = {
      source  = "catonetworks/cato"
      version = "= 2.1.0"
    }
    google = {
      source  = "hashicorp/google"
      version = "~> 7.4"
    }
  }
}

variable "gcp_project" {
  type        = string
  description = "Google Cloud test project."
}

variable "cato_account_id" {
  type        = string
  description = "Cato account authorized for temporary test sites."
}

variable "site_name" {
  type        = string
  description = "Unique name for each run, for example timing-ha-probe-01."

  validation {
    condition     = can(regex("^timing-ha-[a-z0-9]+(-[a-z0-9]+)*$", var.site_name)) && length(var.site_name) <= 35
    error_message = "Use a unique name starting with timing-ha-, with at most 35 lowercase ASCII characters."
  }
}

variable "lan_cidr" {
  type        = string
  description = "Unused IPv4 /24 for the Cato native LAN range."

  validation {
    condition     = can(cidrnetmask(var.lan_cidr)) && endswith(var.lan_cidr, "/24")
    error_message = "Provide an unused IPv4 /24 CIDR."
  }
}

variable "configure_cloud_router_bgp" {
  type        = bool
  description = "Send isCloudRouter during site creation to exercise the Cato provisioning path used by NCC."
  default     = true
}

variable "license_id" {
  type        = string
  description = "Optional test-site license."
  default     = null
}

provider "google" {
  project = var.gcp_project
  region  = "us-east1"
}

provider "cato" {
  account_id = var.cato_account_id
  baseurl    = "https://api.catonetworks.com/api/v1/graphql2"
}

module "vsocket_ha" {
  source = "./module-under-test"

  site_name                  = var.site_name
  site_description           = "Temporary vSocket registration timing experiment"
  region                     = "us-east1"
  primary_zone               = "us-east1-b"
  secondary_zone             = "us-east1-c"
  license_id                 = var.license_id
  ha                         = true
  assign_secondary_on_create = true
  configure_cloud_router_bgp = var.configure_cloud_router_bgp
  site_location = {
    city         = "Moncks Corner"
    country_code = "US"
    state_code   = "US-SC"
    timezone     = "America/New_York"
  }

  # Management and WAN each use a dedicated VPC. Only the LAN CIDR is
  # advertised to Cato as the site's native range.
  subnet_mgmt_cidr          = "10.231.1.0/24"
  subnet_wan_cidr           = "10.231.2.0/24"
  subnet_lan_cidr           = var.lan_cidr
  mgmt_network_ip_primary   = "10.231.1.4"
  mgmt_network_ip_secondary = "10.231.1.5"
  wan_network_ip_primary    = "10.231.2.4"
  wan_network_ip_secondary  = "10.231.2.5"
  lan_network_ip_primary    = cidrhost(var.lan_cidr, 4)
  lan_network_ip_secondary  = cidrhost(var.lan_cidr, 5)
  load_balancer_ip          = cidrhost(var.lan_cidr, 6)
  lan_firewall_rule_name    = null
  public_ip_mgmt            = false
  public_ip_wan             = true
}

output "site_id" {
  value = module.vsocket_ha.site_id
}
