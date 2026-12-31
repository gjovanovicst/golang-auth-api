#!/usr/bin/env bash
# Restore a PostgreSQL dump into a disposable scratch database and print drill evidence.
# The API-level checks (health, login, webhook secret round-trip) remain manual; see
# docs/user/deploy/26-runbook.md.
set -euo pipefail

usage() {
  cat <<'EOF'
Usage: scripts/restore_drill.sh <dump-file>

Restores a PostgreSQL database-only dump into a fresh scratch database and verifies
that core tables exist. It never restores over DB_NAME.

Environment:
  DB_HOST, DB_PORT, DB_USER, DB_PASSWORD   PostgreSQL connection (defaults: localhost, 5432, postgres)
  DB_NAME                                  Source database name, used only to refuse a scratch collision
  SCRATCH_DB                               Optional scratch database name; must start with auth_db_restore_drill_
  KEEP_SCRATCH_DB=1                        Keep the scratch database after the drill
  PSQL, PG_RESTORE                         Override client binaries (default: psql, pg_restore)
EOF
}

if [[ $# -ne 1 ]]; then
  usage >&2
  exit 1
fi
if [[ "$1" == "-h" || "$1" == "--help" ]]; then
  usage
  exit 0
fi

DUMP="$1"
if [[ ! -f "$DUMP" ]]; then
  echo "error: dump file not found: $DUMP" >&2
  exit 1
fi

DB_HOST="${DB_HOST:-localhost}"
DB_PORT="${DB_PORT:-5432}"
DB_USER="${DB_USER:-postgres}"
DB_NAME="${DB_NAME:-auth_db}"
SCRATCH_DB="${SCRATCH_DB:-auth_db_restore_drill_$(date -u +%Y%m%d_%H%M%S)}"
PSQL="${PSQL:-psql}"
PG_RESTORE="${PG_RESTORE:-pg_restore}"

if [[ ! "$SCRATCH_DB" =~ ^auth_db_restore_drill_[a-zA-Z0-9_]+$ ]]; then
  echo "error: SCRATCH_DB must start with auth_db_restore_drill_ and contain only letters, digits and underscores" >&2
  exit 1
fi
if [[ "$SCRATCH_DB" == "$DB_NAME" ]]; then
  echo "error: SCRATCH_DB must not equal DB_NAME" >&2
  exit 1
fi
if ! command -v "$PSQL" >/dev/null 2>&1; then
  echo "error: psql not found; set PSQL or install PostgreSQL client tools" >&2
  exit 1
fi

export PGHOST="$DB_HOST"
export PGPORT="$DB_PORT"
export PGUSER="$DB_USER"
if [[ -n "${DB_PASSWORD:-}" ]]; then
  export PGPASSWORD="$DB_PASSWORD"
fi

STARTED_AT="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
START_SECONDS="$(date +%s)"
DUMP_BYTES="$(wc -c < "$DUMP" | tr -d '[:space:]')"
DUMP_FORMAT="plain"
if [[ "$(head -c 5 "$DUMP")" == "PGDMP" ]]; then
  DUMP_FORMAT="custom"
fi

if [[ "$DUMP_FORMAT" == "custom" ]] && ! command -v "$PG_RESTORE" >/dev/null 2>&1; then
  echo "error: pg_restore not found; set PG_RESTORE or install PostgreSQL client tools" >&2
  exit 1
fi

exists="$("$PSQL" -d postgres -Atc "SELECT 1 FROM pg_database WHERE datname = '$SCRATCH_DB'")"
if [[ -n "$exists" ]]; then
  echo "error: scratch database already exists: $SCRATCH_DB" >&2
  exit 1
fi

created=0
cleanup() {
  if [[ "$created" == "1" && "${KEEP_SCRATCH_DB:-0}" != "1" ]]; then
    "$PSQL" -d postgres -v ON_ERROR_STOP=1 -c "DROP DATABASE IF EXISTS \"$SCRATCH_DB\" WITH (FORCE)" >/dev/null 2>&1 || true
  fi
}
trap cleanup EXIT

echo "restore_drill: creating scratch database $SCRATCH_DB"
"$PSQL" -d postgres -v ON_ERROR_STOP=1 -c "CREATE DATABASE \"$SCRATCH_DB\"" >/dev/null
created=1

echo "restore_drill: restoring $DUMP ($DUMP_FORMAT, $DUMP_BYTES bytes)"
if [[ "$DUMP_FORMAT" == "custom" ]]; then
  "$PG_RESTORE" --no-owner --no-privileges --exit-on-error -d "$SCRATCH_DB" "$DUMP"
else
  "$PSQL" -d "$SCRATCH_DB" -v ON_ERROR_STOP=1 -f "$DUMP" >/dev/null
fi

tables="$("$PSQL" -d "$SCRATCH_DB" -Atc "SELECT count(*) FROM information_schema.tables WHERE table_schema = 'public'")"
migrations="$("$PSQL" -d "$SCRATCH_DB" -Atc "SELECT CASE WHEN to_regclass('public.schema_migrations') IS NULL THEN 'n/a' ELSE (SELECT count(*)::text FROM schema_migrations) END")"
users="$("$PSQL" -d "$SCRATCH_DB" -Atc "SELECT CASE WHEN to_regclass('public.users') IS NULL THEN 'n/a' ELSE (SELECT count(*)::text FROM users) END")"
admins="$("$PSQL" -d "$SCRATCH_DB" -Atc "SELECT CASE WHEN to_regclass('public.admin_accounts') IS NULL THEN 'n/a' ELSE (SELECT count(*)::text FROM admin_accounts) END")"
applications="$("$PSQL" -d "$SCRATCH_DB" -Atc "SELECT CASE WHEN to_regclass('public.applications') IS NULL THEN 'n/a' ELSE (SELECT count(*)::text FROM applications) END")"
db_size="$("$PSQL" -d "$SCRATCH_DB" -Atc "SELECT pg_size_pretty(pg_database_size(current_database()))")"

FINISHED_AT="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
DURATION_SECONDS=$(( $(date +%s) - START_SECONDS ))
RESULT="pass"
if [[ ! "$tables" =~ ^[0-9]+$ || "$tables" -eq 0 || "$migrations" == "n/a" || "$users" == "n/a" || "$admins" == "n/a" || "$applications" == "n/a" ]]; then
  RESULT="fail"
fi

cat <<EOF
restore_drill:
  started_at=$STARTED_AT
  finished_at=$FINISHED_AT
  duration_seconds=$DURATION_SECONDS
  dump=$DUMP
  dump_bytes=$DUMP_BYTES
  dump_format=$DUMP_FORMAT
  scratch_db=$SCRATCH_DB
  tables=$tables
  schema_migrations=$migrations
  users=$users
  admin_accounts=$admins
  applications=$applications
  db_size=$db_size
  result=$RESULT
EOF

if [[ "$RESULT" != "pass" ]]; then
  echo "error: restore verification failed; scratch database kept for inspection: $SCRATCH_DB" >&2
  KEEP_SCRATCH_DB=1
  exit 1
fi

if [[ "${KEEP_SCRATCH_DB:-0}" == "1" ]]; then
  echo "restore_drill: scratch database kept: $SCRATCH_DB"
fi
