//go:build !windows

package updater

import "fmt"

func triggerPlatformSwap(_, _, _, _, _ string, _ func(string)) error {
	return fmt.Errorf("A/B agent self-update is currently implemented for Windows endpoints")
}

func ApplyUpdate(_, _, _, _, _, _ string) error {
	return fmt.Errorf("apply-update is Windows-only")
}

func EnsureWatchdog(_, _ string) error {
	return nil
}

func RunWatchdogCheck(_, _ string) error {
	return nil
}
