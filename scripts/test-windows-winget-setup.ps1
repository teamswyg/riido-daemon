# Run on the disposable Windows provider CI host with the pinned native Claude fixture.
$ErrorActionPreference = 'Stop'
$version = (& $env:RIIDO_TEST_CLAUDE_EXECUTABLE --version).Split(' ')[0]
if ($LASTEXITCODE -ne 0 -or $version -notmatch '^\d+\.\d+\.\d+$') { throw 'Could not identify pinned Claude version' }
$riido = Join-Path $env:RUNNER_TEMP 'riido-winget-test.exe'
go build -o $riido ./cmd/riido
if ($LASTEXITCODE -ne 0) { throw 'Riido build failed' }

$winget = (Get-Command winget.exe -ErrorAction SilentlyContinue).Source
if (-not $winget) {
    $app = Get-AppxPackage -Name Microsoft.DesktopAppInstaller
    if ($app) { $winget = Join-Path $app.InstallLocation 'winget.exe' }
}
if (-not $winget -or -not (Test-Path $winget)) { throw 'WinGet is required on the Windows setup test host' }

$install = Join-Path $env:RUNNER_TEMP 'Claude Code installed by WinGet'
& $winget install --id Anthropic.ClaudeCode --exact --source winget --version $version --scope user --location $install --silent --accept-source-agreements --accept-package-agreements --disable-interactivity
if ($LASTEXITCODE -ne 0) { throw "WinGet install failed ($LASTEXITCODE)" }
$exe = Join-Path $install 'claude.exe'
if ((Get-FileHash $exe).Hash -ne (Get-FileHash $env:RIIDO_TEST_CLAUDE_EXECUTABLE).Hash) { throw 'Installed executable differs from pinned native fixture' }

# Model the console that was open before WinGet registered its command.
$env:PATH = "$env:SystemRoot\System32;$env:SystemRoot"
$env:USERPROFILE = Join-Path $env:RUNNER_TEMP 'Clean Claude User'
$env:APPDATA = Join-Path $env:USERPROFILE 'AppData\Roaming'
$env:CLAUDE_CONFIG_DIR = Join-Path $env:USERPROFILE '.claude'
New-Item -ItemType Directory -Force $env:CLAUDE_CONFIG_DIR | Out-Null
Remove-Item Env:RIIDO_CLAUDE_PATH -ErrorAction SilentlyContinue
if (Get-Command claude.exe -ErrorAction SilentlyContinue) { throw 'Inherited PATH unexpectedly contains Claude' }
function Confirm-ClaudeSetup {
    $result = & $riido setup --check claude
    if ($LASTEXITCODE -ne 0 -or ($result -join ' ') -notmatch '도구에서 로그인하세요') { throw "Setup missed installed Claude: $result" }
    Write-Output $result
}
Confirm-ClaudeSetup
# Hide the alias directories from this child process to exercise the registered
# install directory used on machines where WinGet could not create a symlink.
$env:LOCALAPPDATA = Join-Path $env:RUNNER_TEMP 'Empty AppData'
$env:ProgramFiles = Join-Path $env:RUNNER_TEMP 'Empty Programs'
Confirm-ClaudeSetup
