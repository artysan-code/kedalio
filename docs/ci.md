# CI and releases on GitHub

The workflows are in `.github/workflows/`. The gate is `scripts/ci.sh`; a new check goes there, not in a workflow.
Actions are pinned by commit SHA (the version in a comment) and Dependabot (`.github/dependabot.yml`, one grouped
pull request a month per ecosystem) moves both, together with the Go modules and the base images.

## Workflows

| File          | Runs on                                                      | Does                                                                                                          |
| ------------- | ------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------- |
| `ci.yml`      | every push but those of `release`, every pull request        | the full gate (`scripts/ci.sh`); on `development`, after it passes, calls `image.yml` then `deploy.yml`       |
| `image.yml`   | called by `ci.yml` on `development`; a push of a tag `v*`    | builds `core/image/Dockerfile` for linux/amd64 and linux/arm64, pushes to `ghcr.io/artysan-code/kedalio-core` |
| `deploy.yml`  | called by `ci.yml` after the image; manual, on `development` | asks a deployment (Coolify) to redeploy; does nothing (and succeeds) without the two secrets                  |
| `release.yml` | a push of a tag `v*`                                         | tests the tag, builds the binaries, publishes a GitHub Release                                                |
| `vuln.yml`    | every Monday; manual                                         | `scripts/go.sh vuln-strict` on `release` and on `development`: govulncheck, any failure fails the run         |

- **ci**: one job on `ubuntu-latest` (the Go tests run with `-race` there, not on a workstation), Go from `go.mod`, Deno from `.dvmrc`, shellcheck and gitleaks as sha256-checked release
  tarballs. One run per ref, a newer push cancels the older; a run of `development` is never stopped half way:
  the next push waits, and one still waiting is replaced by a newer push, which carries its commits. After the gate, a push of
  `development` that changed only documents or tooling since the last green run skips the image and the deploy
  (`scripts/image-needed.sh`: any other path, or any doubt, builds; a release commit always builds), so the server stays
  on the earlier commit and `:sha-<short>` exists only for the commits built.
- **vuln**: the merge gate's `go.sh vuln` passes when govulncheck cannot reach its database (and runs on `development`
  only); this weekly run uses `go.sh vuln-strict`, where that is a failure too, so a vulnerability in code the program
  calls, or a check that never completes, shows as a red run on each of the two branches.
- **image**: tags `:development` and `:sha-<short>` for `development`, built as version `<last release>-<commits since>-g<sha>`
  (`git describe`, the `v` stripped, e.g. `1.0.0-2-g27fd5851`, the sha as git abbreviates it; `0.0.0-<sha7>` when no
  release tag is reachable); `:X.Y.Z`, `:X.Y` and `:latest` for a tag `vX.Y.Z` (a prerelease tag, `vX.Y.Z-rc.1`, gets
  only its own). A tag without its non-empty `CHANGELOG.md` section, or whose commit's `ci` gate is not green (`scripts/ci-green.sh`), fails `image.yml` before anything is pushed. Labels: source (the repository's URL), revision, version, license
  (AGPL-3.0-or-later), title. `kedalio-core -version` prints the same version. The first push creates the package
  private: make it public once (Packages › kedalio-core › Package settings › Change visibility), or Coolify needs a
  registry login.
- **release**: `kedalio-core` and `kedalio-restore` for linux, darwin and windows on amd64 and arm64
  (`kedalio-<os>-<arch>.tar.gz`, `.zip` for windows, each with `LICENSE` and `README.md`; the names carry no version),
  plus `compose.yaml` with its image pinned to the tag, `install.md` (`docs/install.md`), `get.sh` (the one-line
  installer), `get.ps1` (the same for PowerShell on Windows) and `SHA256SUMS`.
  A tag fails when `.claude-plugin/marketplace.json` exists and a version in it differs from the tag.
  Every asset listed in `SHA256SUMS` is attested (SLSA build provenance, `actions/attest-build-provenance` on `SHA256SUMS`), and so is the image
  by digest (pushed to ghcr.io): `gh attestation verify <file> --repo artysan-code/kedalio`, or
  `gh attestation verify oci://ghcr.io/artysan-code/kedalio-core:<tag> --repo artysan-code/kedalio`.
  The image workflow validates `server.json` on every pushed image and, for a release, publishes it to the MCP
  registry as `io.github.artysan-code/kedalio` (version and image tag from the tag; `mcp-publisher` checked with cosign,
  signed in with the job's OIDC token).
  `kedalio-recall-eval` is a development tool and is not shipped. The notes are the tag's section of `CHANGELOG.md`
  (the heading starts with the version, `## 1.2.0 …` or `## [1.2.0] …`). A tag without one fails the release; only a
  prerelease (a `-` in the tag) falls back to GitHub's generated notes. To release: see Releases below.

## Secrets

None are required. Without them a fork builds, tests and pushes its own image with the job's `GITHUB_TOKEN`. `deploy.yml`
uses two optional secrets, `COOLIFY_WEBHOOK` and `COOLIFY_TOKEN` (a self-hoster's redeploy hook), kept in the
`development` environment, whose deployment branches are `development` only. A fork gets an empty `development` environment and
`deploy.yml` does nothing and succeeds.
Secrets are read from the environment and are never printed.

## Versions

SemVer, X.Y.Z:

- **Major** breaks users: their data, the protocol, or their configuration.
- **Minor** is a release with a scope decided beforehand; it ships when that list is done. Between minors the work is on
  `development`, and the `kedalio-core:development` image carries it.
- **Patch** is fixes only (bugs, security) and can ship any time between minors.

The rule applies from 1.5.0 on; earlier patches carried features.

`CHANGELOG.md` is for the people who run Kedalio, so it lists user-facing changes only: development tooling, CI, test data and
internal refactors stay in commits and `docs/`. A version section is `## X.Y.Z (YYYY-MM-DD)` (the release workflows and the
site read that heading), then an `In short:` line of one or two sentences, then the subsections that are not empty:
`### New`, `### Improved`, `### Fixed` (a security fix starts with "Security:") and `### Upgrading` (what to do when
updating, or "Re-run get.sh; nothing to do by hand."). The maintainer writes the `In short:` line by hand before running
`scripts/release.ts`. One line is one sentence of about 25 words at most. A change adds its
line under `## Unreleased` in the right subsection; `scripts/release.ts` dates the section at release.

## Branches, environments and releases

- `release` is the default branch and always points at the latest release. `development` is development: a green push to it builds
  `:development` and redeploys the maintainer's instance. CI runs the gate on every branch but `release`, and only `development` builds
  an image or deploys.
- Rulesets: `development` and `release` refuse deletion and force pushes; `release` also requires the check `gate`, so it
  only takes a commit already green on `development` (nobody is exempt: the owner edits the ruleset if it must be opened);
  only the owner creates, moves or deletes a tag `v*`.
- Environments: `development` (used by `deploy.yml`; deployment branches `development` only; the Coolify secrets above) and
  `release` (used by the job of `release.yml` that publishes the GitHub Release; deployment refs: tags `v*` only).
  `image.yml` uses none.
- Before a release, by hand, never in CI: `scripts/first-minute.ts --core <kedalio-core>` checks with a real `claude` that
  what one assistant is told on a new memory a second one finds (it spends model calls; its header has the permissions).
- Release: one command, run locally by the owner (or on the owner's go) from a clean checkout of `development`:
  `deno run -A scripts/cut.ts X.Y.Z`, `--dry-run` first. It refuses unless the branch is `development`, the tree is clean, HEAD
  is `origin/development`, HEAD's `ci` run is green (`scripts/ci-green.sh`), the tag is free, X.Y.Z is greater than the last release
  and `## Unreleased` has an `In short:` line and an entry. Then it runs `scripts/release.ts` (the dated section, the plugin and
  `server.json` versions), commits `chore(release): X.Y.Z` (the hooks run), tags it (lightweight), pushes the commit and the tag in one
  `git push --atomic`, waits for the `release.yml` and `image.yml` runs of the tag (`gh run watch --interval 30`, one list call per
  try), and only when both are green fast-forwards `release` (`git push origin vX.Y.Z^{commit}:refs/heads/release`). `--dry-run`
  does the checks and the edits in memory, prints the notes and the commands, and pushes and changes nothing. `release.yml`
  does not re-run the tests: its `verify` job waits for the tag commit's `ci` gate job (`scripts/ci-green.sh <sha> gate`), and
  the notes are `scripts/release.ts --notes X.Y.Z` (the In short line, «To update: re-run get.sh.», the section). No workflow
  pushes `release` and none starts a release: it needs the owner's go, and no token beyond the owner's own login.
