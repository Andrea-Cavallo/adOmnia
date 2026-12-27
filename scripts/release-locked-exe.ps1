<#
.SYNOPSIS
    Lets `go build` replace an executable that is still running.
.DESCRIPTION
    Windows cannot overwrite a running .exe but can rename it. `go build` does that once, to
    <name>.exe~, and fails when that backup is running too: normal when several MCP clients keep
    `adomnia.exe mcp` open across builds. Move the busy backup to a unique name; copies left by
    previous builds are deleted as soon as nothing uses them.
#>
param([Parameter(Mandatory)][string]$Path)

$ErrorActionPreference = "Stop"
$backup = "$Path~"

Get-ChildItem -Path "$Path.inuse-*" -File -ErrorAction SilentlyContinue |
    Remove-Item -Force -ErrorAction SilentlyContinue # still running: retried by the next build

if (Test-Path -LiteralPath $backup) {
    try {
        Remove-Item -LiteralPath $backup -Force
    } catch {
        Move-Item -LiteralPath $backup -Destination "$Path.inuse-$([guid]::NewGuid().ToString('N'))"
    }
}
exit 0
