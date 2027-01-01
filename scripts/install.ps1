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
    [IO.File]::WriteAllBytes((Join-Path $binDir 'adomnia'), [Convert]::FromBase64String('IyEvdXNyL2Jpbi9lbnYgc2gKIyBhZE9tbmlhIGNvbW1hbmQgbGF1bmNoZXIgZm9yIFdTTCBhbmQgR2l0IEJhc2guCiMKIyBJbnN0YWxsZWQgYXMgImFkb21uaWEiIHdpdGggbm8gZmlsZSBleHRlbnNpb24sIG5leHQgdG8gdGhlIGxhdW5jaGVycyBvZiB0aGUKIyBXaW5kb3dzIGluc3RhbGwgKCRJTlNURElSXGJpbiwgYWxvbmdzaWRlIGFkb21uaWEuY21kKS4gQSBiYXJlICJhZG9tbmlhIiB0eXBlZAojIGluIFdTTCBvbmx5IHJlc29sdmVzIHRvIGEgZmlsZSBsaXRlcmFsbHkgbmFtZWQgImFkb21uaWEiOiBXU0wgbmV2ZXIgZmFsbHMgYmFjawojIHRvIGFkb21uaWEuZXhlIG9uIHRoZSBQQVRILCB3aGljaCBpcyB3aHkgdGhpcyBzY3JpcHQgZXhpc3RzICh0aGUgc2FtZSB0cmljayBhcwojIFZTIENvZGUncyBiaW5cY29kZSkuIGNtZCBhbmQgUG93ZXJTaGVsbCByZXNvbHZlIGFkb21uaWEuZXhlIG9uIHRoZWlyIG93bi4KIwojIFVuZGVyIFdTTCwgZXZlcnkgYXJndW1lbnQgdGhhdCBuYW1lcyBhIHJlYWwgcGF0aCBpbiB0aGUgZGlzdHJpYnV0aW9uIGlzCiMgcmV3cml0dGVuIHdpdGggd3NscGF0aCwgc28gdGhlIFdpbmRvd3MgYXBwIHJlY2VpdmVzIHRoZQojIFxcd3NsLmxvY2FsaG9zdFw8ZGlzdHJvPlwuLi4gZm9ybSBhbmQgcnVucyB0aGF0IHByb2plY3QncyB0b29scyBpbnNpZGUgdGhlCiMgZGlzdHJpYnV0aW9uIChzZWUgZG9jcy9DT0RFLVNUVURJTy5tZCkuIEV2ZXJ5dGhpbmcgZWxzZSBwYXNzZXMgdGhyb3VnaC4KIwojIEEgZGVza3RvcCBsYXVuY2ggdW5kZXIgV1NMIGlzIGRldGFjaGVkOiBXU0wgd2FpdHMgZm9yIGV2ZXJ5IHByb2Nlc3MgaXQKIyBzdGFydGVkLCBhbmQgYWRPbW5pYSBzdGF5cyBvcGVuLCBzbyBleGVjIHdvdWxkIGhvbGQgdGhlIHRlcm1pbmFsIGZvciB0aGUKIyB3aG9sZSBsaWZlIG9mIHRoZSB3aW5kb3cuIHNldHNpZCBnaXZlcyB0aGUgYXBwIGl0cyBvd24gc2Vzc2lvbiwgc28gaXQga2VlcHMKIyBydW5uaW5nIGFmdGVyIHRoaXMgV1NMIHNlc3Npb24gZW5kcywgZXZlbiB3aGVuIHRoaXMgc2NyaXB0IGlzIHRoZSBsYXN0IHRoaW5nCiMgcnVubmluZzsgdGhlIHJlZGlyZWN0cyBsZXQgZ28gb2YgdGhlIHRlcm1pbmFsJ3Mgc3RkaW8uIFRoaXMgaXMgd2hhdCB0aGUgVlMKIyBDb2RlIHdpbmRvdyBkb2VzIHdoZW4gaXRzIHRlcm1pbmFsIGNsb3Nlcy4gSGVhZGxlc3Mgc3ViY29tbWFuZHMgKHJ1biwgbGludCwKIyBtY3AsIC4uLikga2VlcCB0aGUgdGVybWluYWw6IHRoZXkgcHJpbnQsIGV4aXQsIGFuZCBuZWVkIGl0cyBleGl0IGNvZGUuCiMKIyBNdXN0IGJlIHN0b3JlZCB3aXRoIExGIGxpbmUgZW5kaW5nczogYSBDUkxGIGNvcHkgZGllcyBvbiBpdHMgb3duIHNoZWJhbmcuCgpzZXQgLXUKCnNlbGY9JDAKY2FzZSAkc2VsZiBpbgogICovKikgOzsKICAqKSBzZWxmPSQoY29tbWFuZCAtdiAiJHNlbGYiIDI+L2Rldi9udWxsIHx8IHByaW50ZiAnJXMnICIkc2VsZiIpIDs7CmVzYWMKaWYgY29tbWFuZCAtdiByZWFscGF0aCA+L2Rldi9udWxsIDI+JjE7IHRoZW4KICBzZWxmPSQocmVhbHBhdGggIiRzZWxmIiAyPi9kZXYvbnVsbCB8fCBwcmludGYgJyVzJyAiJHNlbGYiKQpmaQpkaXI9JChkaXJuYW1lICIkc2VsZiIpCgojIGBhZG9tbmlhIGluc3RhbGwtY2xpYCBhbmQgYGFkb21uaWEgaW5zdGFsbC13c2wtY2xpYCB3cml0ZSB0aGUgcGF0aCBvZiBhZG9tbmlhLmV4ZSBoZXJlIChDOi8uLi4pLAojIGZvciBhIGNvcHkgb2YgdGhpcyBzY3JpcHQgdGhhdCBkb2VzIG5vdCBsaXZlIG5leHQgdG8gaXQuCmluc3RhbGxlZD0KCmFwcD0KaWYgWyAtbiAiJGluc3RhbGxlZCIgXTsgdGhlbgogIGlmIFsgLW4gIiR7V1NMX0RJU1RST19OQU1FOi19IiBdICYmIGNvbW1hbmQgLXYgd3NscGF0aCA+L2Rldi9udWxsIDI+JjE7IHRoZW4KICAgIGluc3RhbGxlZD0kKHdzbHBhdGggLXUgIiRpbnN0YWxsZWQiIDI+L2Rldi9udWxsIHx8IHByaW50ZiAnJXMnICIkaW5zdGFsbGVkIikKICBmaQogIGlmIFsgLWYgIiRpbnN0YWxsZWQiIF07IHRoZW4gYXBwPSRpbnN0YWxsZWQ7IGZpCmZpCmZvciBjYW5kaWRhdGUgaW4gXAogICIkZGlyLy4uL2Fkb21uaWEuZXhlIiBcCiAgIiRkaXIvYWRvbW5pYS5leGUiIFwKICAiJGRpci8uLi9hcHBzL2Fkb21uaWEvY3VycmVudC9hZG9tbmlhLmV4ZSIKZG8KICBpZiBbIC1uICIkYXBwIiBdOyB0aGVuIGJyZWFrOyBmaQogIGlmIFsgLWYgIiRjYW5kaWRhdGUiIF07IHRoZW4gYXBwPSRjYW5kaWRhdGU7IGZpCmRvbmUKaWYgWyAteiAiJGFwcCIgXSAmJiBjb21tYW5kIC12IGFkb21uaWEuZXhlID4vZGV2L251bGwgMj4mMTsgdGhlbgogIGFwcD1hZG9tbmlhLmV4ZQpmaQppZiBbIC16ICIkYXBwIiBdOyB0aGVuCiAgcHJpbnRmICclc1xuJyAiYWRvbW5pYTogY2Fubm90IGZpbmQgYWRvbW5pYS5leGUgZm9yICQwOyByZWluc3RhbGwgYWRPbW5pYSwgb3IgcnVuIGFkb21uaWEuZXhlIGluc3RhbGwtY2xpIGFnYWluIiA+JjIKICBleGl0IDEyNwpmaQoKaWYgWyAtbiAiJHtXU0xfRElTVFJPX05BTUU6LX0iIF0gJiYgY29tbWFuZCAtdiB3c2xwYXRoID4vZGV2L251bGwgMj4mMTsgdGhlbgogIGZpcnN0PTEKICBmb3IgYXJnIGluICIkQCI7IGRvCiAgICBjYXNlICRmaXJzdCRhcmcgaW4KICAgICAgIyBBIHN1YmNvbW1hbmQgc3RheXMgb25lIGV2ZW4gd2hlbiBhIGZvbGRlciBoZXJlIGhhcyB0aGUgc2FtZSBuYW1lLgogICAgICAxcnVufDFsaW50fDFvcGVuYXBpfDFzdHJlc3N8MW1jcHwxdmVyc2lvbnwxaGVscHwxaW5zdGFsbC1jbGl8MWluc3RhbGwtd3NsLWNsaSkgOzsKICAgICAgKikKICAgICAgICBpZiBbIC1lICIkYXJnIiBdOyB0aGVuCiAgICAgICAgICBhcmc9JCh3c2xwYXRoIC1tIC0tICIkYXJnIiAyPi9kZXYvbnVsbCB8fCBwcmludGYgJyVzJyAiJGFyZyIpCiAgICAgICAgZmkKICAgICAgICA7OwogICAgZXNhYwogICAgZmlyc3Q9CiAgICBzZXQgLS0gIiRAIiAiJGFyZyIKICAgIHNoaWZ0CiAgZG9uZQpmaQoKIyBIZWFkbGVzcyBzdWJjb21tYW5kcyBydW4gaW4gdGhpcyB0ZXJtaW5hbDogdGhleSBlbmQgb24gdGhlaXIgb3duLCBhbmQgdGhlCiMgc2hlbGwgbmVlZHMgdGhlaXIgb3V0cHV0IGFuZCBleGl0IGNvZGUuIFRoZSB3b3JkcyBtYXRjaCBjbWQvYWRvbW5pYSBhbmQKIyBpc0NMSUNvbW1hbmQgaW4gbWFpbi5nbywgc28gYGFkb21uaWEgPHdvcmQ+YCBiZWhhdmVzIHRoZSBzYW1lIGV2ZXJ5d2hlcmUuCmNhc2UgJHsxLX0gaW4KICBydW58bGludHxvcGVuYXBpfHN0cmVzc3xtY3B8dmVyc2lvbnwtLXZlcnNpb258LXZlcnNpb258LXZ8aGVscHwtLWhlbHB8LWhlbHB8LWh8aW5zdGFsbC1jbGl8aW5zdGFsbC13c2wtY2xpKQogICAgZXhlYyAiJGFwcCIgIiRAIgogICAgOzsKZXNhYwoKIyBEZXNrdG9wIGxhdW5jaCB1bmRlciBXU0w6IGhhbmQgdGhlIGFwcCB0byB0aGUgYmFja2dyb3VuZCBpbiBpdHMgb3duIHNlc3Npb24uCiMgV1NMIGtpbGxzIHRoZSBwcm9jZXNzZXMgb2YgYSBzZXNzaW9uIHRoYXQgZW5kcyByaWdodCBhZnRlciBsYXVuY2g7IHNldHNpZAojIGtlZXBzIHRoZSBhcHAgYWxpdmUgdGhlbiwgYW5kIHdoZW4gdGhlIHVzZXIgY2xvc2VzIHRoZSB0ZXJtaW5hbCBsYXRlci4KIyBXaXRob3V0IHNldHNpZCB0aGUgYmVzdCBlZmZvcnQgaXMgYSBwbGFpbiBiYWNrZ3JvdW5kIGpvYi4KaWYgWyAtbiAiJHtXU0xfRElTVFJPX05BTUU6LX0iIF07IHRoZW4KICBpZiBjb21tYW5kIC12IHNldHNpZCA+L2Rldi9udWxsIDI+JjE7IHRoZW4KICAgIHNldHNpZCAiJGFwcCIgIiRAIiA8L2Rldi9udWxsID4vZGV2L251bGwgMj4mMSAmCiAgZWxzZQogICAgIiRhcHAiICIkQCIgPC9kZXYvbnVsbCA+L2Rldi9udWxsIDI+JjEgJgogIGZpCiAgZXhpdCAwCmZpCgpleGVjICIkYXBwIiAiJEAi'))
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
