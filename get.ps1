# get.ps1 - install Kedalio on Windows, in PowerShell (the Windows twin of get.sh):
#
#   irm https://github.com/artysan-code/kedalio/releases/latest/download/get.ps1 | iex
#
# To read it before it runs (recommended): download it, read it, then run it.
#
#   irm https://github.com/artysan-code/kedalio/releases/latest/download/get.ps1 -OutFile get.ps1
#   notepad get.ps1
#   powershell -ExecutionPolicy Bypass -File .\get.ps1
#
# What it does: downloads kedalio-windows-<arch>.zip and SHA256SUMS from the release, checks the archive against the
# sum, and puts kedalio-core.exe and kedalio-restore.exe in %LOCALAPPDATA%\Programs\Kedalio. It needs no administrator
# rights and does not change PATH (an assistant is given the full path). Then, if Claude Code is installed, it offers its
# plugin. It never touches an existing data folder (%APPDATA%\Kedalio) and never reads first-run.txt.
# A plain re-run replaces the two programs: that is the upgrade path.
#
# Options: -NoPlugin, -Version V (for example v1.8.0), -Uninstall, -BinDir FOLDER. Under `irm | iex` there are no options:
# the environment gives them (KEDALIO_PLUGIN=no, KEDALIO_UNINSTALL=1, below).
# Environment, for when there is no terminal to ask on: KEDALIO_VERSION, KEDALIO_BASE_URL (where the release files are;
# default the latest GitHub release), KEDALIO_BIN_DIR, KEDALIO_LANGUAGE (English, Italian, Spanish, French, German or
# Portuguese, or en, it, es, fr, de, pt) and KEDALIO_PLUGIN (yes or no).
# For tests only: KEDALIO_TEST_ARCH (AMD64 or ARM64) replaces the processor reported by Windows.
# Everything runs in a block of its own, so that under `irm | iex` nothing is left in the person's session: no variable, no function.
& {
    param([string[]]$Rest)

    $NoPlugin = $false
    $Uninstall = ($env:KEDALIO_UNINSTALL -eq '1')
    $Version = $env:KEDALIO_VERSION
    $BinDir = $env:KEDALIO_BIN_DIR
    for ($i = 0; $i -lt $Rest.Count; $i++) {
        switch -Regex ($Rest[$i]) {
            '^-NoPlugin$' { $NoPlugin = $true }
            '^-Uninstall$' { $Uninstall = $true }
            '^-Version$' { $i++; $Version = $Rest[$i] }
            '^-BinDir$' { $i++; $BinDir = $Rest[$i] }
            default { throw "get.ps1: unknown option $($Rest[$i]) (the options are -NoPlugin, -Version V, -Uninstall, -BinDir FOLDER)" }
        }
    }

    $Repo = 'artysan-code/kedalio'
    $ClientsDoc = "https://github.com/$Repo/blob/HEAD/docs/clients.md"
    $FirstRunDoc = "https://github.com/$Repo/blob/HEAD/plugin/skills/first-run/SKILL.md"

    function Say([string]$Text) { Write-Host $Text }

    function Stop-Install([string]$Text) {
        # throw, not exit: under `irm | iex` an exit would close the person's PowerShell window
        throw "get.ps1: $Text"
    }

    function Get-LanguageName([string]$Text) {
        switch ($Text.Trim().ToLowerInvariant()) {
            { $_ -in @('', 'en', 'english') } { return 'English' }
            { $_ -in @('it', 'italian', 'italiano') } { return 'Italian' }
            { $_ -in @('es', 'spanish') } { return 'Spanish' }
            { $_ -in @('fr', 'french') } { return 'French' }
            { $_ -in @('de', 'german') } { return 'German' }
            { $_ -in @('pt', 'portuguese') } { return 'Portuguese' }
            default { return $null }
        }
    }

    function Test-Loopback([string]$Url) {
        return $Url -match '^http://(localhost|127\.0\.0\.1|\[::1\])([:/]|$)'
    }

    function Show-OtherAssistants([string]$Core) {
        $json = '{"mcpServers": {"kedalio": {"command": "' + $Core.Replace('\', '\\') + '", "args": ["stdio"]}}}'
        Say 'Another assistant (Claude Desktop, Cursor, Gemini CLI, Codex...) starts Kedalio from its configuration. Put this in it'
        Say '(Claude Desktop: Settings, Developer, Edit Config; then quit it and open it again):'
        Say "  $json"
        Say "How, for each assistant: $ClientsDoc"
        Say "Then tell it: `"Set up Kedalio with me`" and let it follow $FirstRunDoc"
    }

    function Install-Kedalio {
        # under `irm | iex` this runs in the person's own session: what is changed here is put back at the end
        $savedError = $ErrorActionPreference
        $savedProgress = $ProgressPreference
        $ErrorActionPreference = 'Stop'
        # Windows PowerShell 5.1 draws a progress bar that makes a download many times slower
        $ProgressPreference = 'SilentlyContinue'
        try { Install-KedalioNow } finally {
            $ErrorActionPreference = $savedError
            $ProgressPreference = $savedProgress
        }
    }

    function Install-KedalioNow {
        # Windows PowerShell 5.1 speaks TLS 1.0 by default, which GitHub refuses
        try { [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12 } catch { }

        $local = $env:LOCALAPPDATA
        if (-not $BinDir) {
            if (-not $local) { Stop-Install 'LOCALAPPDATA is not set: choose a folder with -BinDir or KEDALIO_BIN_DIR' }
            $BinDir = Join-Path $local 'Programs\Kedalio'
        }
        $dataHint = if ($env:APPDATA) { Join-Path $env:APPDATA 'Kedalio' } else { '%APPDATA%\Kedalio' }
        $exeNames = @('kedalio-core.exe', 'kedalio-restore.exe')

        if ($Uninstall) {
            foreach ($f in $exeNames) {
                $p = Join-Path $BinDir $f
                if (Test-Path -LiteralPath $p) { Remove-Item -LiteralPath $p -Force; Say "removed $p" } else { Say "$p is not there" }
            }
            # what `kedalio-core update` may have left beside them
            foreach ($f in @('.kedalio-update.lock', '.kedalio-update.pending') + (Get-ChildItem -Force -LiteralPath $BinDir -ErrorAction SilentlyContinue | Where-Object { $_.Name -like 'kedalio-*.exe.old*' } | ForEach-Object { $_.Name })) {
                Remove-Item -Force -LiteralPath (Join-Path $BinDir $f) -ErrorAction SilentlyContinue
            }
            Say "The data folder is kept, with your memory and the recovery file: $dataHint"
            Say 'To remove the Claude Code plugin too: claude plugin uninstall kedalio-local@kedalio'
            return
        }

        # the language is settled before anything is downloaded: a refused value must not leave programs behind
        $interactive = [Environment]::UserInteractive -and -not [Console]::IsInputRedirected
        $plugin = -not $NoPlugin -and ($env:KEDALIO_PLUGIN -notmatch '^(?i:n|no)$')
        $lang = 'English'
        if ($plugin) {
            $asked = $env:KEDALIO_LANGUAGE
            if (-not $asked -and $interactive -and (Get-Command claude -ErrorAction SilentlyContinue)) {
                while ($true) {
                    $asked = Read-Host 'Language: English, Italian, Spanish, French, German or Portuguese (or en, it, es, fr, de, pt)? [English]'
                    if (Get-LanguageName $asked) { break }
                    Say "'$asked' is not one of: English (en), Italian (it), Spanish (es), French (fr), German (de), Portuguese (pt)"
                }
            }
            $lang = Get-LanguageName ([string]$asked)
            if (-not $lang) { Stop-Install "language '$asked' is not one of: English (en), Italian (it), Spanish (es), French (fr), German (de), Portuguese (pt)" }
        }

        $cpu = if ($env:KEDALIO_TEST_ARCH) { $env:KEDALIO_TEST_ARCH } elseif ($env:PROCESSOR_ARCHITEW6432) { $env:PROCESSOR_ARCHITEW6432 } else { $env:PROCESSOR_ARCHITECTURE }
        switch ($cpu) {
            'AMD64' { $arch = 'amd64' }
            'ARM64' { $arch = 'arm64' }
            default { Stop-Install "no released binary for the processor '$cpu' (only 64-bit Intel/AMD and ARM computers have one). Build from source: see the README (go build ./core/cmd/kedalio-core)." }
        }

        if ($env:KEDALIO_BASE_URL) { $base = $env:KEDALIO_BASE_URL.TrimEnd('/') }
        elseif ($Version) { $base = "https://github.com/$Repo/releases/download/$Version" }
        else { $base = "https://github.com/$Repo/releases/latest/download" }
        if ($base -notmatch '^https://' -and -not (Test-Loopback $base)) {
            Stop-Install "the download address must be https (plain http is accepted for localhost only): $base"
        }

        $tmp = Join-Path ([IO.Path]::GetTempPath()) ('kedalio-get-' + [Guid]::NewGuid().ToString('N'))
        New-Item -ItemType Directory -Path $tmp | Out-Null
        try {
            $archive = "kedalio-windows-$arch.zip"
            foreach ($name in @($archive, 'SHA256SUMS')) {
                if ($name -eq $archive) { Say "Downloading $archive" }
                try {
                    Invoke-WebRequest -UseBasicParsing -Uri "$base/$name" -OutFile (Join-Path $tmp $name)
                } catch {
                    $code = $null
                    if ($_.Exception.Response) { $code = [int]$_.Exception.Response.StatusCode }
                    if ($code -eq 404) { Stop-Install "no Kedalio release at $base/$name (404). Is this version published yet?" }
                    if ($code) { Stop-Install "download of $base/$name failed with HTTP $code" }
                    Stop-Install "could not download $base/$name. Check your internet connection and run this again."
                }
            }

            # the archive must match its line in SHA256SUMS; no line, no match: stop
            $want = $null
            foreach ($line in Get-Content -LiteralPath (Join-Path $tmp 'SHA256SUMS')) {
                $parts = $line.Trim() -split '\s+', 2
                if ($parts.Count -eq 2 -and $parts[1].TrimStart('*') -eq $archive) { $want = $parts[0].ToLowerInvariant(); break }
            }
            if (-not $want) { Stop-Install "SHA256SUMS has no line for $archive; nothing was installed" }
            $have = (Get-FileHash -Algorithm SHA256 -LiteralPath (Join-Path $tmp $archive)).Hash.ToLowerInvariant()
            if ($have -ne $want) { Stop-Install "the checksum of $archive does not match SHA256SUMS; nothing was installed" }
            Say 'Checksum ok'

            $out = Join-Path $tmp 'x'
            Expand-Archive -LiteralPath (Join-Path $tmp $archive) -DestinationPath $out -Force
            $found = @{}
            foreach ($f in $exeNames) {
                $hit = Get-ChildItem -LiteralPath $out -Recurse -File -Filter $f | Select-Object -First 1
                if (-not $hit) { Stop-Install "$archive has no $f; nothing was installed" }
                $found[$f] = $hit.FullName
            }

            New-Item -ItemType Directory -Force -Path $BinDir | Out-Null
            $core = Join-Path $BinDir 'kedalio-core.exe'
            $previous = $null
            if (Test-Path -LiteralPath $core) { try { $previous = (& $core -version 2>$null | Select-Object -First 1) } catch { } }
            # a program an assistant is running cannot be overwritten, but it can be renamed: the next start uses the new one.
            # Both are renamed, then both copied; if anything fails, both are put back.
            $moved = @()
            try {
                foreach ($f in $exeNames) {
                    $dest = Join-Path $BinDir $f
                    if (Test-Path -LiteralPath $dest) {
                        Remove-Item -LiteralPath "$dest.old" -Force -ErrorAction SilentlyContinue
                        Move-Item -LiteralPath $dest -Destination "$dest.old" -Force
                        $moved += $dest
                    }
                }
                foreach ($f in $exeNames) { Copy-Item -LiteralPath $found[$f] -Destination (Join-Path $BinDir $f) -Force }
            } catch {
                foreach ($m in $moved) {
                    if (Test-Path -LiteralPath "$m.old") {
                        Remove-Item -LiteralPath $m -Force -ErrorAction SilentlyContinue
                        Move-Item -LiteralPath "$m.old" -Destination $m -Force -ErrorAction SilentlyContinue
                    }
                }
                Stop-Install "could not replace the programs in ${BinDir}: $($_.Exception.Message). Close the assistant that is using Kedalio (Claude Desktop, Cursor...) and run this again."
            }
            foreach ($m in $moved) { Remove-Item -LiteralPath "$m.old" -Force -ErrorAction SilentlyContinue }
            $now = $null
            try { $now = (& $core -version 2>$null | Select-Object -First 1) } catch { }
            if ($previous -and $now -and $previous -ne $now) { Say "Updated: $previous -> $now (kedalio-core and kedalio-restore are in $BinDir)" }
            elseif ($previous -and $now) { Say "Already up to date: $now (kedalio-core and kedalio-restore reinstalled in $BinDir)" }
            else { Say "Installed kedalio-core and kedalio-restore in $BinDir" }
            if (-not $now) { Say '(could not run kedalio-core -version on this system)' }
            elseif (-not $previous) { Say $now }
            Say "Your assistants start it by its full path: $core"
        } finally {
            Remove-Item -LiteralPath $tmp -Recurse -Force -ErrorAction SilentlyContinue
        }

        if (-not $plugin) {
            Say "Your data stays in $dataHint (created on the first start, never touched here)."
            Show-OtherAssistants $core
            return
        }

        $claude = Get-Command claude -ErrorAction SilentlyContinue
        $pluginCommands = @(
            "  claude plugin marketplace add $Repo",
            "  claude plugin install kedalio-local@kedalio --config core_path=`"$core`" --config language=$lang"
        )
        if (-not $claude) {
            Say ''
            Say 'Claude Code is not installed here. When it is, connect Kedalio with:'
            $pluginCommands | ForEach-Object { Say $_ }
            Show-OtherAssistants $core
            return
        }

        $want = $env:KEDALIO_PLUGIN
        if (-not $want -and $interactive) { $want = Read-Host 'Install the Claude Code plugin (connection and skills)? [y/N]' }
        if ($want -notmatch '^(?i:y|yes)$') {
            Say ''
            Say 'Claude Code plugin not installed. To add it later:'
            $pluginCommands | ForEach-Object { Say $_ }
            Show-OtherAssistants $core
            return
        }
        & claude plugin marketplace add $Repo
        if ($LASTEXITCODE -ne 0) { Stop-Install 'claude plugin marketplace add failed (is the repository reachable?)' }
        & claude plugin install 'kedalio-local@kedalio' --config "core_path=$core" --config "language=$lang"
        if ($LASTEXITCODE -ne 0) { Stop-Install 'claude plugin install failed' }
        Say "Plugin installed. Start Claude Code: the first start creates the database in $dataHint, and the recovery code"
        Say 'goes to first-run.txt there. Open that file yourself, copy the code to a password manager, then delete it.'
        Say 'Then tell Claude Code: "Set up Kedalio with me".'
    }

    Install-Kedalio
} $args
