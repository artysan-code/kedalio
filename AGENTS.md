# AGENTS.md — Kedalio

The owner's memory, tasks, projects and sign-in behind one MCP connector: one Go program and one encrypted SQLite
database. Open source ([0006](docs/adr/0006-public-release.md)), run by its owner for one person. How the pieces fit:
[docs/architecture.md](docs/architecture.md). Go for the core, SQLite, Deno + TypeScript only for `scripts/`. English in
code, commits and docs.

## Checks

- `scripts/ci.sh` is the gate, one command for people, agents and CI: read its exit code, not the last line. The
  pre-commit hook runs its quick part, the pre-push hook all of it before `development` gets a commit; CI adds the race
  detector and govulncheck.
- A new pure function gets a `*_test.go` beside it; a bug fix gets the test that would have caught it. Server changes are
  checked with a real request; migration or database-open changes by starting the new code on a database the old code made.
- Done = the commit's `development` run is green (`gh run watch <id> --exit-status`, in the background). It ends with the
  image and the deploy, skipped when only documents or tooling changed. Steps: skill `kedalio-merge`. Not verified: say what.

## Without asking

- Commit to `development` and push once the gate is green; several commits, one push. Every green push that can reach the
  server redeploys the owner's own instance. A parallel agent or a risky change (migrations, sign-in, protocol,
  workflows) goes on a branch first and merges by fast-forward at green CI.
- No deploy by hand; the deployment is CI's. Migrations never drop, rename or retype anything (see below).
- A user-visible change adds a line under `## Unreleased` in `CHANGELOG.md`, in the right subsection and the format of
  [docs/ci.md](docs/ci.md#versions), in the same commit.
- Dependencies: standard library first, pinned in `go.mod`, a new one needs its reason in the commit body.

A release (a tag on a green `development` commit, then `release` moved to it) needs the owner's go in that session, and
production is always asked, whatever is written above. Ask before anything that changes something outside this folder,
above all: a force push, deleting a remote branch (a go given at the start of the work covers the branches that work made),
deleting a deployed resource (Coolify application, volume), a release, a tag or a package, changing the repository's
visibility, settings, environments or rulesets. Local branches already merged are deleted at the end of a session.

## Rules that bite

- No migration drops a table or column, renames one or changes a type, none is renumbered or removed: the owner's
  database must start under every version. Adding a column that is nullable or has a default (ADD COLUMN) is allowed.
- A change to `protocol/` tool names or arguments updates `plugin/skills/` in the same commit
  (`protocol/skills_test.go` checks tool names).
- Commits: `<type>(<scope>)!: <description>`, subject at most 100 characters, no attribution trailers. A change to
  `protocol/` is `feat(protocol): ...` so the clients' skills pick it up.
- Nothing personal in the repository: no names, clients, accounts, hostnames, home paths, e-mails; examples use
  `example.com` and `alice`. What belongs to an installation is data on its server.
- Secrets never in `.env`, a config file, a command-line argument, a fixture, a log or a tool result; the core reads
  `KEDALIO_CORE_TOKEN`, `BACKUP_S3_ACCESS_KEY`, `BACKUP_S3_SECRET_KEY` from the environment. Code that handles a
  secret masks it everywhere.
- Comments say why; no speculative code. What a hook can enforce is a hook (`.githooks/`), never only a skill.

## Where things are

- `core/` (the Go program), `protocol/` (MCP tool arguments, the contract with clients), `plugin/` (the clients' skills),
  `deploy/coolify/core.yaml`, `scripts/` (gate, release), `.github/workflows/` ([docs/ci.md](docs/ci.md)).
- `.agents/skills/<name>/SKILL.md`, read by Claude Code through `.claude/skills/` symlinks: `kedalio-merge`,
  `kedalio-gate`; a skill that does not load: read the file.
- `origin` (GitHub) is the only remote. State, tasks and decisions live in the maintainer's Kedalio, not in this file.
