# Shared by the scripts; read with ". scripts/lib.sh" from the project's folder.

# setting NAME prints a value from .env. The file is read by Docker Compose,
# not by a shell (a value may hold spaces or <>), so it is never run.
setting() { { grep "^$1=" .env || true; } | tail -1 | cut -d= -f2-; }
