# Contributing

Issues and pull requests are welcome. There is no SLA, and a change may be declined if it does not fit the project
([docs/adr/0006-public-release.md](docs/adr/0006-public-release.md)). For a larger change, open an issue first. Taking
part means following the [code of conduct](CODE_OF_CONDUCT.md).

## Build and test

Requirements: Go (the version in `go.mod`), Deno (`.dvmrc`) and git; shellcheck and gitleaks are optional, CI has them.

```sh
go build ./core/cmd/kedalio-core
scripts/ci.sh   # the gate: format, lint, types, shell, commit subjects, Go vet, staticcheck and tests, secret scan
```

Run the gate and read its exit code before you open a pull request; CI runs the same command. A new pure function gets a `_test.go` beside it,
and a bug fix gets the test that would have caught it.

## Rules

- Commit subjects are `<type>(<scope>)!: <description>`, at most 100 characters, for example
  `fix(memory): the recall cache sees writes from another connection`. A change to `protocol/` is `feat(protocol): ...`.
- Tool names and arguments in `protocol/` are a contract with the clients' skills: a change to them updates
  `plugin/skills/` in the same commit, and `protocol/skills_test.go` checks that the skills name only real tools.
- No migration drops or alters a table or column, and none is renumbered or removed: a database must start under every
  version.
- Nothing personal in the tree: no names, hostnames, e-mails or home paths; examples use `example.com` and `alice`.
- Secrets never go in a file, an argument, a fixture or a log.
- A user-visible change adds one sentence under `## Unreleased` in `CHANGELOG.md`, in the right subsection, in the same
  commit. Versions are SemVer (X.Y.Z: X breaks users, Y is a planned scope, Z fixes); the rule and the line format are in
  [docs/ci.md](docs/ci.md#versions). The maintainer cuts a release with `scripts/release.ts`.
- Open pull requests against `development`, not `release`: `release` is the default branch but only points at the latest release.
- Comments say why. Standard library first; a new dependency needs its reason in the commit body.
- Enable the hooks with `git config core.hooksPath .githooks`.

[AGENTS.md](AGENTS.md) describes how the maintainer's agents work on the repository.
