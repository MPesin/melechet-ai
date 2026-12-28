#!/usr/bin/env bash
# Installs Melechet AI on this computer, or updates it.
#   curl -fsSL https://raw.githubusercontent.com/MPesin/melechet-ai/main/install.sh | bash
#   ./install.sh          # the same, in a folder that already has the project
# Run it as yourself, not with sudo: it asks for sudo when it needs it.
#
# Without the project beside it, it downloads it with git to ~/melechet-ai
# (MELECHET_DIR chooses another folder) and goes on from there. Then it
# checks Docker, creates the settings (.env), the data folder and the
# encryption key if there are none, builds and starts the containers, and
# makes your account. Safe to run again: it never changes a .env that exists,
# your data or an account.
set -euo pipefail
say() { printf '\n%s\n' "$*"; }
stop() { printf '\n%s\n' "$*" >&2; exit 1; }
yes() { # yes QUESTION: true when the answer is yes
	local answer
	read -r -p "$1 [y/N] " answer || return 1
	[[ "$answer" =~ ^[Yy] ]]
}

need() { # need TOOL...: stops, or installs with the person's consent, what is missing
	local tool missing=()
	for tool in "$@"; do command -v "$tool" >/dev/null || missing+=("$tool"); done
	[ ${#missing[@]} -gt 0 ] || return 0
	say "Missing: ${missing[*]}."
	command -v apt-get >/dev/null || stop "Install it with your system's package manager, then run this again."
	yes "Install it now (uses sudo)?" || stop "Install it, then run this again."
	sudo apt-get update -qq </dev/null
	sudo apt-get install -y -qq "${missing[@]}" </dev/null >/dev/null
}

in_use() { (: <"/dev/tcp/127.0.0.1/$1") 2>/dev/null; }
free_port() { # free_port FIRST [NOT_THIS]: the first port from FIRST that nothing uses
	local port="$1"
	while in_use "$port" || [ "$port" = "${2:-}" ]; do port=$((port + 1)); done
	echo "$port"
}

# choose_ports asks where the app should be, unless HTTPS_PORT says so
# (curl … | HTTPS_PORT=9443 bash). The second port only sends http://
# addresses on to the first.
choose_ports() {
	local usual answer
	usual="$(free_port 8767)"
	while [ -z "${HTTPS_PORT:-}" ]; do
		read -r -p "Port for the app, at https://localhost:PORT [$usual]: " answer || true
		answer="${answer:-$usual}"
		if ! [[ "$answer" =~ ^[1-9][0-9]{0,4}$ ]] || [ "$answer" -gt 65535 ]; then
			echo "A port is a number from 1 to 65535."
		elif in_use "$answer"; then
			echo "Something else on this computer uses port $answer."
		else
			HTTPS_PORT="$answer"
		fi
	done
	HTTP_PORT="${HTTP_PORT:-$(free_port 8766 "$HTTPS_PORT")}"
}

# home_setup FOLDER does for Docker Desktop what scripts/setup-host.sh does for
# Docker Engine, without sudo: everything is in a folder of yours.
home_setup() {
	local home="$1" socket=/var/run/docker.sock found
	mkdir -p "$home/data/projects" "$home/data/work"
	chmod 700 "$home"
	# The app starts containers that use its folders, by the same path. Try that.
	echo works >"$home/data/probe"
	found="$(docker run --rm -v $socket:$socket docker:cli docker run --rm -v "$home/data:/probe" alpine:3 cat /probe/probe </dev/null 2>/dev/null || true)"
	rm -f "$home/data/probe"
	[ "$found" = works ] || stop "Containers started by the app cannot see $home here. On Windows, turn off Docker Desktop's integration with this Linux, and run this again: it then installs Docker inside it. On a Mac, allow your home folder in Docker Desktop: Settings, Resources, File sharing."
	if [ ! -s "$home/master.key" ]; then
		(umask 077 && openssl rand -base64 32 >"$home/master.key")
		echo "Created the encryption key $home/master.key. Keep a copy of it somewhere safe."
	fi
	DATA_DIR="$home/data" MASTER_KEY_FILE="$home/master.key" \
		DOCKER_GID="$(docker run --rm -v $socket:$socket alpine:3 stat -c %g $socket </dev/null)" \
		scripts/init-env.sh >/dev/null
}

# only_copy FOLDER stops when Melechet AI is installed in another folder: two
# copies would share their containers and databases, and neither would work.
only_copy() {
	local other
	other="$(docker ps -a --filter label=com.docker.compose.project=melechet-ai \
		--format '{{.Label "com.docker.compose.project.working_dir"}}' 2>/dev/null | sort -u | grep -vxF "$1" | head -1 || true)"
	[ -z "$other" ] || stop "Melechet AI is already installed on this computer, in $other. To update it: cd $other && git pull && ./install.sh"
}

# download fetches the project, or its newest version, and goes on with the
# install.sh in it.
download() {
	local dir="${MELECHET_DIR:-$HOME/melechet-ai}" from="${MELECHET_REPO:-https://github.com/MPesin/melechet-ai.git}"
	# Read from a pipe, this script is its own standard input: ask at the terminal.
	{ : </dev/tty; } 2>/dev/null || stop "This asks questions, so run it in a terminal."
	exec 3</dev/tty
	need git <&3
	only_copy "$dir"
	if [ -d "$dir/.git" ] && [ -e "$dir/install.sh" ]; then
		say "Updating $dir."
		git -C "$dir" pull -q --ff-only </dev/null || stop "$dir has changes of its own, so it was not updated. See: git -C $dir status"
	elif [ -e "$dir" ]; then
		stop "$dir exists and is something else. Choose another folder: curl … | MELECHET_DIR=/path/to/folder bash"
	else
		say "Downloading Melechet AI to $dir."
		git clone -q "$from" "$dir" </dev/null
	fi
	cd "$dir"
	exec ./install.sh <&3
}

# Everything is in functions, so that a download cut short does nothing.
main() {
	case "$(uname -s)" in
	Linux | Darwin) ;;
	*) stop "On Windows, run this inside WSL2: open Ubuntu from the Start menu (install it with: wsl --install), and paste the command there." ;;
	esac
	[ "$(id -u)" -ne 0 ] || stop "Run this as yourself, without sudo. It asks for sudo when it needs it."

	here="$(dirname "${BASH_SOURCE[0]:-}")"
	if [ -z "${BASH_SOURCE[0]:-}" ] || [ ! -e "$here/compose.yml" ]; then
		download
	fi
	cd "$here"
	. scripts/lib.sh
	need curl openssl git

	# --- Docker ---
	if ! command -v docker >/dev/null; then
		say "Docker is not installed."
		[ "$(uname -s)" != Darwin ] || stop "Install Docker Desktop (https://docs.docker.com/desktop/setup/install/mac-install/), start it, then run this again."
		command -v apt-get >/dev/null || stop "Install Docker Engine with its Compose plugin (https://docs.docker.com/engine/install/), then run this again."
		yes "Install it now from Docker's own package repository (uses sudo)?" || stop "Install Docker, then run this again."
		sudo scripts/install-docker.sh </dev/null
	fi
	docker compose version >/dev/null 2>&1 || stop "Docker's Compose plugin is missing: https://docs.docker.com/compose/install/linux/"
	if ! docker info >/dev/null 2>&1; then
		[ "$(uname -s)" != Darwin ] || stop "Docker is not running. Start Docker Desktop, then run this again."
		sudo docker info >/dev/null 2>&1 || stop "Docker is not running. Start it (sudo systemctl start docker), then run this again."
		me="$(id -un)"
		if ! id -nG "$me" | grep -qw docker; then
			say "Your user may not use Docker yet. Members of the docker group can control this whole computer, as with sudo."
			yes "Add $me to the docker group?" || stop "Without it Melechet AI cannot be installed."
			sudo usermod -aG docker "$me"
		fi
		# Being in the group counts from the next login; sg starts a shell that has it now.
		if [ -z "${MELECHET_IN_GROUP:-}" ] && command -v sg >/dev/null; then
			MELECHET_IN_GROUP=1 exec sg docker -c ./install.sh
		fi
		stop "Your user is in the docker group from your next login. Log out and in again, then run this again."
	fi
	if docker info --format '{{.SecurityOptions}}' | grep -q rootless; then
		stop "This does not work with rootless Docker, which cannot give the app the access it needs."
	fi
	# Docker Desktop runs containers in a virtual machine, which sees your home
	# folder but not the system's folders, and takes care of who owns the files.
	desktop=""
	case "$(uname -s) $(docker info --format '{{.OperatingSystem}}')" in Darwin* | *"Docker Desktop"*) desktop=1 ;; esac
	if [ -z "$desktop" ] && ! getent group docker >/dev/null; then
		stop "This computer has no docker group. Create it (sudo groupadd docker), restart Docker, then run this again."
	fi

	only_copy "$PWD"
	if [ ! -e .env ] && docker volume inspect melechet-ai_postgres_data >/dev/null 2>&1; then
		stop "Docker still holds the databases of an earlier installation, which need that installation's .env. Copy it to $PWD/.env, then run this again."
	fi

	# --- Settings, data folder, encryption key ---
	if [ ! -e .env ]; then
		choose_ports
		export HTTP_PORT HTTPS_PORT
		if [ -n "$desktop" ]; then
			say "Creating the settings, the data folder and the encryption key, in $HOME/.melechet-ai."
			home_setup "$HOME/.melechet-ai"
		else
			say "Creating the settings, the data folder and the encryption key (uses sudo)."
			scripts/init-env.sh >/dev/null # as you, so that the file is yours
			sudo scripts/setup-host.sh </dev/null
		fi
	fi
	unset HTTP_PORT HTTPS_PORT # from here on .env decides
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
			if docker compose exec ${tty[@]+"${tty[@]}"} orchestrator orchestrator account add "$email" "$name"; then break; fi
			[ "$try" -lt 3 ] && [ -t 0 ] || stop "No account was made. Run this again to try once more."
		done
	fi

	say "Melechet AI is running: $address"
	if [ "$domain" = localhost ]; then
		echo "Your browser warns about the certificate the first time, because this computer made it. Accept it."
	fi
	echo "Then open Settings and save your Anthropic or OpenAI API key: agents work only with one."
	echo "To stop it: docker compose down    To check it: scripts/verify.sh    (in $PWD)"
	[ -z "${MELECHET_IN_GROUP:-}" ] || echo "Log out and in once before you use the docker command yourself."
}

main "$@"
