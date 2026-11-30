terraform {
  required_version = ">= 1.14"

  required_providers {
    cato = {
      source = "catonetworks/cato"
    }
  }
}

# Supply CATO_BASEURL, CATO_ACCOUNT_ID and CATO_TOKEN through the environment,
# or select a catocli profile using CATO_PROFILE.
provider "cato" {}

variable "socket_id" {
  type        = string
  description = "ID of the connected Socket whose WebUI password will change."
}

# Inject CATO_SOCKET_WEBUI_CURRENT_PASSWORD and CATO_SOCKET_WEBUI_NEW_PASSWORD
# from your secret store into the environment of the Terraform process.
action "cato_socket_webui_update_password" "rotate" {
  config {
    socket_id = var.socket_id
  }
}
