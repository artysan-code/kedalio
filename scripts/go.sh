#!/usr/bin/env bash
# go.sh — the Go part of the gate: `go.sh check` (format, vet, staticcheck: cheap, in --quick), `go.sh test` (the
# tests: the full gate) or `go.sh vuln` (govulncheck: the full gate on development; `vuln-strict` is the weekly vuln.yml's). Go is optional on a workstation (skipped with a warning) and required in CI (CI=true).
set -euo pipefail
cd "$(dirname "$0")/.."

if ! command -v go >/dev/null; then
  if [[ "${CI:-}" == true ]]; then
    echo "go: Go is required in CI" >&2
    exit 1
  fi
  echo "go: Go is not installed, skipped" >&2
  exit 0
fi

case "${1:-}" in
check)
  mapfile -t files < <(git ls-files --cached --others --exclude-standard '*.go')
  unformatted=$(gofmt -l "${files[@]}")
  if [[ -n "$unformatted" ]]; then
    echo "go: not formatted (gofmt -w):" >&2
    echo "$unformatted" >&2
    exit 1
  fi
  go vet ./...
  go tool staticcheck ./...
  ;;
test)
  # The race detector needs cgo and is 2-3 times slower: CI runs it (its runner has gcc), a workstation does not.
  if [[ "${CI:-}" == true ]]; then
    CGO_ENABLED=1 go test -race ./...
  else
    go test ./...
  fi
  ;;
vuln | vuln-strict)
  # vuln (the merge gate): only exit 3, "a vulnerability affects this code", fails: a download or the vulnerability
  # database out of reach (a network failure) says so and passes, and a new advisory in a module the code does not call
  # is only printed. vuln-strict (the scheduled vuln.yml): any non-zero exit fails, "did not complete" included, so an
  # unreachable database is a red run, not a silent pass.
  status=0
  go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./... || status=$?
  if ((status == 3)); then
    exit 1
  elif [[ "$1" == vuln-strict ]] && ((status != 0)); then
    echo "go: govulncheck did not complete (exit ${status})" >&2
    exit 1
  elif ((status != 0)); then
    echo "go: govulncheck did not complete (exit ${status}), not counted against the merge" >&2
  fi
  ;;
*)
  echo "usage: go.sh check|test|vuln|vuln-strict" >&2
  exit 2
  ;;
esac
