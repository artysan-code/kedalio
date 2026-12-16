#!/bin/sh
# get.sh — install Kedalio from a release, in one line:
#
#   curl -fsSL https://kedalio.com/get.sh | sh
#
# To read it before it runs (recommended): download it, read it, then run it.
#
#   curl -fsSL https://kedalio.com/get.sh -o get.sh
#   less get.sh
#   sh get.sh
#
# What it does, by mode:
#   this computer (default)  downloads kedalio-<os>-<arch>.tar.gz and SHA256SUMS from the release, checks the archive
#                            against the sum, and puts kedalio-core and kedalio-restore in ~/.local/bin (no sudo, ever).
#                            Then, if Claude Code is installed, offers its plugin.
#   --server URL             meant for the server itself (needs docker compose): in ~/kedalio it downloads the
#                            release's compose.yaml, turns on the public URL and writes .env with a new random token.
#                            It starts nothing unless --start is given, and it never prints the token.
#   --with-upkeep            with --server: also prepares the nightly memory upkeep (docs/upkeep.md): a second random token
#                            in .env, shared by the core and the `upkeep` service. It builds and starts nothing, and it
#                            prints what to do next (the Claude sign-in and the nightly timer are yours to do).
#   --uninstall              removes the two binaries; the data folder is kept.
#
# A plain re-run replaces the two binaries (that is the upgrade path). It never touches an existing data folder and
# never reads first-run.txt; --server never overwrites an existing .env or compose.yaml.
#
# Options: --server URL, --start, --with-upkeep, --no-plugin, --version V, --uninstall, --help.
# Environment: KEDALIO_VERSION (same as --version), KEDALIO_BASE_URL (where the release files are; default the latest
# GitHub release), KEDALIO_BIN_DIR (default ~/.local/bin), KEDALIO_DIR (server folder, default ~/kedalio),
# KEDALIO_LANGUAGE (English, Italian, Spanish, French, German or Portuguese, or the code: en, it, es, fr, de, pt) and
# KEDALIO_PLUGIN (yes or no) answer the plugin questions when there is no terminal to ask on (the defaults are English
# and no); any other language is refused.
# For tests only: KEDALIO_TEST_UNAME_S and KEDALIO_TEST_UNAME_M replace uname -s and uname -m.
main() {
  set -eu

  REPO=artysan-code/kedalio
  INSTALL_DOC="https://github.com/$REPO/blob/HEAD/docs/install.md#windows-powershell"
  CLIENTS_DOC="https://github.com/$REPO/blob/HEAD/docs/clients.md"
  FIRSTRUN_DOC="https://github.com/$REPO/blob/HEAD/plugin/skills/first-run/SKILL.md"

  say() { printf '%s\n' "$*"; }
  die() {
    printf 'get.sh: %s\n' "$*" >&2
    exit 1
  }

  usage() {
    cat <<'EOF'
Install Kedalio from a release.

Usage: sh get.sh [options]

  (no option)       install kedalio-core and kedalio-restore on this computer
  --server URL      set up a server in ~/kedalio (run it on the server; needs docker compose);
                    URL is the public https address, for example https://kedalio.example.com
  --start           with --server: also run `docker compose up -d`
  --with-upkeep     with --server: also prepare the nightly memory upkeep (a second token in .env; starts nothing)
  --no-plugin       do not offer the Claude Code plugin
  --version V       install release V (same as KEDALIO_VERSION), for example v1.0.0
  --uninstall       remove the two binaries (the data folder is kept)
  --help            this text

Environment: KEDALIO_VERSION, KEDALIO_BASE_URL, KEDALIO_BIN_DIR, KEDALIO_DIR,
KEDALIO_LANGUAGE (English, Italian, Spanish, French, German, Portuguese, or en, it, es, fr, de, pt) and KEDALIO_PLUGIN
(yes or no) for runs with no terminal.
EOF
  }

  server=""
  start=0
  upkeep=0
  plugin=1
  uninstall=0
  version="${KEDALIO_VERSION:-}"

  while [ $# -gt 0 ]; do
    case "$1" in
      --help | -h)
        usage
        exit 0
        ;;
      --server)
        [ $# -ge 2 ] || die "--server needs the public URL, for example https://kedalio.example.com"
        server="$2"
        shift
        ;;
      --start) start=1 ;;
      --with-upkeep) upkeep=1 ;;
      --no-plugin) plugin=0 ;;
      --version)
        [ $# -ge 2 ] || die "--version needs a value, for example v1.0.0"
        version="$2"
        shift
        ;;
      --uninstall) uninstall=1 ;;
      *) die "unknown option: $1 (see --help)" ;;
    esac
    shift
  done

  HOME_DIR="${HOME:-}"
  [ -n "$HOME_DIR" ] || die "HOME is not set"
  bin_dir="${KEDALIO_BIN_DIR:-$HOME_DIR/.local/bin}"

  if [ -n "$version" ]; then
    base="${KEDALIO_BASE_URL:-https://github.com/$REPO/releases/download/$version}"
  else
    base="${KEDALIO_BASE_URL:-https://github.com/$REPO/releases/latest/download}"
  fi

  os_name="${KEDALIO_TEST_UNAME_S:-$(uname -s)}"
  case "$os_name" in
    Darwin) data_hint="$HOME_DIR/Library/Application Support/Kedalio" ;;
    *) data_hint="$HOME_DIR/.local/share/kedalio" ;;
  esac

  if [ "$uninstall" = 1 ]; then
    for f in kedalio-core kedalio-restore; do
      if [ -e "$bin_dir/$f" ]; then
        rm -f "$bin_dir/$f"
        say "removed $bin_dir/$f"
      else
        say "$bin_dir/$f is not there"
      fi
    done
    # what `kedalio-core update` may have left beside them
    rm -f "$bin_dir/.kedalio-update.lock" "$bin_dir/.kedalio-update.pending" "$bin_dir"/kedalio-core.old* "$bin_dir"/kedalio-restore.old*
    say "The data folder is kept, with your memory and the recovery file: $data_hint"
    say "To remove the Claude Code plugin too: claude plugin uninstall kedalio-local@kedalio"
    exit 0
  fi

  if [ "$upkeep" = 1 ] && [ -z "$server" ]; then
    die "--with-upkeep goes with --server: the upkeep runs next to a core in docker compose"
  fi

  # the terminal, when there is one, even if the script itself comes from a pipe
  tty=0
  if (: </dev/tty) 2>/dev/null; then tty=1; fi

  # ask QUESTION: prints the answer read from the terminal
  ask() {
    printf '%s ' "$1" >/dev/tty
    ans=""
    read -r ans </dev/tty || ans=""
    printf '%s' "$ans"
  }

  # the language is settled before anything is downloaded: a refused value must not leave binaries behind. Asked on the
  # terminal, a wrong answer is asked again; from the environment it ends the run.
  lang_names="English (en), Italian (it), Spanish (es), French (fr), German (de), Portuguese (pt)"
  canon_lang() {
    case "$(printf '%s' "$1" | tr '[:upper:]' '[:lower:]')" in
      '' | en | english) echo English ;;
      it | italian | italiano | 2) echo Italian ;;
      es | spanish) echo Spanish ;;
      fr | french) echo French ;;
      de | german) echo German ;;
      pt | portuguese) echo Portuguese ;;
      *) return 1 ;;
    esac
  }

  lang="${KEDALIO_LANGUAGE:-}"
  if [ "$plugin" = 1 ]; then
    if [ -z "$lang" ] && [ "$tty" = 1 ]; then
      while :; do
        lang=$(ask "Language: English, Italian, Spanish, French, German or Portuguese (or en, it, es, fr, de, pt)? [English]")
        canon_lang "$lang" >/dev/null && break
        say "'$lang' is not one of: $lang_names"
      done
    fi
    asked="$lang"
    lang=$(canon_lang "$asked") || die "language '$asked' is not one of: $lang_names"
  else
    lang=English
  fi

  command -v curl >/dev/null 2>&1 || die "curl is needed and was not found. Install it (Debian or Ubuntu: sudo apt install curl; Alpine: apk add curl; macOS has it) and run this again."

  tmp=$(mktemp -d "${TMPDIR:-/tmp}/kedalio-get.XXXXXX") || die "cannot make a temporary folder"
  trap 'rm -rf "$tmp"' EXIT
  trap 'exit 1' HUP INT TERM

  # https only, redirects included; the tests serve the release over http on loopback and set KEDALIO_BASE_URL, so
  # plain http is allowed for a loopback host only
  proto="--proto =https --proto-redir =https"
  case "${KEDALIO_BASE_URL:-}" in
    http://localhost | http://localhost[:/]* | http://127.0.0.1 | http://127.0.0.1[:/]* | http://\[::1\] | http://\[::1\][:/]*) proto="" ;;
  esac

  # fetch NAME: download $base/NAME into $tmp/NAME
  # shellcheck disable=SC2086 # $proto is two options on purpose: it must split into words
  fetch() {
    code=$(curl -sSL $proto -o "$tmp/$1" -w '%{http_code}' "$base/$1") || die "could not download $base/$1"
    case "$code" in
      404)
        die "no Kedalio release at $base/$1 (404). Build it from a clone instead: see the README."
        ;;
      4* | 5*) die "download of $base/$1 failed with HTTP $code" ;;
    esac
  }

  # verify FILE: $tmp/FILE must match its line in $tmp/SHA256SUMS; no line, no match, no sha tool: stop
  verify() {
    want=$(awk -v n="$1" '$2 == n || $2 == "*" n { print $1; exit }' "$tmp/SHA256SUMS")
    [ -n "$want" ] || die "SHA256SUMS has no line for $1; nothing was installed"
    if command -v sha256sum >/dev/null 2>&1; then
      have=$(sha256sum "$tmp/$1" | awk '{ print $1 }')
    elif command -v shasum >/dev/null 2>&1; then
      have=$(shasum -a 256 "$tmp/$1" | awk '{ print $1 }')
    else
      die "sha256sum or shasum is needed to check the download"
    fi
    [ "$have" = "$want" ] || die "the checksum of $1 does not match SHA256SUMS; nothing was installed"
  }

  # ---- server mode ----------------------------------------------------------------------------------------------------
  if [ -n "$server" ]; then
    case "$server" in
      https://?*) ;;
      *) die "--server needs an https address, for example https://kedalio.example.com" ;;
    esac
    server="${server%/}"
    dir="${KEDALIO_DIR:-$HOME_DIR/kedalio}"
    # -L: a dangling symlink is not "absent", writing through it would put the file somewhere else
    if [ -e "$dir/.env" ] || [ -L "$dir/.env" ] || [ -e "$dir/compose.yaml" ] || [ -L "$dir/compose.yaml" ]; then
      die "$dir already has a .env or a compose.yaml, so nothing was changed. To upgrade it, follow docs/upgrade.md: https://github.com/$REPO/blob/HEAD/docs/upgrade.md"
    fi
    if [ "$start" = 1 ]; then
      if ! command -v docker >/dev/null 2>&1 || ! docker compose version >/dev/null 2>&1; then
        die "--start needs docker with the compose plugin"
      fi
    fi

    fetch compose.yaml
    fetch SHA256SUMS
    verify compose.yaml
    grep -q '# - KEDALIO_CORE_PUBLIC_URL=' "$tmp/compose.yaml" || die "the release's compose.yaml has no KEDALIO_CORE_PUBLIC_URL line to enable"

    if [ "$upkeep" = 1 ]; then
      grep -q 'profiles: \["upkeep"\]' "$tmp/compose.yaml" || die "the release's compose.yaml has no upkeep service; nothing was changed"
    fi

    # the token never goes to the screen, a variable that is exported or an argument
    if command -v openssl >/dev/null 2>&1; then
      token=$(openssl rand -hex 32)
    else
      token=$(od -An -N32 -tx1 /dev/urandom | tr -d ' \n')
    fi
    [ "${#token}" = 64 ] || die "could not make a random token"
    upkeep_token=""
    if [ "$upkeep" = 1 ]; then
      if command -v openssl >/dev/null 2>&1; then
        upkeep_token=$(openssl rand -hex 32)
      else
        upkeep_token=$(od -An -N32 -tx1 /dev/urandom | tr -d ' \n')
      fi
      [ "${#upkeep_token}" = 64 ] || die "could not make a random token"
    fi

    mkdir -p "$dir"
    umask 077
    sed 's|# - KEDALIO_CORE_PUBLIC_URL=|- KEDALIO_CORE_PUBLIC_URL=|' "$tmp/compose.yaml" >"$dir/compose.yaml"
    printf 'KEDALIO_CORE_TOKEN=%s\nKEDALIO_CORE_PUBLIC_URL=%s\n' "$token" "$server" >"$dir/.env"
    token=""
    if [ "$upkeep" = 1 ]; then
      printf 'KEDALIO_UPKEEP_TOKEN=%s\n' "$upkeep_token" >>"$dir/.env"
      upkeep_token=""
      # the service's image is built from the repository (the release has no deploy/ folder): pin it to the release
      # without --version the release is the one whose compose.yaml was just downloaded: it names its tag in the image line
      pin="$version"
      if [ -z "$pin" ]; then
        pin=$(sed -n 's|.*kedalio-core:\([^}:]*\)}.*|\1|p' "$tmp/compose.yaml" | head -n 1)
        # the image tag is the version without its "v" (1.3.0), the git tag has it (v1.3.0)
        case "$pin" in
        [0-9]*) pin="v$pin" ;;
        *) pin="" ;;
        esac
      fi
      if [ -n "$pin" ]; then
        printf 'KEDALIO_UPKEEP_CONTEXT=https://github.com/%s.git#%s:deploy/upkeep\n' "$REPO" "$pin" >>"$dir/.env"
      fi
    fi
    chmod 600 "$dir/.env"

    say "Wrote $dir/compose.yaml (public URL on) and $dir/.env (new token, readable only by you)."
    if [ "$start" = 1 ]; then
      (cd "$dir" && docker compose up -d </dev/null) || die "docker compose up failed; the files in $dir are kept"
      say "Started. Check it: curl -fsS $server/health"
    else
      say "Start it with:"
      say "  cd \"$dir\" && docker compose up -d"
      say "Then check it: curl -fsS $server/health"
    fi
    if [ "$upkeep" = 1 ]; then
      say ""
      say "The upkeep is prepared, not running: .env has its token. It sends memory pages to Anthropic, read docs/upkeep.md"
      say "(https://github.com/$REPO/blob/HEAD/docs/upkeep.md) first. Then, in $dir:"
      say "  1. docker compose up -d                             (the core, now with the upkeep token)"
      say "  2. docker compose --profile upkeep build upkeep"
      say "  3. docker compose run --rm -it upkeep claude         (sign in once: the login stays in a volume)"
      say "  4. docker compose run --rm upkeep /upkeep/run.sh      (a first run by hand), then a nightly timer: docs/upkeep.md"
    fi
    say "The port stays on 127.0.0.1: put your proxy or tunnel with TLS in front of it."
    say ""
    say "WARNING: the client-address header is off (KEDALIO_CORE_CLIENT_IP_HEADER in compose.yaml is commented out)."
    say "Behind a reverse proxy or tunnel, every client then shares one rate-limit bucket, so one outsider can lock"
    say "everyone out of sign-in. If you use a proxy: in $dir/compose.yaml uncomment KEDALIO_CORE_CLIENT_IP_HEADER"
    say "(and KEDALIO_CORE_TRUSTED_PROXIES), set them in .env, then run docker compose up -d again. See the README."
    say ""
    say "The first start writes first-run.txt (the recovery code) inside the container. Open it"
    say "yourself, in your own terminal, copy the code to a password manager, then delete the file:"
    say "  cd \"$dir\" && docker compose exec core cat /data/core/first-run.txt"
    exit 0
  fi

  # ---- this computer --------------------------------------------------------------------------------------------------
  arch_name="${KEDALIO_TEST_UNAME_M:-$(uname -m)}"
  case "$os_name" in
    Linux) os=linux ;; # WSL reports Linux: the data then lives inside WSL
    Darwin) os=darwin ;;
    MINGW* | MSYS* | CYGWIN*) die "this is Windows, and this script is for Linux and macOS. Open PowerShell (not Git Bash) and run the Windows installer, get.ps1: see $INSTALL_DOC" ;;
    *) die "no released binary for $os_name. Build from source: see the README (go build ./core/cmd/kedalio-core)." ;;
  esac
  case "$arch_name" in
    x86_64 | amd64) arch=amd64 ;;
    aarch64 | arm64) arch=arm64 ;;
    *) die "no released binary for $arch_name (only 64-bit Intel/AMD and ARM computers have one). Build from source: see the README (go build ./core/cmd/kedalio-core)." ;;
  esac
  # an Intel-reported shell on Apple silicon (Rosetta) would fetch the wrong binary; sysctl says what the machine is
  if [ "$os" = darwin ] && [ -z "${KEDALIO_TEST_UNAME_M:-}" ] && [ "$arch" = amd64 ] &&
    [ "$(sysctl -n hw.optional.arm64 2>/dev/null || true)" = 1 ]; then
    arch=arm64
  fi

  archive="kedalio-$os-$arch.tar.gz"
  say "Downloading $archive"
  fetch "$archive"
  fetch SHA256SUMS

  verify "$archive"
  say "Checksum ok"

  mkdir "$tmp/x"
  tar -xzf "$tmp/$archive" -C "$tmp/x" || die "could not unpack $archive"
  mkdir -p "$bin_dir" 2>/dev/null || die "cannot make or write $bin_dir. Pick a folder you own: KEDALIO_BIN_DIR=\$HOME/bin sh get.sh"
  [ -w "$bin_dir" ] || die "cannot write to $bin_dir. Pick a folder you own: KEDALIO_BIN_DIR=\$HOME/bin sh get.sh"
  # what is there already, for the line that says whether this is an install or an update
  previous=$("$bin_dir/kedalio-core" -version 2>/dev/null || true)
  for f in kedalio-core kedalio-restore; do
    src=$(find "$tmp/x" -type f -name "$f" | head -n 1)
    [ -n "$src" ] || die "$archive has no $f; nothing more was installed"
    cp "$src" "$bin_dir/$f.new"
    chmod 755 "$bin_dir/$f.new"
    mv -f "$bin_dir/$f.new" "$bin_dir/$f"
  done
  now=$("$bin_dir/kedalio-core" -version 2>/dev/null || true)
  if [ -n "$previous" ] && [ "$previous" != "$now" ]; then
    say "Updated: $previous -> $now (kedalio-core and kedalio-restore are in $bin_dir)"
  elif [ -n "$previous" ]; then
    say "Already up to date: $now (kedalio-core and kedalio-restore reinstalled in $bin_dir)"
  else
    say "Installed kedalio-core and kedalio-restore in $bin_dir"
    [ -z "$now" ] || say "$now"
  fi
  [ -n "$now" ] || say "(could not run kedalio-core -version on this system)"

  case ":${PATH:-}:" in
    *":$bin_dir:"*) ;;
    *)
      say "Note: $bin_dir is not on your PATH, so a new terminal will not find kedalio-core by name. To fix that:"
      # shellcheck disable=SC2088 # the tilde is shown to the person, who types it in their own shell
      case "${SHELL:-}" in
        */zsh) rc="~/.zshrc" ;;
        */bash) rc="~/.bashrc" ;;
        *) rc="~/.profile" ;;
      esac
      say "  echo 'export PATH=\"$bin_dir:\$PATH\"' >> $rc"
      say "and open a new terminal window. Your assistants work without it: give them the full path, $bin_dir/kedalio-core."
      ;;
  esac

  core="$bin_dir/kedalio-core"
  case "$core" in
    /*) ;;
    *) core="$(pwd)/$core" ;;
  esac

  # what any assistant other than Claude Code needs: the line for its configuration, and where to read more
  other_assistants() {
    say "Another assistant (Claude Desktop, Cursor, Gemini CLI, Codex...) starts Kedalio from its configuration. Put this in it"
    say "(Claude Desktop: Settings, Developer, Edit Config; then quit it and open it again):"
    say "  {\"mcpServers\": {\"kedalio\": {\"command\": \"$core\", \"args\": [\"stdio\"]}}}"
    say "How, for each assistant: $CLIENTS_DOC"
    say "Then tell it: \"Set up Kedalio with me\" and let it follow $FIRSTRUN_DOC"
  }

  if [ "$plugin" = 0 ]; then
    say "Your data stays in $data_hint (created on the first start, never touched here)."
    other_assistants
    exit 0
  fi

  # ---- the Claude Code plugin -----------------------------------------------------------------------------------------

  if ! command -v claude >/dev/null 2>&1; then
    say ""
    say "Claude Code is not installed here. When it is, connect Kedalio with:"
    say "  claude plugin marketplace add $REPO"
    say "  claude plugin install kedalio-local@kedalio --config core_path=\"$core\" --config language=$lang"
    other_assistants
    exit 0
  fi

  want_plugin="${KEDALIO_PLUGIN:-}"
  if [ -z "$want_plugin" ] && [ "$tty" = 1 ]; then
    want_plugin=$(ask "Install the Claude Code plugin (connection and skills)? [y/N]")
  fi
  case "$want_plugin" in
    [Yy] | [Yy][Ee][Ss]) ;;
    *)
      say ""
      say "Claude Code plugin not installed. To add it later:"
      say "  claude plugin marketplace add $REPO"
      say "  claude plugin install kedalio-local@kedalio --config core_path=\"$core\" --config language=$lang"
      other_assistants
      exit 0
      ;;
  esac

  claude plugin marketplace add "$REPO" </dev/null || die "claude plugin marketplace add failed (is the repository reachable?)"
  claude plugin install kedalio-local@kedalio --config "core_path=$core" --config "language=$lang" </dev/null ||
    die "claude plugin install failed"
  say "Plugin installed. Start Claude Code: the first start creates the database in $data_hint, and the recovery code"
  say "goes to first-run.txt there. Open that file yourself, copy the code to a password manager, then delete it."
  say "Then tell Claude Code: \"Set up Kedalio with me\"."
}

main "$@"
