#!/bin/sh
# Runs once, when the data volume is empty. Creates one role and one database
# per concern, each reachable only by its own role.
set -eu

psql -v ON_ERROR_STOP=1 -U postgres -d postgres \
	-v app_pw="$APP_DB_PASSWORD" \
	-v app_pii_pw="$APP_PII_DB_PASSWORD" <<'SQL'
CREATE ROLE app       LOGIN PASSWORD :'app_pw';
CREATE ROLE app_pii   LOGIN PASSWORD :'app_pii_pw';

CREATE DATABASE app_public OWNER app;
CREATE DATABASE app_pii    OWNER app_pii;

REVOKE CONNECT ON DATABASE app_public FROM PUBLIC;
REVOKE CONNECT ON DATABASE app_pii    FROM PUBLIC;
SQL
