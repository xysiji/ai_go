#!/usr/bin/env bash
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$repo_root"

unformatted="$(gofmt -l .)"
if [[ -n "$unformatted" ]]; then
  printf 'gofmt is required for:\n%s\n' "$unformatted" >&2
  exit 1
fi

go mod verify
go test -count=1 ./...
go vet ./...
go build ./cmd/...

if [[ "${1:-}" == "--integration" ]]; then
  export MYSQL_INTEGRATION_TEST=1
  export REDIS_INTEGRATION_TEST=1
  export E2E_INTEGRATION_TEST=1
  go test -p 1 -count=1 \
    ./internal/database/mysqlmigration \
    ./internal/store/mysqlstore \
    ./internal/store/mysqldocument \
    ./internal/store/mysqluser \
    ./internal/store/ownership \
    ./internal/store/redisstore \
    ./internal/store/redisvector \
    ./internal/knowledge
fi

printf 'Verification completed successfully.\n'
