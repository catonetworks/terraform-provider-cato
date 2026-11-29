"""Record Cato vSocket registration and firmware status as timestamped JSON."""

import argparse
import datetime
import json
import os
import sys
import time
import urllib.error
import urllib.request


API_URL = "https://api.catonetworks.com/api/v1/graphql2"
QUERY = """
query TimingRegistration(
  $accountID: ID!, $input: SiteSocketConfigurationInput!, $siteIDs: [ID!], $includeHA: Boolean!
) {
  site(accountId: $accountID) {
    siteSocketConfiguration(input: $input) {
      primarySocketConfiguration { socketInfo { registrationStatus version } }
      secondarySocketConfiguration { socketInfo { registrationStatus version } }
    }
  }
  accountSnapshot(accountID: $accountID) @include(if: $includeHA) {
    sites(siteIDs: $siteIDs) { haStatus { readiness wanConnectivity keepalive socketVersion } }
  }
}
"""


class RejectRedirects(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


def read_registration(client, account_id, site_id, token, include_ha):
    body = {
        "query": QUERY,
        "variables": {
            "accountID": account_id,
            "input": {"site": {"by": "ID", "input": site_id}},
            "siteIDs": [site_id],
            "includeHA": include_ha,
        },
    }
    request = urllib.request.Request(
        API_URL,
        data=json.dumps(body).encode(),
        headers={"content-type": "application/json", "x-api-key": token},
    )
    with client.open(request, timeout=10) as response:
        payload = json.load(response)
    if not isinstance(payload, dict) or payload.get("errors"):
        raise ValueError("Cato rejected the registration status query")
    data = payload["data"]
    config = data["site"]["siteSocketConfiguration"]
    status = {}
    for role in ("primary", "secondary"):
        socket = (config.get(f"{role}SocketConfiguration") or {}).get("socketInfo") or {}
        status[role] = {
            "registrationStatus": socket.get("registrationStatus"),
            "version": socket.get("version"),
        }
    if include_ha:
        sites = (data["accountSnapshot"] or {}).get("sites") or []
        status["ha"] = (sites[0].get("haStatus") or {}) if sites else {}
    return status


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("account_id")
    parser.add_argument("site_id")
    parser.add_argument("--seconds", type=int, default=600)
    parser.add_argument("--observe-only", action="store_true", help="Sample for the full duration")
    parser.add_argument("--wait-ha", action="store_true", help="Also observe and wait for HA readiness")
    parser.add_argument("--until-primary", action="store_true", help="Succeed when the primary registers")
    args = parser.parse_args()
    token = os.environ.get("CATO_TOKEN")
    if not token:
        parser.error("set CATO_TOKEN in the environment")
    if args.seconds < 1:
        parser.error("--seconds must be positive")

    client = urllib.request.build_opener(RejectRedirects())
    required_roles = ("primary",) if args.until_primary else ("primary", "secondary")
    deadline = time.monotonic() + args.seconds
    observed = False
    while True:
        timestamp = datetime.datetime.now(datetime.timezone.utc).isoformat()
        try:
            status = read_registration(client, args.account_id, args.site_id, token, args.wait_ha)
        except urllib.error.HTTPError as error:
            if error.code not in (429, 502, 503, 504):
                sys.exit(f"Cato registration query returned HTTP {error.code}")
            print(f"{timestamp} Cato registration query returned HTTP {error.code}", file=sys.stderr)
        except (urllib.error.URLError, TimeoutError):
            print(f"{timestamp} Cato registration query temporarily unavailable", file=sys.stderr)
        except (KeyError, AttributeError, TypeError, ValueError):
            sys.exit("Cato did not return the requested registration fields; check API access")
        else:
            observed = True
            print(json.dumps({"timestamp": timestamp, **status}), flush=True)
            registered = all(status[role]["registrationStatus"] == "REGISTERED" for role in required_roles)
            ready = not args.wait_ha or status["ha"].get("readiness") == "ready"
            if not args.observe_only and registered and ready:
                return 0
        remaining = deadline - time.monotonic()
        if remaining <= 0:
            return 0 if args.observe_only and observed else 1
        time.sleep(min(10, remaining))


if __name__ == "__main__":
    sys.exit(main())
