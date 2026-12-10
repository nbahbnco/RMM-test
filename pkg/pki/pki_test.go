package pki

import (
	"testing"
)

func TestBundleCSRAndScriptSigning(t *testing.T) {
	b, err := GenerateBundle([]string{"192.168.100.100", "rmm.local"})
	if err != nil {
		t.Fatalf("GenerateBundle: %v", err)
	}

	_, csrPEM, err := GenerateAgentKeyAndCSR("DESKTOP-TEST")
	if err != nil {
		t.Fatalf("GenerateAgentKeyAndCSR: %v", err)
	}
	certPEM, fp, err := b.SignAgentCSR(csrPEM, "agent-123", "org-456")
	if err != nil || len(certPEM) == 0 || fp == "" {
		t.Fatalf("SignAgentCSR failed: cert=%d fp=%s err=%v", len(certPEM), fp, err)
	}

	sig := SignScript(b.ScriptPrivKey, "pwsh", "Write-Host 'Hello'\r\n")
	// Verify CRLF vs LF normalization still validates cleanly.
	if err := VerifyScript(b.ScriptPubKeyHex, "pwsh", "Write-Host 'Hello'\n", sig); err != nil {
		t.Fatalf("VerifyScript valid failed: %v", err)
	}
	// Verify tampered body is rejected.
	if err := VerifyScript(b.ScriptPubKeyHex, "pwsh", "Write-Host 'Tampered'\n", sig); err == nil {
		t.Fatalf("expected tampered script to fail verification")
	}
	// Verify shell substitution is rejected.
	if err := VerifyScript(b.ScriptPubKeyHex, "cmd", "Write-Host 'Hello'\n", sig); err == nil {
		t.Fatalf("expected shell mismatch to fail verification")
	}
}
