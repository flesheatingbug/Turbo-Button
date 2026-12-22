#!/bin/sh
# Run by CI in a clean Debian container, as root: installs from a local copy of the release with
# install.sh, then uses the command line the way the README says. $1 = where the release is served.
set -eux
apt-get update -q >/dev/null
apt-get install -y -q curl sudo jq >/dev/null
useradd -m tech && echo 'tech ALL=(ALL) NOPASSWD: ALL' > /etc/sudoers.d/tech
here=$(dirname "$0")

curl -fsSL "$1/install.sh" | TURBO_BASE="$1" sh
turbobutton version
turbobutton help | grep -q 'turbobutton COMMAND'

# As an ordinary user it asks sudo itself; the exit code and JSON must come through.
runuser -u tech -- turbobutton scan
runuser -u tech -- turbobutton scan --json | jq -e '.scan.system.packageManager == "apt-get" and (.fixes | length > 0)'
rc=0; runuser -u tech -- turbobutton scan --nonsense || rc=$?; [ "$rc" = 2 ]

# Nothing changes without a yes.
rc=0; turbobutton fix all </dev/null || rc=$?; [ "$rc" = 1 ]
rc=0; turbobutton run service_disable name=ssh.service --yes || rc=$?; [ "$rc" = 2 ]

turbobutton update --check
turbobutton update --yes
turbobutton update --check | grep 'No system updates'

# A leftover dependency is found and removed; "all" must not include the restart.
apt-get install -y -q tree >/dev/null && apt-mark auto tree
touch -d '30 days ago' /var/tmp/old-file && touch /var/tmp/new-file
turbobutton scan >/dev/null
turbobutton fix all --yes | tee /tmp/fix.log
if command -v tree; then exit 1; fi
if grep 'Restart the PC' /tmp/fix.log; then exit 1; fi
turbobutton clean pkg_cache tmp --yes
[ ! -e /var/tmp/old-file ] && [ -e /var/tmp/new-file ]
turbobutton disk /usr | grep /usr/lib
turbobutton check apt
echo "Debian command line: all good"
