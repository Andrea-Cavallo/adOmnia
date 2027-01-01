// Package launchers embeds the adomnia command launchers, so a portable executable can install them
// itself (internal/clilauncher) with the same files the Windows installer ships.
package launchers

import _ "embed"

// Shell is the launcher for WSL and Git Bash.
//
//go:embed adomnia
var Shell string

// UserPath is the PowerShell script that adds or removes a folder in the user Path.
//
//go:embed user-path.ps1
var UserPath string
