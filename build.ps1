# Builds build\bin\NSKMetro.exe (+ .sha256).   ./build.ps1 -Version 1.0.0
param([string]$Version = "0.0.0-dev")
$ErrorActionPreference = "Stop"
Set-Location $PSScriptRoot

$num = ($Version -split '-')[0].Split('.')
while ($num.Count -lt 4) { $num += '0' }
$fileVersion = ($num[0..3] -join '.')

# icon, version info and the Windows manifest (DPI awareness, common controls)
go run github.com/tc-hib/go-winres@v0.3.3 simply --arch amd64 --manifest gui --icon build/icon/icon.png `
    --product-name "Novosibirsk Metrostroi" --file-description "Novosibirsk Metrostroi launcher" `
    --original-filename NSKMetro.exe --file-version $fileVersion --product-version $fileVersion `
    --copyright "Novosibirsk Metrostroi launcher contributors, MIT"
if ($LASTEXITCODE -ne 0) { throw "go-winres failed" }

New-Item -ItemType Directory -Force build/bin | Out-Null
go build -trimpath -tags desktop,production -ldflags "-s -w -H windowsgui -X main.version=$Version" -o build/bin/NSKMetro.exe .
if ($LASTEXITCODE -ne 0) { throw "go build failed" }

$hash = (Get-FileHash build/bin/NSKMetro.exe -Algorithm SHA256).Hash.ToLower()
[IO.File]::WriteAllText("$PSScriptRoot/build/bin/NSKMetro.exe.sha256", "$hash  NSKMetro.exe`n")
Write-Host "NSKMetro.exe $Version  sha256 $hash"
