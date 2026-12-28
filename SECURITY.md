# Security

## Reporting a problem

Please do not open a public issue. Use **Report a vulnerability** on the
repository's Security tab, or write to contact@michaelpesin.com. Say what you
did, what happened, and which version you run. Please allow time for a fix
before you publish. Leave API keys and other people's data out of the report.

Fixes go into the newest version only.

## What to know before you install it

- The orchestrator holds the Docker socket, which amounts to root access on
  the computer. Whoever takes over the orchestrator takes over the computer.
- Agents run code that a model wrote, in containers without that access. With
  Docker's default runtime they share the computer's kernel;
  `scripts/install-gvisor.sh` adds a stronger boundary.
- An agent reads what is in its project and on the pages it opens, and either
  can contain instructions meant to mislead it. Keep passwords and keys out of
  projects, and look at what agents made before you run it elsewhere.
- By default the app listens on 127.0.0.1 only. Read
  [docs/server.md](docs/server.md) before you let anyone else reach it.
- It is not suitable for regulated data, such as patient records.

The full [security model](README.md#security-model) is in the README.
