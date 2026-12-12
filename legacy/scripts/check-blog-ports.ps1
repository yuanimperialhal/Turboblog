$ErrorActionPreference = 'Stop'
$port = 8080
if ($env:PORT) {
    $port = [int]$env:PORT
} elseif ($null -eq $env:ENV_FILE -or $env:ENV_FILE) {
    $file = if ($env:ENV_FILE) { $env:ENV_FILE } else { '.env' }
    if (![IO.Path]::IsPathRooted($file)) {
        $file = Join-Path "$PSScriptRoot\..\..\backend" $file
    }
    if (Test-Path -LiteralPath $file -PathType Leaf) {
        # Probe only a literal port. Never evaluate dotenv contents as shell code.
        foreach ($line in Get-Content -LiteralPath $file -Encoding UTF8) {
            if ($line -cmatch '^\s*(?:export\s+)?PORT\s*=\s*["'']?(\d+)["'']?\s*(?:#.*)?$') {
                $port = [int]$Matches[1]
            }
        }
    }
}
if ($port -lt 1 -or $port -gt 65535) { throw 'Invalid PORT.' }
$addresses = @([Net.IPAddress]::Any)
if ([Net.Sockets.Socket]::OSSupportsIPv6) { $addresses += [Net.IPAddress]::IPv6Any }
foreach ($candidate in @($port, 5173, 8080) | Select-Object -Unique) {
    foreach ($address in $addresses) {
        $probe = [Net.Sockets.TcpListener]::new($address, $candidate)
        try {
            $probe.ExclusiveAddressUse = $true
            $probe.Start()
        } catch {
            [Console]::Error.WriteLine("Port $candidate is busy or unavailable. Stop the current service before switching backends.")
            exit 1
        } finally {
            $probe.Stop()
        }
    }
}
