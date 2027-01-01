# Adds or removes one folder in the user Path (HKCU\Environment). Used by `adomnia install-cli` and the NSIS installer:
# NSIS strings stop at 1024 characters, so editing a longer Path there would destroy it.
# The raw value is read and written back, so entries such as %USERPROFILE%\bin stay unexpanded.
param(
    [Parameter(Mandatory)][ValidateSet('Add', 'Remove')][string]$Action,
    [Parameter(Mandatory)][string]$Dir,
    [string]$Key = 'Environment' # tests use their own key
)
$ErrorActionPreference = 'Stop'
$registry = [Microsoft.Win32.Registry]::CurrentUser.CreateSubKey($Key)
try {
    $current = [string]$registry.GetValue('Path', '', 'DoNotExpandEnvironmentNames')
    $entry = $Dir.TrimEnd('\')
    $present = @($current -split ';' | Where-Object { $_.TrimEnd('\') -ieq $entry }).Count -gt 0
    if ($present -eq ($Action -eq 'Add')) { return }
    if ($Action -eq 'Add') {
        $updated = if ($current) { $current.TrimEnd(';') + ';' + $entry } else { $entry }
    } else {
        $updated = @($current -split ';' | Where-Object { $_.TrimEnd('\') -ine $entry }) -join ';'
    }
    $registry.SetValue('Path', $updated, 'ExpandString')
    # Clearing an unused variable makes .NET tell the running programs: new terminals see the Path at once.
    if ($Key -eq 'Environment') { [Environment]::SetEnvironmentVariable('ADOMNIA_PATH_CHANGED', $null, 'User') }
}
finally { $registry.Close() }
