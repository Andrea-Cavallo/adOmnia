# Install/update a user-owned Windows copy; preserves all application data.
[CmdletBinding()]
param(
    [string]$Version = 'latest',
    [string]$Destination = "$env:LOCALAPPDATA\Programs\adOmnia\adomnia.exe",
    [switch]$Yes
)
$ErrorActionPreference = 'Stop'
if ($env:OS -ne 'Windows_NT') { throw 'Use install.sh on Linux/macOS.' }
if ($env:PROCESSOR_ARCHITECTURE -ne 'AMD64' -and $env:PROCESSOR_ARCHITEW6432 -ne 'AMD64') { throw 'Only Windows x86_64 releases are available.' }
if ($Version -ne 'latest' -and $Version -notmatch '^v?\d+\.\d+\.\d+([-+][A-Za-z0-9.-]+)?$') { throw 'Invalid release version.' }
if (Get-Process -Name adomnia -ErrorAction SilentlyContinue) { throw 'Close adOmnia before running this script.' }
$Destination = [IO.Path]::GetFullPath($Destination)
if ([IO.Path]::GetExtension($Destination) -ne '.exe') { throw 'Destination must be an .exe path.' }
if ((Test-Path -LiteralPath $Destination) -and ((Get-Item -LiteralPath $Destination).Attributes -band [IO.FileAttributes]::ReparsePoint)) { throw 'Symlink destinations are not supported.' }
$backup = "$Destination.adomnia-previous"
if (Test-Path -LiteralPath $backup) { throw 'A previous backup exists; review it before updating again.' }
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
$api = 'https://api.github.com/repos/Andrea-Cavallo/adOmnia/releases'
$endpoint = "$api/latest"
if ($Version -ne 'latest') { if (-not $Version.StartsWith('v')) { $Version = "v$Version" }; $endpoint = "$api/tags/$Version" }
$release = Invoke-RestMethod -Uri $endpoint -TimeoutSec 30
$package = @($release.assets | Where-Object { $_.name -cmatch '^adomnia-\d.*-windows-amd64\.exe$' })
$checksums = @($release.assets | Where-Object { $_.name -ceq 'SHA256SUMS.txt' })
if ($package.Count -ne 1 -or $checksums.Count -ne 1) { throw 'Release is missing the executable/checksums.' }
foreach ($asset in @($package[0], $checksums[0])) {
    if (-not $asset.browser_download_url.StartsWith('https://github.com/Andrea-Cavallo/adOmnia/releases/download/')) { throw 'Untrusted asset URL.' }
}
Write-Host "Release: $($release.tag_name). Destination: $Destination"
if (-not $Yes -and (Read-Host 'Download and install? [y/N]') -ne 'y') { return }
$work = Join-Path ([IO.Path]::GetTempPath()) ([Guid]::NewGuid().ToString())
$staged = $null
New-Item -ItemType Directory -Path $work | Out-Null
try {
    $download = Join-Path $work 'adomnia.exe'
    $sums = Join-Path $work 'SHA256SUMS.txt'
    Invoke-WebRequest -UseBasicParsing -Uri $package[0].browser_download_url -OutFile $download -TimeoutSec 1200
    Invoke-WebRequest -UseBasicParsing -Uri $checksums[0].browser_download_url -OutFile $sums -TimeoutSec 30
    $expected = @(Get-Content -LiteralPath $sums | ForEach-Object {
        if ($_ -match '^([a-fA-F0-9]{64})\s+\*?(.+)$' -and $Matches[2] -ceq $package[0].name) { $Matches[1] }
    })
    $actual = (Get-FileHash -LiteralPath $download -Algorithm SHA256).Hash
    if ($expected.Count -ne 1 -or $actual -ne $expected[0]) { throw 'Checksum rejected; nothing installed.' }
    $directory = Split-Path -Parent $Destination
    New-Item -ItemType Directory -Force -Path $directory | Out-Null
    $staged = Join-Path $directory ('.adomnia-install-' + [Guid]::NewGuid().ToString() + '.exe')
    Copy-Item -LiteralPath $download -Destination $staged
    if (Test-Path -LiteralPath $Destination) { Move-Item -LiteralPath $Destination -Destination $backup }
    try { Move-Item -LiteralPath $staged -Destination $Destination }
    catch {
        if (Test-Path -LiteralPath $backup) { Move-Item -LiteralPath $backup -Destination $Destination }
        throw
    }
    Write-Host "Installed: $Destination"
    # Command launchers (the VS Code bin\code pattern): bin\adomnia backs the bare
    # `adomnia` command in WSL and Git Bash — a bare name there never falls back to
    # adomnia.exe — and bin\adomnia.cmd serves cmd and PowerShell. The script bytes
    # are build\windows\launchers\adomnia (LF; a CRLF copy dies on its own shebang);
    # a test keeps this copy in sync.
    $binDir = Join-Path $directory 'bin'
    New-Item -ItemType Directory -Force -Path $binDir | Out-Null
    [IO.File]::WriteAllBytes((Join-Path $binDir 'adomnia'), [Convert]::FromBase64String('IyEvdXNyL2Jpbi9lbnYgc2gKIyBhZE9tbmlhIGNvbW1hbmQgbGF1bmNoZXIgZm9yIFdTTCBhbmQgR2l0IEJhc2guCiMKIyBJbnN0YWxsZWQgYXMgImFkb21uaWEiIHdpdGggbm8gZmlsZSBleHRlbnNpb24sIG5leHQgdG8gdGhlIGxhdW5jaGVycyBvZiB0aGUKIyBXaW5kb3dzIGluc3RhbGwgKCRJTlNURElSXGJpbiwgYWxvbmdzaWRlIGFkb21uaWEuY21kKS4gQSBiYXJlICJhZG9tbmlhIiB0eXBlZAojIGluIFdTTCBvbmx5IHJlc29sdmVzIHRvIGEgZmlsZSBsaXRlcmFsbHkgbmFtZWQgImFkb21uaWEiOiBXU0wgbmV2ZXIgZmFsbHMgYmFjawojIHRvIGFkb21uaWEuZXhlIG9uIHRoZSBQQVRILCB3aGljaCBpcyB3aHkgdGhpcyBzY3JpcHQgZXhpc3RzICh0aGUgc2FtZSB0cmljayBhcwojIFZTIENvZGUncyBiaW5cY29kZSkuIGNtZCBhbmQgUG93ZXJTaGVsbCByZXNvbHZlIGFkb21uaWEuZXhlIG9uIHRoZWlyIG93bi4KIwojIFVuZGVyIFdTTCwgZXZlcnkgYXJndW1lbnQgdGhhdCBuYW1lcyBhIHJlYWwgcGF0aCBpbiB0aGUgZGlzdHJpYnV0aW9uIGlzCiMgcmV3cml0dGVuIHdpdGggd3NscGF0aCwgc28gdGhlIFdpbmRvd3MgYXBwIHJlY2VpdmVzIHRoZQojIFxcd3NsLmxvY2FsaG9zdFw8ZGlzdHJvPlwuLi4gZm9ybSBhbmQgcnVucyB0aGF0IHByb2plY3QncyB0b29scyBpbnNpZGUgdGhlCiMgZGlzdHJpYnV0aW9uIChzZWUgZG9jcy9DT0RFLVNUVURJTy5tZCkuIEV2ZXJ5dGhpbmcgZWxzZSBwYXNzZXMgdGhyb3VnaC4KIwojIE11c3QgYmUgc3RvcmVkIHdpdGggTEYgbGluZSBlbmRpbmdzOiBhIENSTEYgY29weSBkaWVzIG9uIGl0cyBvd24gc2hlYmFuZy4KCnNldCAtdQoKc2VsZj0kMApjYXNlICRzZWxmIGluCiAgKi8qKSA7OwogICopIHNlbGY9JChjb21tYW5kIC12ICIkc2VsZiIgMj4vZGV2L251bGwgfHwgcHJpbnRmICclcycgIiRzZWxmIikgOzsKZXNhYwppZiBjb21tYW5kIC12IHJlYWxwYXRoID4vZGV2L251bGwgMj4mMTsgdGhlbgogIHNlbGY9JChyZWFscGF0aCAiJHNlbGYiIDI+L2Rldi9udWxsIHx8IHByaW50ZiAnJXMnICIkc2VsZiIpCmZpCmRpcj0kKGRpcm5hbWUgIiRzZWxmIikKCiMgYGFkb21uaWEgaW5zdGFsbC1jbGlgIGFuZCBgYWRvbW5pYSBpbnN0YWxsLXdzbC1jbGlgIHdyaXRlIHRoZSBwYXRoIG9mIGFkb21uaWEuZXhlIGhlcmUgKEM6Ly4uLiksCiMgZm9yIGEgY29weSBvZiB0aGlzIHNjcmlwdCB0aGF0IGRvZXMgbm90IGxpdmUgbmV4dCB0byBpdC4KaW5zdGFsbGVkPQoKYXBwPQppZiBbIC1uICIkaW5zdGFsbGVkIiBdOyB0aGVuCiAgaWYgWyAtbiAiJHtXU0xfRElTVFJPX05BTUU6LX0iIF0gJiYgY29tbWFuZCAtdiB3c2xwYXRoID4vZGV2L251bGwgMj4mMTsgdGhlbgogICAgaW5zdGFsbGVkPSQod3NscGF0aCAtdSAiJGluc3RhbGxlZCIgMj4vZGV2L251bGwgfHwgcHJpbnRmICclcycgIiRpbnN0YWxsZWQiKQogIGZpCiAgaWYgWyAtZiAiJGluc3RhbGxlZCIgXTsgdGhlbiBhcHA9JGluc3RhbGxlZDsgZmkKZmkKZm9yIGNhbmRpZGF0ZSBpbiBcCiAgIiRkaXIvLi4vYWRvbW5pYS5leGUiIFwKICAiJGRpci9hZG9tbmlhLmV4ZSIgXAogICIkZGlyLy4uL2FwcHMvYWRvbW5pYS9jdXJyZW50L2Fkb21uaWEuZXhlIgpkbwogIGlmIFsgLW4gIiRhcHAiIF07IHRoZW4gYnJlYWs7IGZpCiAgaWYgWyAtZiAiJGNhbmRpZGF0ZSIgXTsgdGhlbiBhcHA9JGNhbmRpZGF0ZTsgZmkKZG9uZQppZiBbIC16ICIkYXBwIiBdICYmIGNvbW1hbmQgLXYgYWRvbW5pYS5leGUgPi9kZXYvbnVsbCAyPiYxOyB0aGVuCiAgYXBwPWFkb21uaWEuZXhlCmZpCmlmIFsgLXogIiRhcHAiIF07IHRoZW4KICBwcmludGYgJyVzXG4nICJhZG9tbmlhOiBjYW5ub3QgZmluZCBhZG9tbmlhLmV4ZSBmb3IgJDA7IHJlaW5zdGFsbCBhZE9tbmlhLCBvciBydW4gYWRvbW5pYS5leGUgaW5zdGFsbC1jbGkgYWdhaW4iID4mMgogIGV4aXQgMTI3CmZpCgppZiBbIC1uICIke1dTTF9ESVNUUk9fTkFNRTotfSIgXSAmJiBjb21tYW5kIC12IHdzbHBhdGggPi9kZXYvbnVsbCAyPiYxOyB0aGVuCiAgZmlyc3Q9MQogIGZvciBhcmcgaW4gIiRAIjsgZG8KICAgIGNhc2UgJGZpcnN0JGFyZyBpbgogICAgICAjIEEgc3ViY29tbWFuZCBzdGF5cyBvbmUgZXZlbiB3aGVuIGEgZm9sZGVyIGhlcmUgaGFzIHRoZSBzYW1lIG5hbWUuCiAgICAgIDFydW58MWxpbnR8MW9wZW5hcGl8MXN0cmVzc3wxbWNwfDF2ZXJzaW9ufDFoZWxwfDFpbnN0YWxsLWNsaXwxaW5zdGFsbC13c2wtY2xpKSA7OwogICAgICAqKQogICAgICAgIGlmIFsgLWUgIiRhcmciIF07IHRoZW4KICAgICAgICAgIGFyZz0kKHdzbHBhdGggLW0gLS0gIiRhcmciIDI+L2Rldi9udWxsIHx8IHByaW50ZiAnJXMnICIkYXJnIikKICAgICAgICBmaQogICAgICAgIDs7CiAgICBlc2FjCiAgICBmaXJzdD0KICAgIHNldCAtLSAiJEAiICIkYXJnIgogICAgc2hpZnQKICBkb25lCmZpCgpleGVjICIkYXBwIiAiJEAiCg=='))
    $cmdWrapper = @(
        '@echo off'
        'rem adOmnia command launcher for cmd and PowerShell (the bin\code.cmd pattern).'
        'rem Forwards every argument to adomnia.exe one level up and returns its exit code.'
        'setlocal'
        '"%~dp0..\adomnia.exe" %*'
        'exit /b %ERRORLEVEL%'
    )
    [IO.File]::WriteAllText((Join-Path $binDir 'adomnia.cmd'), (($cmdWrapper -join "`r`n") + "`r`n"))
    # The bin folder goes to the user PATH once, so `adomnia` resolves in new terminals.
    # Read it raw: the expanded value would freeze entries such as %USERPROFILE%\bin.
    $userPath = (Get-Item -LiteralPath 'HKCU:\Environment').GetValue('Path', '', 'DoNotExpandEnvironmentNames')
    $parts = @($userPath -split ';' | Where-Object { $_ })
    $pathPresent = [bool]($parts | Where-Object { $_.TrimEnd('\') -ieq $binDir.TrimEnd('\') })
    # The 1.0.43 script saved Path as a plain string. Restore expansion on update.
    $repairPath = $false
    if ($pathPresent -and $userPath -match '%[^%]+%') {
        $pathKind = (Get-Item -LiteralPath 'HKCU:\Environment').GetValueKind('Path')
        $repairPath = $pathKind -eq [Microsoft.Win32.RegistryValueKind]::String
    }
    if (-not $pathPresent -or $repairPath) {
        $updatedPath = if ($pathPresent) { [string]$userPath } else { ($parts + $binDir) -join ';' }
        # Keep the value expandable so entries such as %USERPROFILE%\bin still work.
        # Environment.SetEnvironmentVariable would save it as a plain string.
        if (-not ('AdOmnia.EnvironmentBroadcast' -as [type])) {
            Add-Type -TypeDefinition @'
using System;
using System.Runtime.InteropServices;
namespace AdOmnia {
    public static class EnvironmentBroadcast {
        [DllImport("user32.dll", CharSet = CharSet.Unicode)]
        public static extern IntPtr SendMessageTimeout(IntPtr hWnd, uint msg, UIntPtr wParam, string lParam, uint flags, uint timeout, out UIntPtr result);
    }
}
'@
        }
        $environmentKey = [Microsoft.Win32.Registry]::CurrentUser.CreateSubKey('Environment')
        try {
            $environmentKey.SetValue('Path', $updatedPath, [Microsoft.Win32.RegistryValueKind]::ExpandString)
        }
        finally { $environmentKey.Close() }
        $broadcastResult = [UIntPtr]::Zero
        [void][AdOmnia.EnvironmentBroadcast]::SendMessageTimeout([IntPtr]0xffff, 0x001A, [UIntPtr]::Zero, 'Environment', 2, 1000, [ref]$broadcastResult)
    }
    Write-Host 'Launch adOmnia to verify it. Remove any PATH.adomnia-previous backup only after verification.'
    Write-Host 'The adomnia command is ready in new terminals (cmd, PowerShell, WSL, Git Bash).'
}
finally {
    Remove-Item -LiteralPath $work -Recurse -Force
    if ($staged -and (Test-Path -LiteralPath $staged)) { Remove-Item -LiteralPath $staged -Force }
}
