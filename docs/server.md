# Running Melechet AI on a server

For several people, over the internet. To use it alone on your own computer,
the [README](../README.md#install) is all you need.

## Set the server up

A fresh Ubuntu 24.04+ VM that you reach over
SSH. Harden it first, as root:

```
scripts/harden.sh --admin NAME       # SSH keys only, ufw, fail2ban, automatic upgrades,
                                     # and a sudo user NAME with root's SSH keys
# log in as NAME in a second terminal before going on, then:
sudo scripts/harden.sh --disable-root-login
sudo scripts/install-docker.sh
sudo usermod -aG docker NAME         # then log out and in again
scripts/init-env.sh                  # .env, with fresh passwords
sudo scripts/setup-host.sh           # the data folder and the master key
docker compose build orchestrator worker
docker compose up -d
sudo scripts/verify.sh --server      # also checks SSH, the firewall and fail2ban
```

You can run `harden.sh` again safely. `SSH_ALLOW_FROM=<your address>` limits
SSH to that address. The firewall opens only 22, 80 and 443. Ports that
Docker publishes bypass ufw, which is why only Caddy publishes any.

At first the app still listens on the server's `127.0.0.1` only. Reach it
through an SSH tunnel: `ssh -L 8767:127.0.0.1:8767 NAME@server`, then
open `https://localhost:8767` on your computer. To serve it on a real
domain, follow "Going public" in `.env`.

## First sign-in

Make your own account, which is the platform's admin (it asks for a
password):

```
docker compose exec orchestrator orchestrator account add you@example.com "Your Name"
```

Sign in at `https://localhost:8767`. Open **Settings**, save your Anthropic or OpenAI
API key (the platform has no key of its own, and no agent works until a
person has saved theirs), and turn on two-factor sign-in.

Sign-in is the platform's own: email and password, Sign in with Google, and
a code from an authenticator app ([docs/sign-in.md](sign-in.md)). No
other account is made until the admin opens sign-up on the **Admin** page
(or `SIGNUP=open` is set before the first start). Then people create
accounts with an email address, which needs an email service (`SMTP_*` in
`.env`), or with Google (`GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET`).

## Before you open sign-up

Opening sign-up lets strangers run code on your server. Do these first:

1. **Run workers under gVisor**: `scripts/install-gvisor.sh`, then
   `WORKER_RUNTIME=runsc` in `.env`. Without it a worker shares the host's
   kernel with a process that holds the Docker socket.
2. **Set up email** (`SMTP_*` in `.env`, then **Admin** → **Send a test
   email**), so people can create accounts with an email address and reset
   a forgotten password. An account exists only once its owner followed
   the link sent to their address, because invitations are matched by
   address. Sign-up has no captcha yet: the limits per network address and
   per email address ([sign-in.md](sign-in.md)) are what stops a flood.
3. **Back up**: `scripts/backup.sh /path` from a daily timer, copied off the
   server. Keep the master key somewhere else than the backups. Restore
   once on a spare machine before you rely on it.
4. **Publish terms of use and a privacy notice.** They should say that each
   person is Anthropic's or OpenAI's customer for model usage, pays that
   company directly and must follow its usage policy; what you store; and how to
   delete an account (Settings does it).
5. **Check the limits** in `.env` against your server: `MAX_CONCURRENT_RUNS`,
   `MAX_RUNS_PER_PERSON`, `MAX_PROJECTS_PER_PERSON`, `EGRESS_MAX_MB_PER_RUN`,
   `MAX_REPO_MB`.
6. `ALLOW_FAKE_PROVIDER` must be unset.

Not built yet, and worth knowing before strangers arrive: tickets' text,
project memory and artifact text are not encrypted at rest (transcripts,
messages, briefs, profiles and API keys are); the master key is a file on
the server, not in a key service; there is no export of an account's data.

After changing code: `docker compose build orchestrator worker && docker compose up -d`.
