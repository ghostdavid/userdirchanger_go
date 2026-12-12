[CmdletBinding()]
param()

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

$projectRoot = $PSScriptRoot
$version = (Get-Content -LiteralPath (Join-Path $projectRoot 'internal/buildinfo/VERSION') -Raw).Trim()
if ($version -notmatch '^\d+\.\d+\.\d+$') {
    throw 'The project version must use three numeric components.'
}
$config = Get-Content -LiteralPath (Join-Path $projectRoot 'mygo.json') -Raw | ConvertFrom-Json
if ($config.version -ne $version) {
    throw 'mygo.json and internal/buildinfo/VERSION contain different versions.'
}
$manifestPath = Join-Path $projectRoot 'resources/app.manifest'
$iconPath = Join-Path $projectRoot 'resources/icon.ico'
$manifestText = Get-Content -LiteralPath $manifestPath -Raw
if ($manifestText -notmatch [regex]::Escape('level="requireAdministrator"')) {
    throw 'The application manifest must request administrator privileges.'
}
if ($manifestText -notmatch [regex]::Escape("version=`"$version.0`"")) {
    throw 'The application manifest and project version differ.'
}

$packageDirectory = Join-Path $projectRoot ".local/userdirchanger_go-v$version"
$executablePath = Join-Path $packageDirectory 'userdirchanger_go.exe'
$resourcePath = Join-Path $projectRoot 'userdirchanger_windows_amd64.syso'
New-Item -ItemType Directory -Path $packageDirectory -Force | Out-Null

Push-Location $projectRoot
try {
    & go tool rsrc -arch amd64 -manifest $manifestPath -ico $iconPath -o $resourcePath
    if ($LASTEXITCODE -ne 0) {
        throw 'go tool rsrc failed.'
    }
    $env:CGO_ENABLED = '0'
    & go build -trimpath -tags 'mygo_noinspector,mygo_nowebview' `
        -ldflags '-s -w -H=windowsgui -X userdirchanger_go/internal/buildinfo.Signature=Local' `
        -o $executablePath .
    if ($LASTEXITCODE -ne 0) {
        throw 'go build failed.'
    }
}
finally {
    Pop-Location
    if (Test-Path -LiteralPath $resourcePath) {
        Remove-Item -LiteralPath $resourcePath -Force
    }
}

Copy-Item -LiteralPath (Join-Path $projectRoot 'LICENSE') -Destination (Join-Path $packageDirectory 'LICENSE') -Force
Copy-Item -LiteralPath (Join-Path $projectRoot 'THIRD_PARTY_NOTICES.md') -Destination (Join-Path $packageDirectory 'THIRD_PARTY_NOTICES.md') -Force

[pscustomobject]@{
    Version = "v$version"
    Executable = $executablePath
    Package = $packageDirectory
}
