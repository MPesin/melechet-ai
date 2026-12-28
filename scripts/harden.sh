#!/usr/bin/env bash
# Server hardening for Ubuntu 24.04+. Idempotent: safe to run again.
#
#   sudo scripts/harden.sh                       packages, SSH keys only, ufw, fail2ban, auto upgrades
#   sudo scripts/harden.sh --admin NAME          the above, plus a sudo user NAME with root's SSH keys
#   sudo scripts/harden.sh --disable-root-login  the above, plus PermitRootLogin no
#
# Root login is only disabled when asked for, and only if another sudo user
# already has an SSH key. Log in as that user in a second terminal first.
#
# Optional: SSH_ALLOW_FROM=203.0.113.7 limits port 22 in ufw to that address.
set -euo pipefail

ADMIN_USER=""
DISABLE_ROOT=0
while [ $# -gt 0 ]; do
	case "$1" in
	--admin)
		ADMIN_USER="${2:?--admin needs a user name}"
		shift 2
		;;
	--disable-root-login)
		DISABLE_ROOT=1
		shift
		;;
	*)
		echo "unknown argument: $1" >&2
		exit 2
		;;
	esac
done

[ "$(id -u)" -eq 0 ] || { echo "run as root" >&2; exit 1; }
log() { printf '\n== %s\n' "$*"; }
has_keys() { [ -s "$1/.ssh/authorized_keys" ]; }

log "Packages"
export DEBIAN_FRONTEND=noninteractive
apt-get update -qq
apt-get install -y -qq ufw fail2ban unattended-upgrades >/dev/null

if [ -n "$ADMIN_USER" ]; then
	log "Admin user $ADMIN_USER"
	has_keys /root || { echo "root has no authorized_keys to copy" >&2; exit 1; }
	id "$ADMIN_USER" >/dev/null 2>&1 || adduser --disabled-password --gecos "" "$ADMIN_USER"
	usermod -aG sudo "$ADMIN_USER"
	if getent group docker >/dev/null; then usermod -aG docker "$ADMIN_USER"; fi
	home="$(getent passwd "$ADMIN_USER" | cut -d: -f6)"
	install -d -m 700 -o "$ADMIN_USER" -g "$ADMIN_USER" "$home/.ssh"
	if ! has_keys "$home"; then
		install -m 600 -o "$ADMIN_USER" -g "$ADMIN_USER" /root/.ssh/authorized_keys "$home/.ssh/authorized_keys"
	fi
	# The account has no password, so sudo cannot ask for one.
	echo "$ADMIN_USER ALL=(ALL) NOPASSWD:ALL" >"/etc/sudoers.d/90-$ADMIN_USER"
	chmod 440 "/etc/sudoers.d/90-$ADMIN_USER"
	visudo -cf "/etc/sudoers.d/90-$ADMIN_USER" >/dev/null
fi

log "SSH"
conf=/etc/ssh/sshd_config.d/00-hardening.conf
root_login="prohibit-password"
# Keep an earlier "no" when the script is run again without the flag.
if grep -qsx 'PermitRootLogin no' "$conf"; then root_login="no"; fi
if [ "$DISABLE_ROOT" -eq 1 ]; then
	other=""
	for u in $(getent group sudo | cut -d: -f4 | tr ',' ' '); do
		if has_keys "$(getent passwd "$u" | cut -d: -f6)"; then other="$u"; fi
	done
	[ -n "$other" ] || {
		echo "refusing to disable root login: no sudo user with an SSH key (use --admin NAME first)" >&2
		exit 1
	}
	root_login="no"
else
	has_keys /root || [ "$root_login" = "no" ] || {
		echo "refusing to disable passwords: root has no SSH key" >&2
		exit 1
	}
fi
# sshd uses the first value it reads, so this file must sort before any other drop-in.
cat >"$conf" <<EOF
# Managed by scripts/harden.sh
PasswordAuthentication no
KbdInteractiveAuthentication no
PubkeyAuthentication yes
PermitRootLogin $root_login
PermitEmptyPasswords no
MaxAuthTries 3
X11Forwarding no
EOF
chmod 644 "$conf"
sshd -t
systemctl reload ssh
effective="$(sshd -T | grep -E '^(passwordauthentication|kbdinteractiveauthentication|permitrootlogin) ' | tr '\n' ';')"
echo "$effective"
case "$effective" in
*"passwordauthentication yes"* | *"kbdinteractiveauthentication yes"*)
	echo "password login is still enabled; another sshd config overrides $conf" >&2
	exit 1
	;;
esac

log "Firewall (ufw)"
# Ports published by Docker bypass ufw. Only Caddy publishes ports (80, 443),
# which matches the rules here; no other container may publish one.
ufw default deny incoming >/dev/null
ufw default allow outgoing >/dev/null
if [ -n "${SSH_ALLOW_FROM:-}" ]; then
	ufw delete allow 22/tcp >/dev/null 2>&1 || true
	ufw allow from "$SSH_ALLOW_FROM" to any port 22 proto tcp >/dev/null
else
	ufw allow 22/tcp >/dev/null
fi
ufw allow 80/tcp >/dev/null
ufw allow 443/tcp >/dev/null
ufw --force enable >/dev/null
ufw status verbose

log "fail2ban"
cat >/etc/fail2ban/jail.d/sshd.local <<'EOF'
# Managed by scripts/harden.sh
[sshd]
enabled = true
backend = systemd
maxretry = 5
findtime = 10m
bantime = 1h
EOF
systemctl enable --now fail2ban >/dev/null 2>&1
systemctl restart fail2ban
sleep 2
fail2ban-client status sshd | head -3

log "Unattended upgrades"
cat >/etc/apt/apt.conf.d/20auto-upgrades <<'EOF'
APT::Periodic::Update-Package-Lists "1";
APT::Periodic::Unattended-Upgrade "1";
EOF
systemctl enable --now unattended-upgrades >/dev/null 2>&1
systemctl is-active unattended-upgrades

log "Done"
