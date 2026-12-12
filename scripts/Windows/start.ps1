$ErrorActionPreference = 'Stop'
$launchArgs = @($args)
try {
    Set-Location -LiteralPath (Join-Path $PSScriptRoot '..\..')
    . .\scripts\bootstrap.ps1
    & node scripts/launch.mjs @launchArgs
    $status = $LASTEXITCODE
} catch {
    [Console]::Error.WriteLine($_.Exception.Message)
    $status = 1
}
if ($status -ne 0 -and $status -ne 130 -and $launchArgs -notcontains '--no-browser' -and ![Console]::IsInputRedirected) {
    Read-Host '启动失败，请查看上方提示。按回车键关闭窗口' | Out-Null
}
exit $status
