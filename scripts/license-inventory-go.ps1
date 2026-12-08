param([string]$Go = "go")
$ErrorActionPreference = "Stop"
$root = Split-Path $PSScriptRoot -Parent
$previousProxy = $env:GOPROXY
Push-Location (Join-Path $root "backend")
try {
    $env:GOPROXY = "off"
    $lines = & $Go list -deps -f '{{with .Module}}{{.Path}}|{{.Version}}|{{.Dir}}{{end}}' ./cmd/...
    if ($LASTEXITCODE -ne 0) { throw "go list failed ($LASTEXITCODE)" }
    $rows = @($lines | Sort-Object -Unique | Where-Object { $_ -and $_ -notmatch '^example.com/orbit/backend\|' } | ForEach-Object {
        $parts = $_ -split '\|'
        $licenses = @(Get-ChildItem -LiteralPath $parts[2] -File | Where-Object { $_.Name -match '^(LICENSE|COPYING|LICENCE)' })
        [PSCustomObject]@{
            Module = $parts[0]
            Version = $parts[1]
            Files = @($licenses | ForEach-Object {
                [PSCustomObject]@{
                    Name = $_.Name
                    SHA256 = (Get-FileHash $_.FullName -Algorithm SHA256).Hash
                    Text = Get-Content $_.FullName -Raw
                }
            })
        }
    })
    $target = Join-Path $root "docs/license-audit"
    New-Item -ItemType Directory -Force $target | Out-Null
    $rows | ConvertTo-Json -Depth 5 | Set-Content (Join-Path $target "go-runtime.json") -Encoding utf8
    Write-Output "Go runtime modules: $($rows.Count); missing root license files: $(@($rows | Where-Object { $_.Files.Count -eq 0 }).Count)"
} finally {
    $env:GOPROXY = $previousProxy
    Pop-Location
}
