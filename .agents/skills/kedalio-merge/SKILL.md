---
name: kedalio-merge
description: How a change gets to `development` in Kedalio, how to read CI's verdict, and when it is done. Use when about to say "done"/"fatto", commit or push to development or a branch, check or wait for CI, merge or fast-forward into development, or find the main folder busy on another session's branch. Italian triggers - "push su development", "mergia", "è verde?", "integra", "la CI è rossa?", "possiamo chiudere?".
---

# To `development`

The rule is in AGENTS.md («Checks»); these are the steps. `development` is what runs: a green push to it builds the image
and redeploys the instance (ci.yml: gate, then image, then deploy), which stops it for about half a minute.

1. **Locally**: `scripts/ci.sh`, the whole gate (skill `kedalio-gate`). Read the **exit code** (`echo $?` or
   `|| echo FAILED`), never the last line of output: a `tail` or a filter hides a failure.
2. **A small change by a single session** (a fix, a docs change, a contained feature): commit on `development` and push it,
   several commits in one push: a run of `development` is never stopped half way, the next push waits for it, and a push
   still waiting is replaced by a newer one (its commits are tested and built with that). The pre-push hook runs the gate on
   the commit about to leave, so it must be checked out in a clean tree.
   The `development` run is the gate and the deploy. If the run goes red, fix forward at once, or revert: the instance keeps
   the last image that passed, nothing red is deployed.
3. **Parallel agents, or a risky change** (migrations, sign-in, the connector's protocol, the workflows): push a
   branch (`feat/…`, `fix/…`, `docs/…`, `chore/…`, `refactor/…`, `ci/…`). CI runs the full gate on it; its verdict is the branch's own run, shown on the commit:
   `gh run list --branch <branch> --limit 1`, then `gh run watch <id> --exit-status` (in the background) and
   `gh run view <id> --log-failed` for a red one. Merge only a green branch, in a worktree of your own (never in a folder
   where another session has its branch checked out): merge `origin/development` into your branch, push it, wait for its green
   run, then fast-forward `development` to it (`--ff-only`) and push. The `development` push runs the whole gate again: the branch's
   green run does not stand in for it. If `development` moved after your run, merge it into the branch again and wait again.
4. **A push to `development` is done** when its run is green: `gate`, `image` and `deploy` (`gh run view <id>` lists them).
   The gate can pass while the image fails, and then nothing is deployed. When only documents or tooling changed since the
   last green run, `image` and `deploy` are skipped (`scripts/image-needed.sh`; the run's summary says why) and the
   server stays on the earlier commit, whose version it goes on showing. Watch the
   run with `gh run watch <id> --exit-status`, never a hand poll; do not declare it done before. A redeploy of the head
   without a push: `gh workflow run deploy.yml --ref development`.
5. If something could not be verified, say so plainly: what was not run and why.

## Release

Only when the owner asks. `release` is the default branch and always the latest release; `development` is development.

1. In the main folder, on `development`, clean and equal to `origin/development` with a green `ci` run (Unreleased has its
   `In short:` line): `deno run -A scripts/cut.ts X.Y.Z --dry-run`, read the notes and the commands.
2. `deno run -A scripts/cut.ts X.Y.Z`: it commits `chore(release): X.Y.Z`, tags, pushes both atomically, waits for
   `release.yml` and `image.yml` on the tag (long: run it in the background) and only then fast-forwards `release`.
   It stops with a message at the first failed check or red run; `release` has not moved then.
3. `release` accepts only a commit whose `gate` passed (a ruleset). If it stops after the push, fix forward on `development`; do not re-tag. Nothing here is done by hand unless the script
   cannot be run: `git push origin vX.Y.Z^{commit}:refs/heads/release` after both runs are green.

Asking the owner stays for force pushes, deleting remote branches, a release, a tag or a package, a deploy by hand,
deleting a deployed resource and changing the repository's visibility or settings (see AGENTS.md).
