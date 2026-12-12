$ErrorActionPreference = 'Stop'
try {
    Set-Location -LiteralPath (Join-Path $PSScriptRoot '..\..')
    . .\scripts\bootstrap.ps1
    Set-Location -LiteralPath '.\backend'
    $env:CGO_ENABLED = '0'
    & go run -mod=readonly ./cmd/reset-password
    $status = $LASTEXITCODE
} catch {
    [Console]::Error.WriteLine($_.Exception.Message)
    $status = 1
}
if (![Console]::IsInputRedirected) {
    Read-Host '请查看上方结果。按回车键关闭窗口' | Out-Null
}
exit $status
