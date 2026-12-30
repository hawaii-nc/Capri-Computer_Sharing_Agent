#!/usr/bin/env bash
# Installs Capri on a Raspberry Pi. Run from a copy of the repo:  sudo capri-pi/deploy/install.sh
# Set CAPRI_NO_SERVICE=1 to skip systemd.
set -euo pipefail
[ "$(id -u)" = 0 ] || { echo "Run this with sudo."; exit 1; }
here=$(cd "$(dirname "$0")/.." && pwd)
user=${SUDO_USER:-root}
home=$(getent passwd "$user" | cut -d: -f6)

if ! python3 -c 'import sys; sys.exit(sys.version_info < (3, 11))' 2>/dev/null || ! python3 -c 'import ensurepip' 2>/dev/null; then
  apt-get update && apt-get install -y python3 python3-venv
fi
python3 -c 'import sys; sys.exit(sys.version_info < (3, 11))' || { echo "Capri needs Python 3.11 or newer. Use Raspberry Pi OS Bookworm or Trixie."; exit 1; }

python3 -m venv /opt/capri
/opt/capri/bin/pip install --quiet --upgrade "$here[train]"
ln -sf /opt/capri/bin/capri /usr/local/bin/capri
install -d -m 700 -o "$user" -g "$(id -gn "$user")" "$home/.capri"

if [ -z "${CAPRI_NO_SERVICE:-}" ]; then
  sed -e "s|@USER@|$user|g" -e "s|@HOME@|$home|g" "$here/deploy/capri.service" > /etc/systemd/system/capri.service
  systemctl daemon-reload
  systemctl enable --now capri
fi
echo "Capri is installed for $user. Next: capri status, then capri pair."
