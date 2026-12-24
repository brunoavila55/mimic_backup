#!/bin/sh
# Copies the data of an older Mimic (PostgreSQL 15) to the version in docker-compose.yml.
# The old volume is only read by its own server and is never deleted. Run it in the Mimic folder.
set -eu
cd "$(dirname "$0")/.."

say() { printf '\n== %s\n' "$1"; }
fail() { printf '\nERROR: %s\n' "$1" >&2; exit 1; }

project=$(docker compose config --format json | sed -n 's/^  "name": "\(.*\)",*$/\1/p' | head -n 1)
[ -n "$project" ] || fail "could not read the Compose project name"
old="${project}_mimic_pgdata"
new="${project}_mimic_pgdata19"
docker volume inspect "$old" >/dev/null 2>&1 || fail "volume $old not found: nothing to upgrade"
version=$(docker run --rm -v "$old":/old:ro postgres:19-alpine cat /old/PG_VERSION 2>/dev/null) || fail "volume $old has no database"
if docker volume inspect "$new" >/dev/null 2>&1 &&
  docker run --rm -v "$new":/new:ro postgres:19-alpine test -s /new/19/docker/PG_VERSION; then
  fail "$new already has a database. If an earlier upgrade failed halfway, check it and remove that volume first"
fi

umask 077
mkdir -p backups
dump="backups/before-postgres19-$(date +%Y%m%d-%H%M%S).dump"
tmp="${project}_old_db"
trap 'docker rm -f "$tmp" >/dev/null 2>&1 || true' EXIT

counts() { # exact rows of every table, to compare both sides
  docker exec "$1" psql -U postgres -d mimic_db -Atc "SELECT format('SELECT %L, count(*) FROM %I.%I', schemaname||'.'||tablename, schemaname, tablename) FROM pg_tables WHERE schemaname NOT IN ('pg_catalog','information_schema') ORDER BY 1" |
    sed 's/$/;/' | docker exec -i "$1" psql -U postgres -d mimic_db -At
}
wait_ready() { # over TCP: the temporary server of the first start only listens on the socket
  i=0
  until docker exec "$1" pg_isready -q -h 127.0.0.1 -U postgres; do
    i=$((i + 1)); [ "$i" -lt 60 ] || fail "$1 did not start"; sleep 1
  done
}

say "Preparing the new version"
docker compose build
docker compose pull -q db

say "Stopping Mimic"
docker compose down

say "Copying from PostgreSQL $version"
docker run -d --name "$tmp" -v "$old":/var/lib/postgresql/data "postgres:$version-alpine" >/dev/null
wait_ready "$tmp"
before=$(counts "$tmp")
docker exec "$tmp" pg_dump -U postgres -Fc mimic_db > "$dump"
[ -s "$dump" ] || fail "the copy is empty"
docker stop "$tmp" >/dev/null

say "Restoring in PostgreSQL 19"
MIMIC_UPGRADING=1 docker compose up -d db
wait_ready mimic_db
docker exec -i mimic_db pg_restore -U postgres -d mimic_db --exit-on-error < "$dump"
after=$(counts mimic_db)
[ "$before" = "$after" ] || fail "the number of rows is different. Mimic was not started. The old data is intact in $old"
docker exec mimic_db vacuumdb -U postgres -d mimic_db --analyze-only -q

say "Starting Mimic"
docker compose up -d
printf '\nDone. Every table has the same number of rows.\nCopy: %s\nOld volume, untouched: %s\n' "$dump" "$old"
