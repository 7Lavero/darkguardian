$ErrorActionPreference = "Stop"

$root = Resolve-Path (Join-Path $PSScriptRoot "..")
$work = Join-Path $env:TEMP ("dg-demo-" + [guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Force -Path $work | Out-Null
$server = $null
$go = "C:\Users\HP\AppData\Local\Temp\opencode\go-toolchain\go\bin\go.exe"
if (-not (Test-Path $go)) { $go = "go" }

try {
  Write-Host "+ go build -o dg.exe ./cmd/dg"
  Push-Location $root
  & $go build -o (Join-Path $work "dg.exe") ./cmd/dg
  Pop-Location

  @"
version: 1
rules:
  - name: demo
    match_host: "*"
    match_path: "*"
    faults:
      - type: http_error
        probability: 1.0
        status_codes: [503]
"@ | Set-Content -LiteralPath (Join-Path $work "darkguardian.yaml") -Encoding ASCII

  $site = Join-Path $work "site"
  New-Item -ItemType Directory -Force -Path $site | Out-Null
  "ok" | Set-Content -LiteralPath (Join-Path $site "index.html") -Encoding ASCII

  Write-Host "+ python -m http.server 18080 --bind 127.0.0.1"
  $server = Start-Process -FilePath python -ArgumentList "-m","http.server","18080","--bind","127.0.0.1" -WorkingDirectory $site -PassThru -WindowStyle Hidden
  Start-Sleep -Seconds 2

  Push-Location $work
  try {
    Write-Host "+ .\dg.exe run --include-local --seed 42 -- curl.exe --fail -sS http://127.0.0.1:18080/"
    & .\dg.exe run --include-local --seed 42 -- curl.exe --fail -sS http://127.0.0.1:18080/
    Write-Host ("run exit: " + $LASTEXITCODE)

    Write-Host "+ .\dg.exe replay .dg-trace.json"
    & .\dg.exe replay .dg-trace.json
    Write-Host ("replay exit: " + $LASTEXITCODE)

    Write-Host "+ .\dg.exe replay --shrink .dg-trace.json"
    & .\dg.exe replay --shrink .dg-trace.json
    Write-Host ("shrink exit: " + $LASTEXITCODE)
  }
  finally {
    Pop-Location
  }
}
finally {
  if ($server -and -not $server.HasExited) {
    Stop-Process -Id $server.Id -Force -ErrorAction SilentlyContinue
  }
  Remove-Item -Recurse -Force $work -ErrorAction SilentlyContinue
}
