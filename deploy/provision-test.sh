#!/bin/sh

# Provision the isolated Stage 1 TEST instance on the authorised LXC.
# Run as root and pass the exact Tailscale HTTPS origin and reviewed binary.
set -eu

test_origin=${1:-}
binary=${2:-}

if [ "$(/usr/bin/id -u)" -ne 0 ]; then
	echo 'Run this script as root.' >&2
	exit 1
fi
if [ -z "$test_origin" ] || [ -z "$binary" ] || [ ! -x "$binary" ]; then
	echo 'Usage: deploy/provision-test.sh https://TAILSCALE-NAME.ts.net:8443 /absolute/path/to/family-budget-binary' >&2
	exit 1
fi
case "$binary" in
	/*) ;;
	*) echo 'The release binary path must be absolute.' >&2; exit 1 ;;
esac

for utility in /usr/bin/id /usr/sbin/useradd /usr/bin/systemctl /usr/bin/tailscale /usr/sbin/runuser /usr/bin/python3 /usr/bin/install /usr/bin/getent /usr/bin/grep /usr/bin/chown /usr/bin/chmod /usr/bin/env /usr/bin/dirname; do
	if [ ! -x "$utility" ]; then
		echo "Required utility is unavailable: $utility" >&2
		exit 1
	fi
done

test_dns_name=$(/usr/bin/python3 - "$test_origin" <<'PY'
import sys
from urllib.parse import urlsplit

url = urlsplit(sys.argv[1])
if url.scheme != "https" or not url.hostname or url.port != 8443 or url.path or url.query or url.fragment or url.username or url.password:
    raise SystemExit("TEST origin must be an HTTPS Tailscale hostname on port 8443, with no path")
print(url.hostname.lower() + ".")
PY
)
/usr/bin/tailscale status --json | /usr/bin/python3 -c '
import json, sys
status = json.load(sys.stdin)
self = status.get("Self", {})
if not self.get("Online") or self.get("DNSName") != sys.argv[1]:
    raise SystemExit("Expected online Tailscale node " + sys.argv[1])
' "$test_dns_name"


if /usr/bin/tailscale serve status | /usr/bin/grep -Fq "$test_origin"; then
	echo 'Tailscale HTTPS port 8443 already has a route; inspect it before proceeding.' >&2
	exit 1
fi

for path in \
	/etc/family-budget/test.env \
	/etc/systemd/system/family-budget@.service \
	/opt/family-budget \
	/var/lib/family-budget-test \
	; do
	if [ -e "$path" ]; then
		echo "Refusing to replace existing TEST path: $path" >&2
		exit 1
	fi
done
if /usr/bin/getent passwd family-budget-test >/dev/null; then
	echo 'The family-budget-test account already exists; inspect it before proceeding.' >&2
	exit 1
fi
if /usr/bin/systemctl is-active --quiet family-budget@test.service; then
	echo 'The TEST service is already active; refusing to replace it.' >&2
	exit 1
fi

/usr/sbin/useradd --system --user-group --home-dir /var/lib/family-budget-test --shell /usr/sbin/nologin family-budget-test
/usr/bin/install -d -o root -g root -m 0755 /opt/family-budget/bin
/usr/bin/install -o root -g root -m 0755 "$binary" /opt/family-budget/bin/family-budget
/usr/bin/install -d -o root -g root -m 0700 /etc/family-budget
/usr/bin/install -d -o family-budget-test -g family-budget-test -m 0700 /var/lib/family-budget-test
script_dir=$(CDPATH= cd -- "$(/usr/bin/dirname -- "$0")" && pwd)
/usr/bin/install -o root -g root -m 0644 "$script_dir/family-budget@.service" /etc/systemd/system/family-budget@.service

/usr/bin/python3 - /etc/family-budget/test.env "$test_origin" <<'PY'
import os
import secrets
import sys

path, origin = sys.argv[1:]
content = (
    "FAMILY_BUDGET_ENV=TEST\n"
    f"FAMILY_BUDGET_ORIGIN={origin}\n"
    f"FAMILY_BUDGET_SESSION_KEY={secrets.token_hex(32)}\n"
).encode()
fd = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
with os.fdopen(fd, "wb") as env_file:
    env_file.write(content)
PY
/usr/bin/chown root:root /etc/family-budget/test.env
/usr/bin/chmod 0600 /etc/family-budget/test.env

/usr/bin/systemctl daemon-reload
/usr/sbin/runuser -u family-budget-test -- /usr/bin/env FAMILY_BUDGET_ENV=TEST /opt/family-budget/bin/family-budget migrate
/usr/bin/systemctl enable --now family-budget@test.service
/usr/bin/tailscale serve --https=8443 --bg http://127.0.0.1:8081
/usr/bin/systemctl is-active --quiet family-budget@test.service

echo "TEST is running at $test_origin"
echo 'Create the TEST administrator interactively with:'
echo '  /usr/sbin/runuser -u family-budget-test -- /usr/bin/env FAMILY_BUDGET_ENV=TEST /opt/family-budget/bin/family-budget create-admin USERNAME'
