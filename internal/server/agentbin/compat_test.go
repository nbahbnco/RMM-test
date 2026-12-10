package agentbin

import (
	"strings"
	"testing"
)

func TestCheckCompatibilityAgainst(t *testing.T) {
	cases := []struct {
		name      string
		agentVer  string
		serverVer string
		want      CompatStatus
		allowed   bool
	}{
		{"exact match", "0.4.1", "0.4.1", CompatMatch, true},
		{"exact match with v prefix", "v0.4.1", "0.4.1", CompatMatch, true},
		{"older patch allowed for upgrade", "0.4.0", "0.4.1", CompatOutdated, true},
		{"older minor allowed for upgrade", "0.3.9", "0.4.1", CompatOutdated, true},
		{"newer patch rejected", "0.4.2", "0.4.1", CompatNewerUnsupported, false},
		{"newer minor rejected", "0.5.0", "0.4.1", CompatNewerUnsupported, false},
		{"newer major rejected", "1.0.0", "0.4.1", CompatNewerUnsupported, false},
		{"empty version allowed as unknown", "", "0.4.1", CompatUnknown, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := CheckCompatibilityAgainst(tc.agentVer, tc.serverVer)
			if got != tc.want {
				t.Fatalf("CheckCompatibilityAgainst(%q, %q) = %q, want %q", tc.agentVer, tc.serverVer, got, tc.want)
			}
			allowed, reason := IsAgentVersionAllowedAgainst(tc.agentVer, tc.serverVer)
			if allowed != tc.allowed {
				t.Fatalf("IsAgentVersionAllowedAgainst(%q, %q) = %v (reason=%q), want %v", tc.agentVer, tc.serverVer, allowed, reason, tc.allowed)
			}
			if !allowed && !strings.Contains(reason, tc.serverVer) {
				t.Fatalf("expected rejection reason to mention server version %q, got %q", tc.serverVer, reason)
			}
		})
	}
}
