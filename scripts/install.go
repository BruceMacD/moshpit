// Package scripts embeds the release installer shipped with Moshpit.
package scripts

import (
	_ "embed"
	"os"
	"syscall"
)

//go:embed install.sh
var installer string

// Update replaces this process with the installer, passing the running
// executable so it can reject updates to a different installation.
func Update() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return syscall.Exec("/bin/sh", []string{"sh", "-c", installer, "install.sh", exe}, os.Environ())
}
