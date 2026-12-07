#!/usr/bin/env bash
# ci-green.sh <sha> <whole|gate> [wait-seconds] — exit 0 when the `ci` run of that commit passed, 1 when it failed or none
# finished in time. `whole` is the run's own verdict (the gate, the image and the deploy of a `development` push); `gate`
# is the gate job alone (release.yml: the tag's image has its own run, and a Coolify that is down must not stop a release).
# It waits up to [wait-seconds] (default 0) for a run that is not finished yet or not there yet. Needs `gh` with
# GH_TOKEN (actions: read) and GH_REPO; reads GitHub only, writes nothing. Used by scripts/cut.ts (whole) and release.yml (gate).
set -euo pipefail

sha=${1:?usage: ci-green.sh <sha> <whole|gate> [wait-seconds]}
scope=${2:?usage: ci-green.sh <sha> <whole|gate> [wait-seconds]}
wait=${3:-0}
[[ "$sha" =~ ^[0-9a-f]{40}$ ]] || { echo "ci-green: $sha is not a full commit sha" >&2; exit 1; }
[[ "$scope" == whole || "$scope" == gate ]] || { echo "ci-green: scope is whole or gate, not $scope" >&2; exit 1; }

deadline=$((SECONDS + wait))
while :; do
  # the newest run of ci.yml on this commit: «id status conclusion», empty when none
  # a failed API call (network, rate limit) is «not yet»: it must not abort under set -e, the loop retries until the deadline
  run=$(gh api "repos/${GH_REPO}/actions/workflows/ci.yml/runs?head_sha=${sha}&event=push&per_page=1" \
    --jq '.workflow_runs[0] | select(. != null) | "\(.id) \(.status) \(.conclusion // "")"' || true)
  status="" conclusion=""
  if [[ -n "$run" ]]; then
    read -r id status conclusion <<<"$run" || true
    if [[ "$scope" == gate ]]; then
      job=$(gh api "repos/${GH_REPO}/actions/runs/${id}/jobs" \
        --jq '.jobs[] | select(.name == "gate") | "\(.status) \(.conclusion // "")"' || true)
      status="" conclusion=""
      read -r status conclusion <<<"$job" || true
    fi
  fi
  if [[ "$status" == completed ]]; then
    if [[ "$conclusion" == success ]]; then
      echo "ci-green: ${sha:0:7} passed (${scope})"
      exit 0
    fi
    echo "ci-green: the ci run of ${sha:0:7} ended ${conclusion:-without a verdict} (${scope})" >&2
    exit 1
  fi
  if ((SECONDS >= deadline)); then
    echo "ci-green: no finished ci run of ${sha:0:7} (${scope}); last seen: ${status:-none}" >&2
    exit 1
  fi
  sleep 20
done
