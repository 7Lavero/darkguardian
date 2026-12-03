$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $MyInvocation.MyCommand.Path
$toolchain = 'C:\Users\HP\AppData\Local\Temp\opencode\go-toolchain'
$zip = 'C:\Users\HP\AppData\Local\Temp\opencode\go1.27.4.windows-amd64.zip'
$go = Join-Path $toolchain 'go\bin\go.exe'
if (-not (Test-Path -LiteralPath $go) -and (Test-Path -LiteralPath $zip)) {
    Expand-Archive -LiteralPath $zip -DestinationPath $toolchain
}
if (-not (Test-Path -LiteralPath $go)) { $go = 'go' }
$exe = Join-Path $root 'dg.exe'

& $go build -o $exe (Join-Path $root 'cmd\dg')
if (-not $?) { throw 'Build failed' }

$work = Join-Path $env:TEMP 'dg-test'
New-Item -ItemType Directory -Force -Path $work | Out-Null
$config = @'
version: 1
rules:
  - name: test
    match_host: "*"
    match_path: "*"
    faults:
      - type: "http_error"
        probability: 1.0
        status_codes: [503]
'@
Set-Content -LiteralPath (Join-Path $work 'darkguardian.yaml') -Value $config -Encoding ASCII

$server = Start-Process -FilePath 'python' -ArgumentList '-m','http.server','18080','--bind','0.0.0.0' -WorkingDirectory $work -PassThru -WindowStyle Hidden
Start-Sleep -Seconds 3

Push-Location $work
try {
    Write-Host '=== 1. dg run ==='
    & $exe run --include-local --seed 1 -- curl.exe --fail -sS http://127.0.0.1:18080/
    Write-Host "run exit: $LASTEXITCODE"

    Write-Host '=== 2. dg replay ==='
    & $exe replay '.dg-trace.json'
    Write-Host "replay exit: $LASTEXITCODE"

    Write-Host '=== 3. dg replay --shrink ==='
    & $exe replay --shrink '.dg-trace.json'
    Write-Host "shrink exit: $LASTEXITCODE"

    Write-Host '=== 4. dg fuzz ==='
    & $exe fuzz --include-local --runs 3 -- curl.exe --fail -sS http://127.0.0.1:18080/
    Write-Host "fuzz exit: $LASTEXITCODE"
} finally {
    Pop-Location
    Stop-Process -Id $server.Id -Force -ErrorAction SilentlyContinue
}
