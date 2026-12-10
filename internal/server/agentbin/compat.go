package agentbin

import (
	"fmt"
	"strings"

	"github.com/ivan/rmm/pkg/versionutil"
)

// CompatStatus describes whether a connecting agent's version is compatible with the server.
type CompatStatus string

const (
	// CompatMatch means the agent version matches the server's bundled version.
	CompatMatch CompatStatus = "compatible"
	// CompatOutdated means the agent is older than the server; allowed to connect so it can be updated.
	CompatOutdated CompatStatus = "outdated"
	// CompatNewerUnsupported means the agent is newer than the server and is gated/rejected.
	CompatNewerUnsupported CompatStatus = "unsupported_newer"
	// CompatUnknown means the agent did not report a version string.
	CompatUnknown CompatStatus = "unknown"
)

// CheckCompatibility evaluates an agent's reported version against this server's bundled Version.
func CheckCompatibility(agentVersion string) CompatStatus {
	return CheckCompatibilityAgainst(agentVersion, Version)
}

// CheckCompatibilityAgainst evaluates an agent version against an explicit server version.
// Agents matching or older than the server are allowed (older agents can be upgraded to the
// bundled version). Agents strictly newer than the server are rejected because older servers
// do not guarantee compatibility with newer agent protocols.
func CheckCompatibilityAgainst(agentVersion, serverVersion string) CompatStatus {
	av := strings.TrimSpace(agentVersion)
	sv := strings.TrimSpace(serverVersion)
	if av == "" {
		return CompatUnknown
	}
	if sv == "" {
		return CompatMatch
	}
	cmp := versionutil.Compare(av, sv)
	switch {
	case cmp == 0:
		return CompatMatch
	case cmp < 0:
		return CompatOutdated
	default:
		return CompatNewerUnsupported
	}
}

// IsAgentVersionAllowed returns true if the agent is permitted to enroll or connect to this server.
// When false, reason contains a concise explanation suitable for HTTP/WebSocket error responses.
func IsAgentVersionAllowed(agentVersion string) (bool, string) {
	return IsAgentVersionAllowedAgainst(agentVersion, Version)
}

// IsAgentVersionAllowedAgainst is the testable core of IsAgentVersionAllowed.
func IsAgentVersionAllowedAgainst(agentVersion, serverVersion string) (bool, string) {
	if CheckCompatibilityAgainst(agentVersion, serverVersion) == CompatNewerUnsupported {
		return false, fmt.Sprintf(
			"agent version v%s is newer than server version v%s; upgrade the server or install the server's bundled v%s agent",
			strings.TrimPrefix(strings.TrimSpace(agentVersion), "v"),
			strings.TrimPrefix(strings.TrimSpace(serverVersion), "v"),
			strings.TrimPrefix(strings.TrimSpace(serverVersion), "v"),
		)
	}
	return true, ""
}
