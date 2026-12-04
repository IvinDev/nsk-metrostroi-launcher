# Screenshot of the launcher UI (mock backend) with headless Edge.
#   tools\shot.ps1 -Hash "ready&page=line" -Out shot.png
param([string]$Hash = "", [string]$Out = "shot.png", [int]$W = 1200, [int]$H = 720, [int]$Budget = 6000)
$edge = "C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe"
$index = Join-Path $PSScriptRoot "..\frontend\dist\index.html" | Resolve-Path
$url = ([uri]$index.Path).AbsoluteUri + $(if ($Hash) { "#" + $Hash } else { "" })
$prof = Join-Path $PSScriptRoot "..\edge-profile"
$outFull = [IO.Path]::GetFullPath($Out)
Start-Process -FilePath $edge -ArgumentList "--headless=new", "--disable-gpu", "--user-data-dir=$prof", "--hide-scrollbars",
  "--allow-file-access-from-files", "--screenshot=$outFull", "--window-size=$W,$H", "--virtual-time-budget=$Budget", $url -Wait
Get-Item $outFull | Select-Object Name, Length
