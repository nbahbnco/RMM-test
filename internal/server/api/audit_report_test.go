package api

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/ivan/rmm/internal/server/db"
)

func TestClassifyISO27001(t *testing.T) {
	cases := []struct {
		action string
		lang   string
		ctrl   string
		impact string
	}{
		{"auth.user.create", "en", "A.5.16 / A.5.18", "medium"},
		{"auth.user.delete", "es", "A.5.16 / A.5.18", "high"},
		{"auth.local_login_failed", "en", "A.5.15 / A.8.5", "high"},
		{"script_approval.approved", "en", "A.5.3 / A.8.2", "medium"},
		{"audit.report.export", "es", "A.8.15 / A.8.16", "low"},
		{"baseline.deploy", "en", "A.8.8 / A.8.9", "medium"},
		{"software.deploy", "en", "A.8.19 / A.8.32", "low"},
	}
	for _, tc := range cases {
		got := classifyISO27001(tc.action, tc.lang)
		if got.ControlID != tc.ctrl || got.Impact != tc.impact {
			t.Errorf("classifyISO27001(%q, %q) = (%q, %q), want (%q, %q)",
				tc.action, tc.lang, got.ControlID, got.Impact, tc.ctrl, tc.impact)
		}
		if got.ControlTitle == "" {
			t.Errorf("empty ControlTitle for %q", tc.action)
		}
	}
}

func TestCleanAuditDetailsJSON(t *testing.T) {
	e := db.AuditLogEntry{
		TargetType: "agent",
		TargetID:   "agent-123",
		Details: json.RawMessage(`{
			"org_id": "org-1",
			"standard": "ISO/IEC 27001:2022",
			"agent_id": "agent-123",
			"note": "",
			"uuid": "   ",
			"conn_id": null,
			"empty_arr": [],
			"empty_obj": {"nested_empty": ""},
			"truncated": false,
			"already_installed": false,
			"is_file": false,
			"enabled": false,
			"exit_code": 0,
			"action": "close",
			"nested": {"keep": "yes", "drop": ""}
		}`),
	}
	got := cleanAuditDetailsJSON(e)
	want := `{"action":"close","enabled":false,"exit_code":0,"nested":{"keep":"yes"}}`
	if got != want {
		t.Fatalf("cleanAuditDetailsJSON mismatch:\n got: %s\nwant: %s", got, want)
	}

	emptyEntry := db.AuditLogEntry{Details: json.RawMessage(`{"note":"","empty":null,"arr":[],"obj":{}}`)}
	if gotEmpty := cleanAuditDetailsJSON(emptyEntry); gotEmpty != "" {
		t.Fatalf("expected empty string when all fields pruned, got %q", gotEmpty)
	}
}

func TestSanitizeCSVCell(t *testing.T) {
	if got := sanitizeCSVCell("=SUM(A1:A2)"); got != "'=SUM(A1:A2)" {
		t.Fatalf("expected formula prefix neutralization, got %q", got)
	}
	if got := sanitizeCSVCell("normal text"); got != "normal text" {
		t.Fatalf("expected unchanged text, got %q", got)
	}
}

func TestParseAuditTimeParam(t *testing.T) {
	from, err := parseAuditTimeParam("2026-12-01", false)
	if err != nil || from == nil || from.Format(time.RFC3339) != "2026-12-01T00:00:00Z" {
		t.Fatalf("unexpected from: %v err=%v", from, err)
	}
	to, err := parseAuditTimeParam("2026-12-01", true)
	if err != nil || to == nil || to.Hour() != 23 || to.Minute() != 59 || to.Second() != 59 {
		t.Fatalf("unexpected to: %v err=%v", to, err)
	}
	if _, err := parseAuditTimeParam("not-a-date", false); err == nil {
		t.Fatal("expected error for invalid date")
	}
}

func sampleAuditContext(n int, lang string) auditReportContext {
	now := time.Date(2026, 12, 19, 1, 30, 0, 0, time.UTC)
	entries := make([]db.AuditLogEntry, 0, n)
	for i := range n {
		entries = append(entries, db.AuditLogEntry{
			ID:         fmt.Sprintf("ev-%04d", i+1),
			OrgID:      "org-1",
			OrgName:    "Organización Prueba",
			Actor:      "admin@empresa.es",
			Action:     []string{"auth.user.create", "audit.report.export", "auth.local_login_failed", "software.deploy"}[i%4],
			TargetType: "user",
			TargetID:   fmt.Sprintf("usr-%04d", i+1),
			Details:    json.RawMessage(`{"note":"Revisión ISO 27001 — acción auditada","empty":"","org_id":"org-1"}`),
			CreatedAt:  now.Add(time.Duration(i) * time.Minute),
		})
	}
	last := now.Add(-time.Hour)
	u := db.User{
		ID:          "u-1",
		Email:       "admin@empresa.es",
		DisplayName: "Iván Administrador",
		Role:        "admin",
		AuthSource:  "local",
		Enabled:     true,
		LastLoginAt: &last,
	}
	return auditReportContext{
		ReportID:      "rpt-test-0001",
		Standard:      iso27001Standard,
		Lang:          lang,
		GeneratedAt:   now,
		GeneratedBy:   "admin@empresa.es",
		OrgScopeLabel: "Organización Prueba (org-1)",
		AuditedUser:   &u,
		Entries:       entries,
		TotalMatching: n,
		PayloadSHA256: computePayloadSHA256(entries),
		IncludeUsers:  true,
		Users:         []db.User{u},
	}
}

func TestRenderAuditCSV(t *testing.T) {
	rc := sampleAuditContext(3, "es")
	raw, err := renderAuditCSV(rc)
	if err != nil {
		t.Fatalf("renderAuditCSV: %v", err)
	}
	if !bytes.HasPrefix(raw, []byte{0xEF, 0xBB, 0xBF}) {
		t.Fatal("missing UTF-8 BOM")
	}
	rows, err := csv.NewReader(bytes.NewReader(raw[3:])).ReadAll()
	if err != nil {
		t.Fatalf("csv parse failed: %v", err)
	}
	if len(rows) != 4 {
		t.Fatalf("expected 1 header + 3 rows, got %d", len(rows))
	}
	if rows[0][0] != "report_id" || rows[0][2] != "iso_control" || rows[0][4] != "impact" || rows[0][15] != "report_payload_sha256" {
		t.Fatalf("unexpected CSV headers: %v", rows[0])
	}
	if strings.Contains(rows[1][13], `"empty"`) || strings.Contains(rows[1][13], `"org_id"`) {
		t.Fatalf("superfluous/empty fields leaked into CSV JSON: %s", rows[1][13])
	}
	if rows[1][15] != rc.PayloadSHA256 {
		t.Fatalf("payload hash mismatch: %q != %q", rows[1][15], rc.PayloadSHA256)
	}
}

func TestRenderAuditPDFMultiPage(t *testing.T) {
	rc := sampleAuditContext(120, "es")
	pdf := renderAuditPDF(rc)
	if !bytes.HasPrefix(pdf, []byte("%PDF-1.4\n")) {
		t.Fatal("missing PDF-1.4 header")
	}
	if !bytes.Contains(pdf, []byte("%%EOF")) {
		t.Fatal("missing EOF trailer")
	}
	if !bytes.Contains(pdf, []byte(rc.PayloadSHA256)) {
		t.Fatal("missing payload SHA-256 in PDF")
	}
	if !bytes.Contains(pdf, []byte("Impacto alto")) || !bytes.Contains(pdf, []byte("Imp.")) {
		t.Fatal("expected ISO 27001 Impact terminology in PDF")
	}
	if bytes.Contains(pdf, []byte("Severidad")) || bytes.Contains(pdf, []byte("Sev.")) {
		t.Fatal("unexpected Severity terminology left in PDF")
	}
	if !bytes.Contains(pdf, []byte("Usuario auditado")) {
		t.Fatal("expected Audited User metadata row in PDF")
	}
	if !bytes.Contains(pdf, []byte("A.5.18")) {
		t.Fatal("missing A.5.18 User Access Rights Inventory section")
	}
	if !strings.Contains(string(pdf), "de 3") && !strings.Contains(string(pdf), "de 4") && !strings.Contains(string(pdf), "de 5") {
		t.Fatalf("expected multi-page Spanish footer ('Página X de Y'), size=%d", len(pdf))
	}
}
