#!/usr/bin/env bash
# Installs Docker Engine and the Compose plugin from Docker's apt repository.
set -euo pipefail
# Docker has a repository for each of these; systems made from them use theirs.
. /etc/os-release
case " $ID ${ID_LIKE:-} " in
*" ubuntu "*) distro=ubuntu codename="${UBUNTU_CODENAME:-$VERSION_CODENAME}" ;;
*" debian "*) distro=debian codename="${DEBIAN_CODENAME:-$VERSION_CODENAME}" ;;
*) echo "this script knows Ubuntu and Debian; for $ID see https://docs.docker.com/engine/install/" >&2; exit 1 ;;
esac
[ "$(id -u)" -eq 0 ] || { echo "run as root" >&2; exit 1; }

export DEBIAN_FRONTEND=noninteractive
apt-get update -qq
apt-get install -y -qq ca-certificates curl >/dev/null
install -m 0755 -d /etc/apt/keyrings
curl -fsSL https://download.docker.com/linux/$distro/gpg -o /etc/apt/keyrings/docker.asc
chmod a+r /etc/apt/keyrings/docker.asc
echo "deb [arch=$(dpkg --print-architecture) signed-by=/etc/apt/keyrings/docker.asc] https://download.docker.com/linux/$distro $codename stable" \
	>/etc/apt/sources.list.d/docker.list
apt-get update -qq
apt-get install -y -qq docker-ce docker-ce-cli containerd.io docker-compose-plugin >/dev/null

# Cap container logs so they cannot fill the disk.
if [ ! -f /etc/docker/daemon.json ]; then
	cat >/etc/docker/daemon.json <<'EOF'
{
  "log-driver": "json-file",
  "log-opts": { "max-size": "10m", "max-file": "3" }
}
EOF
	systemctl restart docker
fi
systemctl enable --now docker >/dev/null 2>&1
docker --version
docker compose version
