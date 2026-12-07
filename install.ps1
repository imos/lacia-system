# Installs lacia on Windows from the latest release, in PowerShell:
#
#   irm https://raw.githubusercontent.com/imos/lacia-system/main/install.ps1 | iex
#
# It does what install.sh does on macOS and Linux: it fetches the binary for
# this machine (x64 or Arm64) and SHA256SUMS from the latest release, checks
# the one against the other, and runs lacia setup of the binary, which puts
# it in place and asks the rest. Arguments go to lacia setup when the script
# is run as a script block:
#
#   & ([scriptblock]::Create((irm <this URL>))) --repo <URL>
#
# LACIA_GOOGLE_CLIENT_ID, LACIA_GOOGLE_CLIENT_SECRET and LACIA_GITHUB_ORG
# reach lacia setup, being in the environment. It asks nothing itself, needs
# no administrator, and writes nothing but a temporary directory; lacia setup
# does the rest (docs/design/install.md).
#
# LACIA_DOWNLOAD_URL replaces the place of the release, for a test against
# a release on this machine.

# Everything is in a function called on the last line, so that a download
# cut short runs nothing. The function keeps its settings to itself, as iex
# runs it in the owner's session.
function Install-Lacia {
    param([string[]] $SetupArguments)
    Set-StrictMode -Version Latest
    $ErrorActionPreference = 'Stop'
    $ProgressPreference = 'SilentlyContinue'

    $url = 'https://github.com/imos/lacia-system/releases/latest/download'
    if ($env:LACIA_DOWNLOAD_URL) {
        $url = $env:LACIA_DOWNLOAD_URL
        if ($url -notmatch '\Ahttps://' -and $url -notmatch '\Ahttp://(127\.0\.0\.1|localhost)[:/]') {
            throw 'laciaの導入を止めました: LACIA_DOWNLOAD_URLには、https://で始まるURLを指定してください。'
        }
    }

    $architecture = $env:PROCESSOR_ARCHITECTURE
    try {
        $architecture = [System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture.ToString()
    } catch {
        # .NET before 4.7.1 does not tell the architecture of the OS.
    }
    switch ($architecture) {
        { $_ -in 'X64', 'AMD64' } { $asset = 'lacia-windows-amd64.exe' }
        { $_ -in 'Arm64', 'ARM64' } { $asset = 'lacia-windows-arm64.exe' }
        default { throw "laciaの導入を止めました: この端末のCPU（$architecture）向けのリリースはありません。Windowsのx64とArm64に対応しています。" }
    }

    # Windows PowerShell 5.1 may not offer TLS 1.2 unless asked.
    [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
    $dir = Join-Path ([System.IO.Path]::GetTempPath()) ('lacia-install-' + [guid]::NewGuid().ToString('N'))
    New-Item -ItemType Directory -Path $dir | Out-Null
    try {
        $sums = Join-Path $dir 'SHA256SUMS'
        $binary = Join-Path $dir 'lacia.exe'
        foreach ($file in @(@("$url/SHA256SUMS", $sums), @("$url/$asset", $binary))) {
            try {
                Invoke-WebRequest -UseBasicParsing -Uri $file[0] -OutFile $file[1]
            } catch {
                throw "laciaの導入を止めました: $($file[0]) を取得できませんでした。$($_.Exception.Message)"
            }
        }
        $wanted = @{}
        foreach ($line in Get-Content -LiteralPath $sums) {
            $fields = $line -split '\s+', 2
            if ($fields.Count -eq 2) {
                $wanted[$fields[1].TrimStart('*')] = $fields[0].ToLowerInvariant()
            }
        }
        # Get-FileHash is a script of a module that Windows PowerShell may
        # not load when started from PowerShell 7, as lacia update can be.
        $check = {
            param([string] $name, [string] $file)
            $stream = [System.IO.File]::OpenRead($file)
            try {
                $got = -join ([System.Security.Cryptography.SHA256]::Create().ComputeHash($stream) | ForEach-Object { $_.ToString('x2') })
            } finally {
                $stream.Dispose()
            }
            if (!$wanted.ContainsKey($name) -or $wanted[$name] -ne $got) {
                throw "laciaの導入を止めました: 取得した${name}が、チェックサムの一覧と合いません。取得の途中で壊れたおそれがあります。もう1度実行してください。"
            }
        }
        & $check $asset $binary
        # The launcher that becomes ~/.local/bin/lacia.exe comes with the
        # releases that list it; lacia setup finds it beside the binary.
        $launcher = $asset -replace '^lacia-', 'lacia-launcher-'
        if ($wanted.ContainsKey($launcher)) {
            $launcherFile = Join-Path $dir 'lacia-launcher.exe'
            try {
                Invoke-WebRequest -UseBasicParsing -Uri "$url/$launcher" -OutFile $launcherFile
            } catch {
                throw "laciaの導入を止めました: $url/$launcher を取得できませんでした。$($_.Exception.Message)"
            }
            & $check $launcher $launcherFile
        }
        & $binary setup @SetupArguments
        if ($LASTEXITCODE -ne 0) {
            throw 'laciaの導入を止めました: lacia setupを終えられませんでした。上に出た理由をご確認ください。'
        }
    } finally {
        Remove-Item -LiteralPath $dir -Recurse -Force -ErrorAction SilentlyContinue
    }
}

Install-Lacia -SetupArguments $args
