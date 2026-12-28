#!/usr/bin/env bash
# Installs gVisor (runsc) and registers it with Docker, so worker containers
# can run under it: set WORKER_RUNTIME=runsc in .env afterwards and run
# "docker compose up -d".
#
# Why: agents run code that strangers asked for, in containers started by a
# process that holds the Docker socket. With Docker's default runtime a
# worker shares the host's kernel, so a kernel bug is a way out of the
# container and into every person's data. gVisor puts its own kernel, in
# user space, between the worker and the host's.
#
# What it changes on this host: adds gVisor's apt repository, installs the
# "runsc" package, adds the runtime to /etc/docker/daemon.json and reloads
# Docker. A reload does not restart running containers.
#
# NOT YET RUN on the machine this repository was developed on. Read it before
# running it, and follow https://gvisor.dev/docs/user_guide/install/ if any
# step fails: that page is the authority, not this script.
set -euo pipefail
[ "$(id -u)" -eq 0 ] || { echo "run as root" >&2; exit 1; }

if ! command -v runsc >/dev/null 2>&1; then
	apt-get update
	apt-get install -y apt-transport-https ca-certificates curl gnupg
	curl -fsSL https://gvisor.dev/archive.key | gpg --dearmor -o /usr/share/keyrings/gvisor-archive-keyring.gpg
	echo "deb [arch=$(dpkg --print-architecture) signed-by=/usr/share/keyrings/gvisor-archive-keyring.gpg] https://storage.googleapis.com/gvisor/releases release main" \
		>/etc/apt/sources.list.d/gvisor.list
	apt-get update
	apt-get install -y runsc
fi

# Adds {"runtimes": {"runsc": ...}} to /etc/docker/daemon.json, keeping what is there.
runsc install
systemctl reload docker

echo "checking that Docker can start a container under gVisor..."
if docker run --rm --runtime=runsc alpine:3 true; then
	echo "gVisor works. Set WORKER_RUNTIME=runsc in .env, then: docker compose up -d"
else
	echo "Docker could not start a container under gVisor; leave WORKER_RUNTIME empty until this works" >&2
	exit 1
fi
