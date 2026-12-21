#!/usr/bin/env bash
# image-needed.sh — does this push of `development` need a new image and a redeploy? Prints `mode=skip` when nothing that
# can reach the server changed since the last commit it got, `mode=build` in every other case, any doubt included
# (GitHub does not answer, no base, a history that does not fit, a path not listed below). The reason goes to stderr
# and, in CI, to the run's summary.
#
# The base is the newest `development` commit whose whole `ci` run passed: its image and its deploy ran, or were skipped
# against a base of their own. A failed or cancelled run is never the base, so what it carried is built by the next push.
# A release commit always builds: the image says which version it is.
# Needs the whole history and tags, and `gh` with GH_TOKEN (actions: read) and GH_REPO; reads GitHub only.
set -euo pipefail

answer() { # <mode> <reason>
  echo "image-needed: $1, $2" | tee -a "${GITHUB_STEP_SUMMARY:-/dev/null}" >&2
  echo "mode=$1"
  exit 0
}

[[ "${GITHUB_REF:-}" == refs/heads/development ]] || answer build "not a push of development"
git describe --exact-match --tags --match 'v[0-9]*' HEAD >/dev/null 2>&1 && answer build "a release commit"

base=$(gh api "repos/${GH_REPO:-}/actions/workflows/ci.yml/runs?branch=development&event=push&status=success&per_page=1" \
  --jq '.workflow_runs[0].head_sha // ""') || answer build "GitHub did not say which commit passed last"
[[ "$base" =~ ^[0-9a-f]{40}$ ]] || answer build "no green run of development found"
git merge-base --is-ancestor "$base" HEAD 2>/dev/null || answer build "${base:0:8}, the last green commit, is not behind this one"
# --no-renames: a file moved out of core/ is a change of core/
changed=$(git diff --name-only --no-renames "$base" HEAD) || answer build "no diff from ${base:0:8}"
[[ -n "$changed" ]] || answer build "nothing changed since ${base:0:8}: a run started by hand"

# What never reaches the server: only these paths may skip. Everything else builds, a new folder included.
harmless='^(docs/|scripts/|plugin/|\.claude-plugin/|\.agents/|\.claude/|\.githooks/|\.github/ISSUE_TEMPLATE/|[^/]+\.md$|\.github/(dependabot\.yml|pull_request_template\.md)$)'
reaches=$(grep -vE "$harmless" <<<"$changed" || true)
[[ -z "$reaches" ]] || answer build "$(head -n1 <<<"$reaches") changed since ${base:0:8}"
answer skip "only documents and tooling changed: the server stays on ${base:0:8}"
