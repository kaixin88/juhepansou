//go:build !windows

package updater

import "os/exec"

func startDetached(cmd *exec.Cmd) error {
	return cmd.Start()
}