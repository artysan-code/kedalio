# windows-smoke.ps1 - what the `windows` job of ci.yml runs on a Windows runner: the installer (get.ps1) against a release
# made right here, then the installed program: a first start, an MCP handshake and import-chat. Only `update` leaves localhost: it fetches the latest release.
#   pwsh scripts/windows-smoke.ps1 -Build <folder with kedalio-core.exe and kedalio-restore.exe>
param([Parameter(Mandatory = $true)][string]$Build)
$ErrorActionPreference = 'Stop'

function Fail([string]$Text) { Write-Host "windows-smoke: $Text"; exit 1 }
function Expect([bool]$Ok, [string]$Text) { if (-not $Ok) { Fail $Text } }

$repo = Split-Path -Parent $PSScriptRoot
$work = Join-Path ([IO.Path]::GetTempPath()) ('kedalio-smoke-' + [Guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $work | Out-Null

# a release as GitHub serves it: the zip and SHA256SUMS
$release = Join-Path $work 'release'
$stage = Join-Path $work 'stage\kedalio-windows-amd64'
New-Item -ItemType Directory -Path $release, $stage | Out-Null
Copy-Item (Join-Path $Build 'kedalio-core.exe'), (Join-Path $Build 'kedalio-restore.exe') $stage
Compress-Archive -Path $stage -DestinationPath (Join-Path $release 'kedalio-windows-amd64.zip')
$hash = (Get-FileHash -Algorithm SHA256 (Join-Path $release 'kedalio-windows-amd64.zip')).Hash.ToLower()
[IO.File]::WriteAllText((Join-Path $release 'SHA256SUMS'), "$hash  kedalio-windows-amd64.zip`n")

$port = 18000 + (Get-Random -Maximum 1000)
$server = Start-Process -FilePath python -ArgumentList '-m', 'http.server', $port, '--bind', '127.0.0.1' -WorkingDirectory $release -PassThru -WindowStyle Hidden
try {
    Start-Sleep -Seconds 2
    $env:KEDALIO_BASE_URL = "http://127.0.0.1:$port"
    $bin = Join-Path $work 'bin'
    $env:KEDALIO_BIN_DIR = $bin
    $get = Join-Path $repo 'get.ps1'

    # the two PowerShells a Windows computer may have: the one Windows ships (5.1) and the current one
    foreach ($shell in @('powershell', 'pwsh')) {
        if (Test-Path $bin) { Remove-Item -Recurse -Force $bin }
        $out = & $shell -NoProfile -ExecutionPolicy Bypass -File $get -NoPlugin 2>&1 | Out-String
        Expect ($LASTEXITCODE -eq 0) "$shell get.ps1 failed:`n$out"
        Expect ($out -match 'Checksum ok') "$shell get.ps1 did not check the sum:`n$out"
        Expect ($out -match 'Installed kedalio-core and kedalio-restore') "$shell get.ps1 did not install:`n$out"
        Expect (Test-Path (Join-Path $bin 'kedalio-core.exe')) "${shell}: kedalio-core.exe is not in $bin"
        Expect (Test-Path (Join-Path $bin 'kedalio-restore.exe')) "${shell}: kedalio-restore.exe is not in $bin"
        $again = & $shell -NoProfile -ExecutionPolicy Bypass -File $get -NoPlugin 2>&1 | Out-String
        Expect ($LASTEXITCODE -eq 0 -and $again -match 'Already up to date') "${shell}: second run did not say it was up to date:`n$again"

        # the documented way: the script piped into iex, no options, in the person's own session, which it must leave as it was
        Remove-Item -Recurse -Force $bin
        $piped = & $shell -NoProfile -ExecutionPolicy Bypass -Command "`$ErrorActionPreference = 'Continue'; Get-Content -Raw -LiteralPath '$get' | Invoke-Expression; Write-Host ('after: ' + `$ErrorActionPreference)" 2>&1 | Out-String
        Expect ($LASTEXITCODE -eq 0 -and $piped -match 'Installed kedalio-core and kedalio-restore' -and $piped -match 'after: Continue') "${shell}: piping get.ps1 into iex:`n$piped"
        Expect (Test-Path (Join-Path $bin 'kedalio-core.exe')) "${shell}: the piped install left no kedalio-core.exe"
        # and leaves no variable and no function behind
        $leakScript = Join-Path $work 'leak.ps1'
        [IO.File]::WriteAllText($leakScript, @'
$before = @((Get-Variable).Name) + @((Get-Command -CommandType Function).Name)
Get-Content -Raw -LiteralPath $env:SMOKE_GET | Invoke-Expression | Out-Null
$after = @((Get-Variable).Name) + @((Get-Command -CommandType Function).Name)
Write-Host ('leaked: ' + ((@($after | Where-Object { $_ -notin $before -and $_ -notin 'before','LASTEXITCODE' })) -join ','))
'@)
        Remove-Item -Recurse -Force $bin
        $env:SMOKE_GET = $get
        $leak = & $shell -NoProfile -ExecutionPolicy Bypass -File $leakScript 2>&1 | Out-String
        Remove-Item Env:SMOKE_GET
        Expect ($leak -match 'leaked: \s*$' -or $leak -match 'leaked: \r?\n') "${shell}: get.ps1 left something in the session:`n$leak"
        $env:KEDALIO_UNINSTALL = '1'
        $gone = & $shell -NoProfile -ExecutionPolicy Bypass -Command "Get-Content -Raw -LiteralPath '$get' | Invoke-Expression" 2>&1 | Out-String
        Remove-Item Env:KEDALIO_UNINSTALL
        Expect (-not (Test-Path (Join-Path $bin 'kedalio-core.exe'))) "${shell}: the piped uninstall left the program:`n$gone"
    }

    # a tampered sum installs nothing and says so
    [IO.File]::WriteAllText((Join-Path $release 'SHA256SUMS'), ('0' * 64) + "  kedalio-windows-amd64.zip`n")
    Remove-Item -Recurse -Force $bin
    $bad = & pwsh -NoProfile -File $get -NoPlugin 2>&1 | Out-String
    Expect ($LASTEXITCODE -ne 0 -and $bad -match 'checksum' -and -not (Test-Path $bin)) "a tampered sum was not refused:`n$bad"
    [IO.File]::WriteAllText((Join-Path $release 'SHA256SUMS'), "$hash  kedalio-windows-amd64.zip`n")
    & pwsh -NoProfile -File $get -NoPlugin | Out-Null
    Expect ($LASTEXITCODE -eq 0) 'the install after the refused one failed'

    # the installed program: a first start over stdio, asked as an assistant asks
    $core = Join-Path $bin 'kedalio-core.exe'
    $data = Join-Path $work 'data'
    $ver = & $core -version
    Expect ($ver -match '^kedalio-core ') "-version said: $ver"
    $ver2 = & $core version
    Expect ($ver2 -eq $ver) "'version' said: $ver2"
    $req = Join-Path $work 'req.jsonl'
    [IO.File]::WriteAllText($req, (@(
        '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"smoke","version":"0"}}}',
        '{"jsonrpc":"2.0","method":"notifications/initialized"}',
        '{"jsonrpc":"2.0","id":2,"method":"tools/list"}',
        '{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"memory_write","arguments":{"op":"remember","text":"The smoke test was here"}}}'
    ) -join "`n") + "`n")
    $resp = Join-Path $work 'resp.txt'
    cmd /c "`"$core`" stdio -data `"$data`" < `"$req`" > `"$resp`" 2> `"$work\err.txt`""
    Expect ($LASTEXITCODE -eq 0) ("stdio exited with $LASTEXITCODE`n" + (Get-Content "$work\err.txt" -Raw))
    $answers = Get-Content $resp -Raw
    Expect ($answers -match 'memory_write') "tools/list did not name memory_write:`n$answers"
    Expect (Test-Path (Join-Path $data 'core.db')) 'the first start made no database'
    Expect (Test-Path (Join-Path $data 'first-run.txt')) 'the first start left no first-run.txt'

    # import-chat on invented files: a preview, a write, a second write
    $fx = Join-Path $work 'fx'
    New-Item -ItemType Directory -Path $fx | Out-Null
    [IO.File]::WriteAllText((Join-Path $fx 'chatgpt-memories.txt'), "- Prefers tea`n- Has a cat called Miso`n")
    $p = & $core import-chat -data $data $fx | Out-String
    Expect ($LASTEXITCODE -eq 0 -and $p -match 'New for the inbox: 2' -and $p -match 'Nothing was written') "import-chat preview:`n$p"
    $w = & $core import-chat -data $data -write $fx | Out-String
    Expect ($LASTEXITCODE -eq 0 -and $w -match 'Added 2 lines') "import-chat -write:`n$w"
    $w2 = & $core import-chat -data $data -write $fx | Out-String
    Expect ($LASTEXITCODE -eq 0 -and $w2 -match 'Already brought before: 2') "import-chat second run:`n$w2"

    # update: a build that calls itself 1.7.0 replaces itself, while running, with the latest public release
    $old = Join-Path $work 'old'
    Copy-Item -Recurse (Join-Path $Build 'old') $old
    $oldCore = Join-Path $old 'kedalio-core.exe'
    $up = & $oldCore update -yes 2>&1 | Out-String
    Expect ($LASTEXITCODE -eq 0 -and $up -match 'Updated kedalio-core and kedalio-restore') "update:`n$up"
    $now = & $oldCore -version
    Expect ($now -match '^kedalio-core \d+\.\d+\.\d+$' -and $now -ne 'kedalio-core 1.7.0') "after the update -version said: $now"
    Expect (Test-Path (Join-Path $old 'kedalio-restore.exe')) 'the update left no kedalio-restore.exe'

    # remove: the programs go, the data stays
    & pwsh -NoProfile -File $get -Uninstall | Out-Null
    Expect (-not (Test-Path $core)) 'uninstall left kedalio-core.exe'
    Expect (Test-Path (Join-Path $data 'core.db')) 'uninstall touched the data'
    Write-Host 'windows-smoke: ok'
} finally {
    Stop-Process -Id $server.Id -Force -ErrorAction SilentlyContinue
    Remove-Item -Recurse -Force $work -ErrorAction SilentlyContinue
}
