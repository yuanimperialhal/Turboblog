# Dot-source from the repository root. Only process environment changes escape this scope.
& {
    $ErrorActionPreference = 'Stop'
    $ProgressPreference = 'SilentlyContinue'
    $root = (Get-Location).Path
    $tools = Join-Path $root '.turbo\tools'
    $manual = '请检查网络或手动安装 Node.js 22.19+（含 npm）和 Go 1.25+ 后重试。'

    function Test-TurboNode {
        try {
            $v = node.exe --version 2>$null
            if ($LASTEXITCODE -ne 0 -or $v -notmatch '^v(\d+\.\d+\.\d+)$' -or [version]$Matches[1] -lt [version]'22.19.0') { return $false }
            npm.cmd --version *> $null
            return $LASTEXITCODE -eq 0
        } catch { return $false }
    }

    function Test-TurboGo {
        try {
            $v = go.exe version 2>$null
            return $LASTEXITCODE -eq 0 -and $v -match '^go version go(\d+\.\d+(?:\.\d+)?) ' -and [version]$Matches[1] -ge [version]'1.25'
        } catch { return $false }
    }

    function Install-TurboArchive($uri, $hash, $folder, $destination) {
        if (Test-Path -LiteralPath $destination -PathType Container) { return }
        Write-Host "正在准备 $(Split-Path $destination -Leaf)…"
        $stage = Join-Path $tools ('.prepare-' + [guid]::NewGuid().ToString('N'))
        $zip = Join-Path $stage 'package.zip'
        $unpack = Join-Path $stage 'unpack'
        $protocol = [Net.ServicePointManager]::SecurityProtocol
        try {
            [void][IO.Directory]::CreateDirectory($stage)
            [Net.ServicePointManager]::SecurityProtocol = $protocol -bor [Net.SecurityProtocolType]::Tls12
            Invoke-WebRequest -UseBasicParsing -Uri $uri -OutFile $zip -MaximumRedirection 0 -TimeoutSec 300
            $sha = [Security.Cryptography.SHA256]::Create()
            $stream = [IO.File]::OpenRead($zip)
            try { $actual = [BitConverter]::ToString($sha.ComputeHash($stream)).Replace('-', '') }
            finally { $stream.Dispose(); $sha.Dispose() }
            if ($actual -ne $hash) { throw 'SHA-256' }
            Add-Type -AssemblyName System.IO.Compression.FileSystem
            [IO.Compression.ZipFile]::ExtractToDirectory($zip, $unpack)
            [IO.Directory]::Move((Join-Path $unpack $folder), $destination)
        } catch {
            if ($_.Exception.Message -eq 'SHA-256') { throw "SHA-256 校验失败，已停止安装。$manual" }
            throw "工具下载或解压失败。$manual"
        } finally {
            [Net.ServicePointManager]::SecurityProtocol = $protocol
            if (Test-Path -LiteralPath $stage) {
                $resolved = (Resolve-Path -LiteralPath $stage).Path
                if ((Split-Path $resolved -Parent) -eq $tools -and (Split-Path $resolved -Leaf) -match '^\.prepare-[0-9a-f]{32}$') {
                    Remove-Item -LiteralPath $resolved -Recurse -Force -ErrorAction SilentlyContinue
                }
            }
        }
    }

    $legacy = Join-Path $root '.codex_tmp'
    if (!(Test-TurboGo) -and (Test-Path -LiteralPath (Join-Path $legacy 'go\bin\go.exe'))) {
        $env:Path = "$legacy\go\bin;$env:Path"
        $env:GOROOT = $null
        if (Test-TurboGo) {
            if (!$env:GOCACHE) { $env:GOCACHE = Join-Path $legacy 'gocache' }
            if (!$env:GOPATH) { $env:GOPATH = Join-Path $legacy 'gopath' }
        }
    }
    if ((Test-TurboNode) -and (Test-TurboGo)) { return }

    # SHA-256 from nodejs.org/dist/v24.24.0/SHASUMS256.txt and go.dev/dl/.
    $arch = $env:PROCESSOR_ARCHITECTURE
    if ($env:PROCESSOR_ARCHITEW6432) { $arch = $env:PROCESSOR_ARCHITEW6432 }
    switch ($arch) {
        'AMD64' {
            $nodeArch = 'x64'
            $goArch = 'amd64'
            $nodeHash = '97cde0e6f2bfc44422cdb37ea507ca06f257b8bd70852ee532d44684e46561fc'
            $goHash = '9c7ccefaccc9865cc5493fb02f6eddc053d45acbc6e86f30ab6c400613d7fcf4'
        }
        'ARM64' {
            $nodeArch = 'arm64'
            $goArch = 'arm64'
            $nodeHash = 'e182bd1026a6811c5ef22d8380dcc0bbb78006f752ee911f830f9b418e0da22f'
            $goHash = 'c197d382c02a4f74f1d693fd055d8901d485457f8509c3ddd07a445635d86ef3'
        }
        default { throw "当前架构不支持自动下载。$manual" }
    }
    if (!(Test-TurboNode)) {
        $name = "node-v24.24.0-win-$nodeArch"
        $dir = Join-Path $tools $name
        Install-TurboArchive "https://nodejs.org/dist/v24.24.0/$name.zip" $nodeHash $name $dir
        $env:Path = "$dir;$env:Path"
        if (!(Test-TurboNode)) { throw "Node.js 或 npm 无法运行。$manual" }
    }
    if (!(Test-TurboGo)) {
        $dir = Join-Path $tools "go1.26.12-windows-$goArch"
        Install-TurboArchive "https://dl.google.com/go/go1.26.12.windows-$goArch.zip" $goHash 'go' $dir
        $env:Path = "$dir\bin;$env:Path"
        $env:GOROOT = $null
        if (!(Test-TurboGo)) { throw "Go 无法运行。$manual" }
    }
}
