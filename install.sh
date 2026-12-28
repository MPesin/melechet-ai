#!/usr/bin/env bash
# Installs Melechet AI on this computer, or updates it after a "git pull".
#   ./install.sh          # as yourself, not with sudo: it asks for sudo when it needs it
#
# It checks Docker, creates the settings (.env), the data folder and the
# encryption key if there are none, builds and starts the containers, and
# makes your account. Safe to run again: it never changes a .env that exists,
# your data or an account.
set -euo pipefail
cd "$(dirname "$0")"
. scripts/lib.sh

say() { printf '\n%s\n' "$*"; }
stop() { printf '\n%s\n' "$*" >&2; exit 1; }
yes() { # yes QUESTION: true when the answer is yes
	local answer
	read -r -p "$1 [y/N] " answer || return 1
	[[ "$answer" =~ ^[Yy] ]]
}

[ "$(uname -s)" = Linux ] || stop "Melechet AI runs on Linux. On another system, install it in a Linux virtual machine."
[ "$(id -u)" -ne 0 ] || stop "Run this as yourself, without sudo. It asks for sudo when it needs it."
for tool in curl openssl git; do
	command -v "$tool" >/dev/null || stop "$tool is missing. Install it with your system's package manager, then run this again."
done

# --- Docker ---
if ! command -v docker >/dev/null; then
	say "Docker is not installed."
	command -v apt-get >/dev/null || stop "Install Docker Engine with its Compose plugin (https://docs.docker.com/engine/install/), then run this again."
	yes "Install it now from Docker's own package repository (uses sudo)?" || stop "Install Docker, then run this again."
	sudo scripts/install-docker.sh </dev/null
fi
docker compose version >/dev/null 2>&1 || stop "Docker's Compose plugin is missing: https://docs.docker.com/compose/install/linux/"
if ! docker info >/dev/null 2>&1; then
	sudo docker info >/dev/null 2>&1 || stop "Docker is not running. Start it (sudo systemctl start docker), then run this again."
	me="$(id -un)"
	if ! id -nG "$me" | grep -qw docker; then
		say "Your user may not use Docker yet. Members of the docker group can control this whole computer, as with sudo."
		yes "Add $me to the docker group?" || stop "Without it Melechet AI cannot be installed."
		sudo usermod -aG docker "$me"
	fi
	stop "Your user is in the docker group from your next login. Log out and in again, then run this again."
fi
# The app starts its agents' containers through this socket.
if [ ! -S /var/run/docker.sock ] || docker info --format '{{.SecurityOptions}}' | grep -q rootless || ! getent group docker >/dev/null; then
	stop "This needs the ordinary Docker Engine, not Docker Desktop or rootless Docker: https://docs.docker.com/engine/install/"
fi

# --- Settings, data folder, encryption key ---
if [ ! -e .env ]; then
	say "Creating the settings, the data folder and the encryption key (uses sudo)."
	scripts/init-env.sh >/dev/null # as you, so that the file is yours
	sudo scripts/setup-host.sh </dev/null
fi
[ -r .env ] || stop "You cannot read .env. Make it yours with: sudo chown $(id -un) .env"
if [ -z "$(setting DOCKER_GID)" ]; then
	stop "The setup is not finished. Run: sudo scripts/setup-host.sh   and then this again."
fi

# --- Build and start ---
say "Building. The first time takes several minutes."
docker compose --profile build build orchestrator worker </dev/null
say "Starting."
docker compose up -d </dev/null || stop "It did not start. If a port is in use, choose another HTTP_PORT or HTTPS_PORT in .env, then run this again."
domain="$(setting APP_DOMAIN)" port="$(setting HTTPS_PORT)"
port="${port:-8767}"
address="https://$domain:$port"
[ "$port" != 443 ] || address="https://$domain"
for _ in $(seq 120); do
	# Only asks whether it answers; scripts/verify.sh checks the certificate.
	if curl -skf -m 5 -o /dev/null --resolve "$domain:$port:127.0.0.1" "$address/healthz"; then up=1; break; fi
	sleep 1
done
[ -n "${up:-}" ] || stop "It started but does not answer. See what it says with: docker compose logs orchestrator"

# --- The first account ---
accounts="$(docker compose exec -T postgres psql -U postgres -d app_public -Atc 'select count(*) from users' </dev/null)"
if [ "$accounts" = 0 ]; then
	say "Now your account. It stays on this computer; the address is only what you sign in with."
	read -r -p "Email address: " email || stop "No account was made. Run this again to make one."
	read -r -p "Your name: " name || true
	tty=(); [ -t 0 ] || tty=(-T)
	for try in 1 2 3; do
		if docker compose exec "${tty[@]}" orchestrator orchestrator account add "$email" "$name"; then break; fi
		[ "$try" -lt 3 ] && [ -t 0 ] || stop "No account was made. Run this again to try once more."
	done
fi

say "Melechet AI is running: $address"
if [ "$domain" = localhost ]; then
	echo "Your browser warns about the certificate the first time, because this computer made it. Accept it."
fi
echo "Then open Settings and save your Anthropic or OpenAI API key: agents work only with one."
echo "To stop it: docker compose down    To check it: scripts/verify.sh"
