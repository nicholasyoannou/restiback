# Builds bin\Restiback.exe, and the installer when NSIS (makensis) is on the PATH. Needs Go 1.27, Node 22 and:
#   go install github.com/wailsapp/wails/v3/cmd/wails3@v3.2.0
$ErrorActionPreference = 'Stop'
Set-Location $PSScriptRoot
function Run { & $args[0] $args[1..$args.Count]; if ($LASTEXITCODE) { throw "$($args[0]) failed" } }

Run wails3 generate bindings -ts -i -d frontend/bindings
Push-Location frontend
Run npm.cmd ci --no-audit --no-fund
Run npm.cmd run build
Pop-Location
Run wails3 generate syso -arch amd64 -icon assets/icon.ico -manifest packaging/app.manifest -info packaging/info.json -out restiback_windows_amd64.syso
# GitHub Actions sets GITHUB_REPOSITORY, which tells the program where to look for updates.
$from = "-X github.com/nicholasyoannou/restiback/internal/update.Repository=$env:GITHUB_REPOSITORY"
Run go build -tags production -trimpath "-ldflags=-s -w -H windowsgui $from" -o bin/Restiback.exe .
Write-Host 'Built bin\Restiback.exe'

# The licences of the libraries inside the program ask to be passed on with it.
$libraries = @(Run go env GOROOT) + @(Run go list -tags production -deps -f '{{with .Module}}{{if not .Main}}{{.Dir}}{{end}}{{end}}' .) +
    @(Run npm.cmd --prefix frontend ls --omit=dev --all --parseable | Select-Object -Skip 1) | Sort-Object -Unique
$libraries | ForEach-Object {
    $name = if ($_ -match '[\\/](?:node_modules|pkg[\\/]mod)[\\/](.+)$') { $Matches[1] } else { 'Go' }
    Get-ChildItem $_ -File | Where-Object Name -Match '^(licen[cs]e|copying|notice)' | ForEach-Object { "==== $name", '', (Get-Content $_.FullName -Raw), '' }
} | Set-Content bin/THIRD-PARTY.txt -Encoding utf8

if (Get-Command makensis -ErrorAction SilentlyContinue) {
    $version = [regex]::Match((Get-Content window.go -Raw), 'version = "([\d.]+)"').Groups[1].Value
    Run wails3 generate webview2bootstrapper -dir packaging
    Run makensis -V2 "-DVERSION=$version" packaging/installer.nsi
    Write-Host "Built bin\Restiback-$version-setup.exe"
}
