# GCP vSocket HA registration timing

This example uses the same GCP HA module to test startup order. The original
control retains its seven-minute wait. The probe removes the wait in a local
copy and brings up the secondary before the primary. An optional comparison
starts the primary first and waits on its registration status. Each run needs
its own state, unique test site
name, and an unused Cato native LAN CIDR. Run the cases serially if reusing a CIDR
after teardown. The module creates isolated VPCs and two billable VMs. Its WAN
interfaces have external IPs for Cato registration. Management IPs stay private.

The example enables the Cato Cloud Router setting by default. This tests the
`updateHa` path used by NCC during Cato site creation. For this experiment, the
base HA module creates the VMs and load balancer. NCC spokes and BGP sessions
require a separate test with the NCC wrapper.

## Prepare a run

From this directory, copy these files to an empty private directory and prepare
the module from an existing Git checkout. Use a new directory for each run.

```sh
run_dir=$(mktemp -d /tmp/cato-ha-registration.XXXXXXXX)
cp main.tf no-wait.patch watch_registration.py "$run_dir/"
cd "$run_dir"
mkdir module-under-test
git -C "$HA_MODULE_REPO" archive ee4cd288085ea23bfc8bcb3012cee111021c0cfb > ha-module.tar
tar -xf ha-module.tar -C module-under-test
rm ha-module.tar

# Probe only. Leave the control copy as-is.
patch -d module-under-test -p1 < no-wait.patch
```

Set the authorized Cato account, GCP project, unused LAN range and unique site
name via `TF_VAR_cato_account_id`, `TF_VAR_gcp_project`, `TF_VAR_lan_cidr`,
and `TF_VAR_site_name`. The optional `TF_VAR_license_id` selects a test license.
Use Google Application Default Credentials and supply the Cato key as
`CATO_TOKEN` in the process environment. In zsh, a hidden prompt keeps the key
out of shell history.

```zsh
read -rs 'CATO_TOKEN?Cato API key: '
export CATO_TOKEN
unset CATO_PROFILE
export DISABLE_POLICY_RULE_CLEANUP=true
```

Set `TF_CLI_CONFIG_FILE` to a CLI configuration with a filesystem mirror
containing the provider feature build at version 2.1.0. Use the same built
binary in both runs. Keep Terraform debug logging disabled when using a real
token. Review the full plan before applying.

```sh
terraform init
terraform validate
terraform plan
```

## Create the Cato site

In either run, first apply just the Cato site and its dependencies. This
separately tests that both serials are available before either VM exists.

```sh
terraform apply -target='module.vsocket_ha.cato_socket_site.gcp-site'
site_id=$(terraform output -raw site_id)
```

## Control

Run the read-only observer and `terraform apply` in separate terminals with the
same environment. Record when each VM is created and when both sockets register.
The plan creates the secondary VM after the seven-minute wait.

```sh
python3 watch_registration.py "$TF_VAR_cato_account_id" "$(terraform output -raw site_id)" --wait-ha --seconds 1200
```

## No-wait, secondary first

Apply the secondary VM target in the patched copy. Terraform should plan
the Cato site and the secondary VM's dependencies with no primary VM.

```sh
terraform plan -target='module.vsocket_ha.google_compute_instance.secondary_vsocket[0]'
terraform apply -target='module.vsocket_ha.google_compute_instance.secondary_vsocket[0]'
python3 watch_registration.py "$TF_VAR_cato_account_id" "$site_id" --observe-only --seconds 90
```

Confirm that the secondary VM exists and the primary VM has yet to be created.
Start the observer again in one terminal and run the full apply in another
terminal with the same environment and working directory.

```sh
python3 watch_registration.py "$TF_VAR_cato_account_id" "$(terraform output -raw site_id)" --wait-ha
terraform apply    # run in the other terminal
```

The observer samples registration status and software version every ten
seconds. With `--wait-ha` it also requires the account snapshot to report HA
Ready. If the key only has site permissions, run without `--wait-ha` and check
HA Ready in CMA. For proof of retry, correlate the first secondary
registration attempt and its `pending` response in registration logs. A
pre-registration status sample alone does not prove that a request was sent.
Repeat with the production module's boot image and Cloud Router setting if
either differs from the first run. Review and run `terraform destroy` in each
test directory after recording results.

## Compare with primary-first registration

Use a separate copy with the same no-wait patch and matching settings. Target
only the primary VM, wait for its registration through the read-only API, and
then run the full plan and apply to create the secondary.

```sh
terraform apply -target='module.vsocket_ha.google_compute_instance.primary_vsocket'
site_id=$(terraform output -raw site_id)
python3 watch_registration.py "$TF_VAR_cato_account_id" "$site_id" --until-primary
terraform apply
```

Observe both sockets afterward with `--wait-ha`. This compares the two startup
orders while keeping the Cato site configuration and GCP topology equivalent.

## How to interpret results

| Observation | Implication |
| --- | --- |
| Site creation completes with neither VM present | Provider creation can end after both serials are available and HA settings have been accepted. |
| Site creation fails on the Cloud Router mutation before either VM exists | Check that exact API error. If the API requires live firmware, retrying inside site creation cannot satisfy a prerequisite that depends on the site's VM outputs. |
| Secondary attempts registration early, then registers and HA becomes Ready after the primary comes up | Remove the module sleep and rely on the vSocket's retry. |
| Secondary fails to recover after primary registration | Capture the registration error and firmware versions. If primary-first startup is required, use a bounded wait on observable primary readiness. |
| Both sockets register, but HA is not Ready | Check the WAN, keepalive and version indicators. Compare with a primary-first run before attributing the failure to timing. |
