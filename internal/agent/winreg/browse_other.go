//go:build !windows

package winreg

import (
	"fmt"
	"runtime"

	"github.com/ivan/rmm/pkg/protocol"
)

// BrowseKey is unsupported on non-Windows agents.
func BrowseKey(
	_, _ string,
	_ bool,
) (string, []protocol.RegistrySubkeyInfo, []protocol.RegistryValueInfo, error) {
	return "", nil, nil, fmt.Errorf("live Windows Registry browsing is not supported on %s", runtime.GOOS)
}

// ExecuteLiveOp is unsupported on non-Windows agents.
func ExecuteLiveOp(_ protocol.RegistryOperation) (string, error) {
	return "", fmt.Errorf("live Windows Registry editing is not supported on %s", runtime.GOOS)
}
