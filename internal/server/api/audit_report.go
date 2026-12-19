package api

import (
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/ivan/rmm/internal/server/db"
)

const (
	iso27001Standard   = "ISO/IEC 27001:2022"
	auditExportMaxRows = 10000
)

type iso27001Meta struct {
	ControlID    string
	ControlTitle string
	Impact       string // high | medium | low | info
}

func classifyISO27001(action, lang string) iso27001Meta {
	a := strings.ToLower(strings.TrimSpace(action))
	es := strings.EqualFold(lang, "es")
	pick := func(enText, esText string) string {
		if es {
			return esText
		}
		return enText
	}

	ctrl := "A.8.15"
	title := pick("Logging", "Registro de eventos")
	impact := "info"

	switch {
	case strings.Contains(a, "login_failed") || strings.Contains(a, "auth.oidc.failed"):
		ctrl = "A.5.15 / A.8.5"
		title = pick("Access control & secure authentication", "Control de acceso y autenticación segura")
		impact = "high"
	case strings.HasPrefix(a, "auth.user."):
		ctrl = "A.5.16 / A.5.18"
		title = pick("Identity management & access rights", "Gestión de identidades y derechos de acceso")
		if strings.Contains(a, "delete") {
			impact = "high"
		} else {
			impact = "medium"
		}
	case strings.HasPrefix(a, "auth.oidc_provider.") || strings.HasPrefix(a, "auth.settings."):
		ctrl = "A.5.15 / A.8.9"
		title = pick("Access control & configuration management", "Control de acceso y gestión de configuración")
		impact = "high"
	case strings.HasPrefix(a, "auth."):
		ctrl = "A.5.15 / A.8.5"
		title = pick("Access control & secure authentication", "Control de acceso y autenticación segura")
		impact = "info"
	case strings.HasPrefix(a, "script_approval."):
		ctrl = "A.5.3 / A.8.2"
		title = pick("Segregation of duties & privileged access", "Segregación de funciones y acceso privilegiado")
		if strings.Contains(a, "approved") || strings.Contains(a, "rejected") {
			impact = "medium"
		}
	case strings.HasPrefix(a, "jit_ad.") || strings.HasPrefix(a, "local_laps.") || strings.HasPrefix(a, "local_user.") || strings.HasPrefix(a, "ad."):
		ctrl = "A.8.2 / A.5.18"
		title = pick("Privileged access rights & identity review", "Derechos de acceso privilegiado y revisión")
		if strings.Contains(a, "reveal") || strings.Contains(a, "delete") || strings.Contains(a, "revoke") || strings.Contains(a, "burn") {
			impact = "high"
		} else {
			impact = "medium"
		}
	case strings.HasPrefix(a, "audit."):
		ctrl = "A.8.15 / A.8.16"
		title = pick("Logging & monitoring activities", "Registro y actividades de monitorización")
		impact = "low"
	case strings.HasPrefix(a, "software.") || strings.HasPrefix(a, "package.") || strings.HasPrefix(a, "template.") || strings.HasPrefix(a, "deployment."):
		ctrl = "A.8.19 / A.8.32"
		title = pick("Software installation & change management", "Instalación de software y gestión de cambios")
		impact = "low"
	case strings.HasPrefix(a, "baseline.") || strings.HasPrefix(a, "registry.") || strings.HasPrefix(a, "admx.") || strings.HasPrefix(a, "update.") || strings.HasPrefix(a, "windows_update."):
		ctrl = "A.8.8 / A.8.9"
		title = pick("Vulnerability & configuration management", "Gestión de vulnerabilidades y configuración")
		impact = "medium"
	case strings.HasPrefix(a, "script.") || strings.HasPrefix(a, "job."):
		ctrl = "A.8.9 / A.8.15"
		title = pick("Configuration management & logging", "Gestión de configuración y registro")
		impact = "low"
	case strings.HasPrefix(a, "token.") || strings.HasPrefix(a, "org.") || strings.HasPrefix(a, "group."):
		ctrl = "A.5.15 / A.5.16"
		title = pick("Access control & tenancy management", "Control de acceso y gestión de organizaciones")
		if strings.Contains(a, "revoke") || strings.Contains(a, "delete") {
			impact = "medium"
		} else {
			impact = "low"
		}
	case strings.HasPrefix(a, "branding.") || strings.HasPrefix(a, "ui."):
		ctrl = "A.8.9"
		title = pick("Configuration management", "Gestión de configuración")
		impact = "info"
	}

	if strings.Contains(a, "delete") || strings.Contains(a, "revoke") || strings.Contains(a, "reveal") {
		if impact == "info" || impact == "low" {
			impact = "medium"
		}
	}

	return iso27001Meta{ControlID: ctrl, ControlTitle: title, Impact: impact}
}

func parseAuditTimeParam(raw string, endOfDay bool) (*time.Time, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, nil
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		u := t.UTC()
		return &u, nil
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		u := t.UTC()
		return &u, nil
	}
	if t, err := time.Parse("2006-01-02", s); err == nil {
		u := t.UTC()
		if endOfDay {
			u = u.Add(24*time.Hour - time.Nanosecond)
		}
		return &u, nil
	}
	return nil, fmt.Errorf("invalid timestamp %q (expected YYYY-MM-DD or RFC3339)", s)
}

func parseAuditFilterFromReq(r *http.Request) (db.AuditLogFilter, error) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	from, err := parseAuditTimeParam(q.Get("from"), false)
	if err != nil {
		return db.AuditLogFilter{}, err
	}
	to, err := parseAuditTimeParam(q.Get("to"), true)
	if err != nil {
		return db.AuditLogFilter{}, err
	}
	return db.AuditLogFilter{
		OrgID:      strings.TrimSpace(q.Get("org_id")),
		Actor:      strings.TrimSpace(q.Get("actor")),
		Action:     strings.TrimSpace(q.Get("action")),
		TargetType: strings.TrimSpace(q.Get("target_type")),
		Query:      strings.TrimSpace(q.Get("q")),
		From:       from,
		To:         to,
		Limit:      limit,
	}, nil
}

func (s *Server) parseAuditFilterWithUser(r *http.Request) (db.AuditLogFilter, *db.User, error) {
	filter, err := parseAuditFilterFromReq(r)
	if err != nil {
		return db.AuditLogFilter{}, nil, err
	}
	userID := strings.TrimSpace(r.URL.Query().Get("user_id"))
	if userID == "" {
		return filter, nil, nil
	}
	u, err := s.store.GetUser(r.Context(), userID)
	if err != nil || u == nil {
		return db.AuditLogFilter{}, nil, fmt.Errorf("selected user %q not found", userID)
	}
	filter.SubjectUserID = u.ID
	filter.SubjectEmail = u.Email
	return filter, u, nil
}

// superfluousAuditKeys are redundant with dedicated columns/headers or always noisy in exported evidence.
var superfluousAuditKeys = map[string]struct{}{
	"org_id":   {},
	"standard": {},
}

// falseDefaultAuditKeys are omitted when false to keep exported JSON concise.
var falseDefaultAuditKeys = map[string]struct{}{
	"truncated":         {},
	"is_file":           {},
	"already_installed": {},
	"reboot_required":   {},
	"scrub_triggered":   {},
}

func pruneAuditValue(v any, targetType, targetID string, isRoot bool) (any, bool) {
	switch x := v.(type) {
	case nil:
		return nil, false
	case string:
		if strings.TrimSpace(x) == "" {
			return nil, false
		}
		return x, true
	case []any:
		out := make([]any, 0, len(x))
		for _, item := range x {
			if cleaned, ok := pruneAuditValue(item, "", "", false); ok {
				out = append(out, cleaned)
			}
		}
		if len(out) == 0 {
			return nil, false
		}
		return out, true
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			if isRoot {
				if _, drop := superfluousAuditKeys[k]; drop {
					continue
				}
				if k == "agent_id" && strings.EqualFold(targetType, "agent") {
					if sv, ok := val.(string); ok && sv == targetID {
						continue
					}
				}
				if k == "id" {
					if sv, ok := val.(string); ok && sv == targetID {
						continue
					}
				}
				if bv, ok := val.(bool); ok && !bv {
					if _, drop := falseDefaultAuditKeys[k]; drop {
						continue
					}
				}
			}
			if cleaned, ok := pruneAuditValue(val, "", "", false); ok {
				out[k] = cleaned
			}
		}
		if len(out) == 0 {
			return nil, false
		}
		return out, true
	default:
		return v, true
	}
}

// cleanAuditDetailsJSON removes empty (null, "", [], {}) and superfluous/redundant fields deterministically.
func cleanAuditDetailsJSON(e db.AuditLogEntry) string {
	trimmed := bytes.TrimSpace(e.Details)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) || bytes.Equal(trimmed, []byte("{}")) {
		return ""
	}
	var parsed any
	if err := json.Unmarshal(trimmed, &parsed); err != nil {
		return string(trimmed)
	}
	cleaned, ok := pruneAuditValue(parsed, e.TargetType, e.TargetID, true)
	if !ok {
		return ""
	}
	// encoding/json marshals map keys in deterministic alphabetical order.
	b, err := json.Marshal(cleaned)
	if err != nil {
		return string(trimmed)
	}
	return string(b)
}

func hashAuditEntry(e db.AuditLogEntry) string {
	h := sha256.New()
	_, _ = fmt.Fprintf(h, "%s|%s|%s|%s|%s|%s|%s|%s",
		e.ID,
		e.CreatedAt.UTC().Format(time.RFC3339Nano),
		e.OrgID,
		e.Actor,
		e.Action,
		e.TargetType,
		e.TargetID,
		cleanAuditDetailsJSON(e),
	)
	return hex.EncodeToString(h.Sum(nil))
}

func computePayloadSHA256(entries []db.AuditLogEntry) string {
	h := sha256.New()
	for _, e := range entries {
		h.Write([]byte(hashAuditEntry(e)))
		h.Write([]byte{'\n'})
	}
	return hex.EncodeToString(h.Sum(nil))
}

// sanitizeCSVCell guards against spreadsheet formula injection (CWE-1236).
func sanitizeCSVCell(s string) string {
	if s == "" {
		return s
	}
	switch s[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + s
	}
	return s
}

type auditReportContext struct {
	ReportID      string
	Standard      string
	Lang          string
	GeneratedAt   time.Time
	GeneratedBy   string
	OrgScopeLabel string
	AuditedUser   *db.User
	Filter        db.AuditLogFilter
	Entries       []db.AuditLogEntry
	TotalMatching int
	Truncated     bool
	PayloadSHA256 string
	Users         []db.User
	IncludeUsers  bool
}

func renderAuditCSV(rc auditReportContext) ([]byte, error) {
	var buf bytes.Buffer
	// UTF-8 BOM so Microsoft Excel opens Spanish accents cleanly.
	buf.Write([]byte{0xEF, 0xBB, 0xBF})
	w := csv.NewWriter(&buf)

	headers := []string{
		"report_id",
		"standard",
		"iso_control",
		"iso_control_title",
		"impact",
		"event_id",
		"timestamp_utc",
		"org_id",
		"org_name",
		"actor",
		"action",
		"target_type",
		"target_id",
		"details_json",
		"event_sha256",
		"report_payload_sha256",
	}
	if err := w.Write(headers); err != nil {
		return nil, err
	}

	for _, e := range rc.Entries {
		meta := classifyISO27001(e.Action, rc.Lang)
		evHash := hashAuditEntry(e)
		row := []string{
			rc.ReportID,
			rc.Standard,
			meta.ControlID,
			sanitizeCSVCell(meta.ControlTitle),
			meta.Impact,
			e.ID,
			e.CreatedAt.UTC().Format(time.RFC3339),
			e.OrgID,
			sanitizeCSVCell(e.OrgName),
			sanitizeCSVCell(e.Actor),
			sanitizeCSVCell(e.Action),
			sanitizeCSVCell(e.TargetType),
			sanitizeCSVCell(e.TargetID),
			sanitizeCSVCell(cleanAuditDetailsJSON(e)),
			evHash,
			rc.PayloadSHA256,
		}
		if err := w.Write(row); err != nil {
			return nil, err
		}
	}

	w.Flush()
	if err := w.Error(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// GET /api/v1/audit-logs/export?format=csv|pdf|xlsx|ods&user_id=&from=&to=&org_id=&actor=&action=&target_type=&q=&lang=en|es&include_users=true
func (s *Server) handleExportAuditLogs(w http.ResponseWriter, r *http.Request) {
	// ISO 27001 A.8.15 (Protection of log information): restrict full report export to admins when auth session is present.
	if sess := sessionFromCtx(r.Context()); sess != nil && sess.Role != "admin" {
		writeErr(w, http.StatusForbidden, "admin role required to export ISO 27001 audit reports")
		return
	}

	q := r.URL.Query()
	format := strings.ToLower(strings.TrimSpace(q.Get("format")))
	if format == "" {
		format = "csv"
	}
	if format != "csv" && format != "pdf" && format != "xlsx" && format != "ods" {
		writeErr(w, http.StatusBadRequest, "format must be 'csv', 'pdf', 'xlsx', or 'ods'")
		return
	}

	lang := strings.ToLower(strings.TrimSpace(q.Get("lang")))
	if lang != "es" {
		lang = "en"
	}

	includeUsers := true
	if rawInc := strings.TrimSpace(q.Get("include_users")); rawInc != "" {
		includeUsers = !strings.EqualFold(rawInc, "false") && rawInc != "0"
	}

	filter, auditedUser, err := s.parseAuditFilterWithUser(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	filter.Limit = auditExportMaxRows
	filter.Ascending = true // Chronological order for ISO 27001 forensic audit trails.

	ctx := r.Context()
	totalMatching, err := s.store.CountAuditLogs(ctx, filter)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	entries, err := s.store.ListAuditLogsForExport(ctx, filter)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	orgLabel := "All Organizations"
	if lang == "es" {
		orgLabel = "Todas las organizaciones"
	}
	if filter.OrgID != "" {
		if org, oErr := s.store.GetOrganization(ctx, filter.OrgID); oErr == nil && org != nil {
			orgLabel = fmt.Sprintf("%s (%s)", org.Name, org.ID[:8])
		} else {
			orgLabel = filter.OrgID
		}
	}

	var users []db.User
	if format != "csv" && includeUsers {
		if auditedUser != nil {
			// Data minimization: when auditing a single user, scope A.5.18 table to that account.
			users = []db.User{*auditedUser}
		} else if us, uErr := s.store.ListUsers(ctx); uErr == nil {
			users = us
		}
	}

	now := time.Now().UTC()
	reportID := uuid.NewString()
	actor := s.actorFromReq(r)
	payloadHash := computePayloadSHA256(entries)

	rc := auditReportContext{
		ReportID:      reportID,
		Standard:      iso27001Standard,
		Lang:          lang,
		GeneratedAt:   now,
		GeneratedBy:   actor,
		OrgScopeLabel: orgLabel,
		AuditedUser:   auditedUser,
		Filter:        filter,
		Entries:       entries,
		TotalMatching: totalMatching,
		Truncated:     totalMatching > len(entries),
		PayloadSHA256: payloadHash,
		Users:         users,
		IncludeUsers:  includeUsers,
	}

	var payload []byte
	var contentType string
	ext := format
	switch format {
	case "csv":
		payload, err = renderAuditCSV(rc)
		contentType = "text/csv; charset=utf-8"
	case "xlsx":
		payload, err = renderAuditXLSX(rc)
		contentType = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	case "ods":
		payload, err = renderAuditODS(rc)
		contentType = "application/vnd.oasis.opendocument.spreadsheet"
	default:
		payload = renderAuditPDF(rc)
		contentType = "application/pdf"
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "failed to render audit report: "+err.Error())
		return
	}

	// Record the export itself for ISO 27001 A.8.15 accountability; omit empty/superfluous keys.
	auditOrgID := s.defaultOrg
	if filter.OrgID != "" {
		auditOrgID = filter.OrgID
	}
	exportMeta := map[string]any{
		"format":         format,
		"lang":           lang,
		"record_count":   len(entries),
		"total_matching": totalMatching,
		"payload_sha256": payloadHash,
	}
	if rc.Truncated {
		exportMeta["truncated"] = true
	}
	if includeUsers && format != "csv" {
		exportMeta["include_users"] = true
	}
	if auditedUser != nil {
		exportMeta["audited_user_id"] = auditedUser.ID
		exportMeta["audited_user_email"] = auditedUser.Email
	}
	if filter.Actor != "" {
		exportMeta["actor_filter"] = filter.Actor
	}
	if filter.Action != "" {
		exportMeta["action_filter"] = filter.Action
	}
	if filter.TargetType != "" {
		exportMeta["target_type"] = filter.TargetType
	}
	if filter.Query != "" {
		exportMeta["query"] = filter.Query
	}
	if fromStr := formatOptTime(filter.From); fromStr != "" {
		exportMeta["from"] = fromStr
	}
	if toStr := formatOptTime(filter.To); toStr != "" {
		exportMeta["to"] = toStr
	}
	s.store.WriteAudit(ctx, auditOrgID, actor, "audit.report.export", "audit_report", reportID, exportMeta)

	fileName := fmt.Sprintf("rmm-iso27001-audit-%s.%s", now.Format("20060102-150405Z"), ext)
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, fileName))
	w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Report-ID", reportID)
	w.Header().Set("X-Audit-Standard", iso27001Standard)
	w.Header().Set("X-Audit-Payload-SHA256", payloadHash)
	w.Header().Set("X-Audit-Record-Count", strconv.Itoa(len(entries)))
	w.Header().Set("X-Audit-Total-Count", strconv.Itoa(totalMatching))
	w.Header().Set("Access-Control-Expose-Headers", "Content-Disposition, X-Report-ID, X-Audit-Standard, X-Audit-Payload-SHA256, X-Audit-Record-Count, X-Audit-Total-Count")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(payload)
}

func formatOptTime(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

// --- Zero-dependency A4 Landscape PDF 1.4 Generator (ISO/IEC 27001:2022) ---

const (
	pdfPageW = 841.89 // A4 landscape width (pt)
	pdfPageH = 595.28 // A4 landscape height (pt)
	pdfMargL = 28.0
	pdfMargR = 28.0
	pdfMargT = 46.0
	pdfMargB = 34.0
)

type pdfDoc struct {
	pages    []*bytes.Buffer
	cur      *bytes.Buffer
	y        float64
	rc       auditReportContext
	onHeader func()
}

func newPDFDoc(rc auditReportContext) *pdfDoc {
	return &pdfDoc{rc: rc}
}

func (d *pdfDoc) newPage() {
	b := &bytes.Buffer{}
	d.pages = append(d.pages, b)
	d.cur = b
	d.y = pdfPageH - pdfMargT
	if d.onHeader != nil {
		d.onHeader()
	}
}

func (d *pdfDoc) ensureSpace(h float64) {
	if d.cur == nil || d.y-h < pdfMargB {
		d.newPage()
	}
}

// pdfEscape converts UTF-8 to WinAnsi bytes (handles Spanish accents cleanly) and escapes PDF string literals.
func pdfEscape(s string) string {
	var out strings.Builder
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		i += size
		if r == '\r' || r == '\n' || r == '\t' {
			r = ' '
		}
		var b byte
		switch {
		case r >= 0x20 && r <= 0x7E:
			b = byte(r)
		case r >= 0xA0 && r <= 0xFF:
			b = byte(r)
		case r == '\u2013' || r == '\u2014':
			b = '-'
		case r == '\u2018' || r == '\u2019':
			b = '\''
		case r == '\u201C' || r == '\u201D':
			b = '"'
		case r == '\u2022':
			b = 0x95
		case r == '\u2026':
			b = 0x85
		case r == '\u2192':
			b = '>'
		default:
			b = '?'
		}
		switch b {
		case '\\', '(', ')':
			out.WriteByte('\\')
			out.WriteByte(b)
		default:
			if b >= 0x80 {
				fmt.Fprintf(&out, "\\%03o", b)
			} else {
				out.WriteByte(b)
			}
		}
	}
	return out.String()
}

func (d *pdfDoc) setFillRGB(r, g, b float64) {
	fmt.Fprintf(d.cur, "%.3f %.3f %.3f rg\n", r, g, b)
}

func (d *pdfDoc) setStrokeRGB(r, g, b float64) {
	fmt.Fprintf(d.cur, "%.3f %.3f %.3f RG\n", r, g, b)
}

func (d *pdfDoc) rectFill(x, y, w, h float64, r, g, b float64) {
	d.setFillRGB(r, g, b)
	fmt.Fprintf(d.cur, "%.2f %.2f %.2f %.2f re f\n", x, y, w, h)
}

func (d *pdfDoc) rectStroke(x, y, w, h float64, r, g, b, lw float64) {
	d.setStrokeRGB(r, g, b)
	fmt.Fprintf(d.cur, "%.2f w %.2f %.2f %.2f %.2f re S\n", lw, x, y, w, h)
}

func (d *pdfDoc) line(x1, y1, x2, y2, r, g, b, lw float64) {
	d.setStrokeRGB(r, g, b)
	fmt.Fprintf(d.cur, "%.2f w %.2f %.2f m %.2f %.2f l S\n", lw, x1, y1, x2, y2)
}

// fontRef: F1=Helvetica, F2=Helvetica-Bold, F3=Courier
func (d *pdfDoc) text(fontRef string, size, x, y float64, r, g, b float64, s string) {
	d.setFillRGB(r, g, b)
	fmt.Fprintf(d.cur, "BT /%s %.2f Tf %.2f %.2f Td (%s) Tj ET\n", fontRef, size, x, y, pdfEscape(s))
}

func wrapTextChars(s string, maxChars, maxLines int) []string {
	s = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(s, "\r", " "), "\n", " "))
	if maxChars <= 1 {
		return []string{s}
	}
	runes := []rune(s)
	if len(runes) == 0 {
		return []string{""}
	}
	var lines []string
	for len(runes) > 0 {
		if maxLines > 0 && len(lines) == maxLines-1 && len(runes) > maxChars {
			cut := maxChars - 3
			if cut < 1 {
				cut = 1
			}
			lines = append(lines, string(runes[:cut])+"...")
			break
		}
		if len(runes) <= maxChars {
			lines = append(lines, string(runes))
			break
		}
		cut := maxChars
		for j := maxChars; j > maxChars/2; j-- {
			if runes[j] == ' ' || runes[j] == ',' || runes[j] == ';' || runes[j] == '/' || runes[j] == '_' {
				cut = j + 1
				break
			}
		}
		lines = append(lines, strings.TrimSpace(string(runes[:cut])))
		runes = runes[cut:]
		for len(runes) > 0 && runes[0] == ' ' {
			runes = runes[1:]
		}
	}
	return lines
}

func (d *pdfDoc) build() []byte {
	total := len(d.pages)
	es := strings.EqualFold(d.rc.Lang, "es")
	for i, p := range d.pages {
		var footer bytes.Buffer
		fmt.Fprintf(&footer, "0.780 0.800 0.830 RG 0.50 w %.2f %.2f m %.2f %.2f l S\n", pdfMargL, 24.0, pdfPageW-pdfMargR, 24.0)
		left := fmt.Sprintf("%s  |  ID: %s  |  %s",
			d.rc.Standard,
			d.rc.ReportID,
			func() string {
				if es {
					return "Confidencial - Evidencia de Auditoría"
				}
				return "Confidential - Audit Evidence"
			}(),
		)
		right := fmt.Sprintf("Page %d of %d", i+1, total)
		if es {
			right = fmt.Sprintf("Página %d de %d", i+1, total)
		}
		fmt.Fprintf(&footer, "0.350 0.370 0.400 rg BT /F1 6.50 Tf %.2f 13.00 Td (%s) Tj ET\n", pdfMargL, pdfEscape(left))
		fmt.Fprintf(&footer, "0.350 0.370 0.400 rg BT /F1 6.50 Tf %.2f 13.00 Td (%s) Tj ET\n", pdfPageW-pdfMargR-60.0, pdfEscape(right))
		p.Write(footer.Bytes())
	}

	var out bytes.Buffer
	out.WriteString("%PDF-1.4\n%\xe2\xe3\xcf\xd3\n")
	offsets := make([]int, 0, 5+2*total+1)
	offsets = append(offsets, 0)

	writeObj := func(num int, body string) {
		offsets = append(offsets, out.Len())
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", num, body)
	}

	pageObjNums := make([]string, 0, total)
	for i := range total {
		pageObjNums = append(pageObjNums, fmt.Sprintf("%d 0 R", 6+i*2))
	}

	writeObj(1, "<< /Type /Catalog /Pages 2 0 R >>")
	writeObj(2, fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(pageObjNums, " "), total))
	writeObj(3, "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>")
	writeObj(4, "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold /Encoding /WinAnsiEncoding >>")
	writeObj(5, "<< /Type /Font /Subtype /Type1 /BaseFont /Courier /Encoding /WinAnsiEncoding >>")

	for i, stream := range d.pages {
		pageNum := 6 + i*2
		contentNum := pageNum + 1
		writeObj(pageNum, fmt.Sprintf(
			"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %.2f %.2f] /Resources << /Font << /F1 3 0 R /F2 4 0 R /F3 5 0 R >> >> /Contents %d 0 R >>",
			pdfPageW, pdfPageH, contentNum,
		))
		data := stream.Bytes()
		offsets = append(offsets, out.Len())
		fmt.Fprintf(&out, "%d 0 obj\n<< /Length %d >>\nstream\n", contentNum, len(data))
		out.Write(data)
		out.WriteString("\nendstream\nendobj\n")
	}

	xrefPos := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n", len(offsets))
	out.WriteString("0000000000 65535 f \n")
	for i := 1; i < len(offsets); i++ {
		fmt.Fprintf(&out, "%010d 00000 n \n", offsets[i])
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets), xrefPos)
	return out.Bytes()
}

func renderAuditPDF(rc auditReportContext) []byte {
	es := strings.EqualFold(rc.Lang, "es")
	lbl := func(en, esText string) string {
		if es {
			return esText
		}
		return en
	}

	d := newPDFDoc(rc)
	contentW := pdfPageW - pdfMargL - pdfMargR
	drawPageBanner := func() {
		d.rectFill(0, pdfPageH-30, pdfPageW, 30, 0.086, 0.086, 0.086)
		d.text("F2", 9.0, pdfMargL, pdfPageH-19, 1, 1, 1,
			lbl("RMM Console  |  ISO/IEC 27001:2022 Audit Report", "Consola RMM  |  Informe de Auditoría ISO/IEC 27001:2022"))
		d.text("F1", 7.5, pdfPageW-pdfMargR-165, pdfPageH-18.5, 0.78, 0.80, 0.84,
			rc.GeneratedAt.UTC().Format("2006-01-02 15:04:05 UTC"))
	}
	d.onHeader = drawPageBanner
	d.newPage()

	// Title block
	d.text("F2", 16.5, pdfMargL, d.y-6, 0.086, 0.086, 0.086,
		lbl("ISO/IEC 27001:2022 Security & Access Audit Report", "Informe de Auditoría de Seguridad y Accesos ISO/IEC 27001:2022"))
	d.y -= 20
	d.text("F1", 8.5, pdfMargL, d.y, 0.32, 0.35, 0.39,
		lbl("Aligned with Annex A Controls A.5.3, A.5.15, A.5.16, A.5.18, A.8.2, A.8.5, A.8.8, A.8.9, A.8.15, A.8.16, A.8.19, A.8.32 & Clauses 7.5 / 9.1 / 9.2",
			"Alineado con los controles del Anexo A A.5.3, A.5.15, A.5.16, A.5.18, A.8.2, A.8.5, A.8.8, A.8.9, A.8.15, A.8.16, A.8.19, A.8.32 y Cláusulas 7.5 / 9.1 / 9.2"))
	d.y -= 14

	// Document Control Grid
	boxH := 70.0
	if rc.AuditedUser != nil {
		boxH = 83.0
	}
	d.rectFill(pdfMargL, d.y-boxH, contentW, boxH, 0.957, 0.961, 0.969)
	d.rectStroke(pdfMargL, d.y-boxH, contentW, boxH, 0.816, 0.835, 0.867, 0.6)
	dateRange := lbl("All available records", "Todos los registros disponibles")
	if rc.Filter.From != nil || rc.Filter.To != nil {
		fromStr := "-"
		toStr := "-"
		if rc.Filter.From != nil {
			fromStr = rc.Filter.From.UTC().Format("2006-01-02")
		}
		if rc.Filter.To != nil {
			toStr = rc.Filter.To.UTC().Format("2006-01-02")
		}
		dateRange = fmt.Sprintf("%s -> %s (UTC)", fromStr, toStr)
	}
	recCount := fmt.Sprintf("%d / %d", len(rc.Entries), rc.TotalMatching)
	if rc.Truncated {
		recCount += lbl(" (TRUNCATED at 10,000)", " (TRUNCADO a 10.000)")
	}
	filterParts := []string{}
	if rc.Filter.Actor != "" {
		filterParts = append(filterParts, "actor="+rc.Filter.Actor)
	}
	if rc.Filter.Action != "" {
		filterParts = append(filterParts, "action="+rc.Filter.Action)
	}
	if rc.Filter.TargetType != "" {
		filterParts = append(filterParts, "target_type="+rc.Filter.TargetType)
	}
	if rc.Filter.Query != "" {
		filterParts = append(filterParts, "q="+rc.Filter.Query)
	}
	filtersStr := lbl("None", "Ninguno")
	if len(filterParts) > 0 {
		filtersStr = strings.Join(filterParts, ", ")
	}

	col1X := pdfMargL + 10
	col2X := pdfMargL + contentW*0.50
	rowY := d.y - 14
	metaRow := func(x float64, y float64, k, v string) {
		d.text("F2", 7.3, x, y, 0.25, 0.28, 0.32, k+":")
		d.text("F1", 7.3, x+108, y, 0.086, 0.086, 0.086, v)
	}
	metaRow(col1X, rowY, lbl("Report ID", "ID del informe"), rc.ReportID)
	metaRow(col2X, rowY, lbl("Standard", "Norma"), rc.Standard)
	rowY -= 13
	metaRow(col1X, rowY, lbl("Generated At (UTC)", "Generado (UTC)"), rc.GeneratedAt.UTC().Format(time.RFC3339))
	metaRow(col2X, rowY, lbl("Generated By", "Generado por"), rc.GeneratedBy)
	rowY -= 13
	metaRow(col1X, rowY, lbl("Organization Scope", "Alcance de org."), rc.OrgScopeLabel)
	metaRow(col2X, rowY, lbl("Date Range", "Rango de fechas"), dateRange)
	rowY -= 13
	metaRow(col1X, rowY, lbl("Classification", "Clasificación"), lbl("Confidential - Internal/External Audit", "Confidencial - Auditoría Interna/Externa"))
	metaRow(col2X, rowY, lbl("Records (Exported/Total)", "Registros (Exp./Total)"), recCount)
	if rc.AuditedUser != nil {
		rowY -= 13
		userLabel := fmt.Sprintf("%s (%s)", rc.AuditedUser.Email, rc.AuditedUser.Role)
		if rc.AuditedUser.DisplayName != "" && !strings.EqualFold(rc.AuditedUser.DisplayName, rc.AuditedUser.Email) {
			userLabel = fmt.Sprintf("%s <%s> (%s)", rc.AuditedUser.DisplayName, rc.AuditedUser.Email, rc.AuditedUser.Role)
		}
		metaRow(col1X, rowY, lbl("Audited User", "Usuario auditado"), userLabel)
	}
	rowY -= 13
	metaRow(col1X, rowY, lbl("Applied Filters", "Filtros aplicados"), strings.Join(wrapTextChars(filtersStr, 125, 1), ""))
	d.y -= boxH + 14

	// Aggregate metrics & control breakdown
	uniqueActors := map[string]struct{}{}
	impactCounts := map[string]int{"high": 0, "medium": 0, "low": 0, "info": 0}
	ctrlCounts := map[string]int{}
	ctrlTitles := map[string]string{}
	for _, e := range rc.Entries {
		uniqueActors[e.Actor] = struct{}{}
		m := classifyISO27001(e.Action, rc.Lang)
		impactCounts[m.Impact]++
		ctrlCounts[m.ControlID]++
		ctrlTitles[m.ControlID] = m.ControlTitle
	}

	// Executive Summary KPI Cards
	d.text("F2", 10.5, pdfMargL, d.y, 0.059, 0.384, 0.996,
		lbl("1. Executive Summary", "1. Resumen Ejecutivo"))
	d.y -= 8
	cardGap := 8.0
	cardW := (contentW - cardGap*4) / 5.0
	cardH := 38.0
	kpis := []struct {
		label   string
		val     string
		r, g, b float64
	}{
		{lbl("Total Events", "Eventos totales"), strconv.Itoa(len(rc.Entries)), 0.059, 0.384, 0.996},
		{lbl("Unique Actors", "Actores únicos"), strconv.Itoa(len(uniqueActors)), 0.098, 0.502, 0.220},
		{lbl("High Impact", "Impacto alto"), strconv.Itoa(impactCounts["high"]), 0.855, 0.118, 0.157},
		{lbl("Medium Impact", "Impacto medio"), strconv.Itoa(impactCounts["medium"]), 0.945, 0.761, 0.129},
		{lbl("Low / Info", "Bajo / Info"), strconv.Itoa(impactCounts["low"] + impactCounts["info"]), 0.32, 0.35, 0.39},
	}
	for i, k := range kpis {
		cx := pdfMargL + float64(i)*(cardW+cardGap)
		d.rectFill(cx, d.y-cardH, cardW, cardH, 1, 1, 1)
		d.rectStroke(cx, d.y-cardH, cardW, cardH, 0.85, 0.87, 0.90, 0.6)
		d.rectFill(cx, d.y-2.5, cardW, 2.5, k.r, k.g, k.b)
		d.text("F1", 7.0, cx+8, d.y-13, 0.35, 0.37, 0.40, k.label)
		d.text("F2", 14.0, cx+8, d.y-30, 0.086, 0.086, 0.086, k.val)
	}
	d.y -= cardH + 14

	// ISO 27001 Annex A Control Distribution Table
	d.text("F2", 9.0, pdfMargL, d.y, 0.086, 0.086, 0.086,
		lbl("ISO/IEC 27001:2022 Annex A Control Distribution", "Distribución por Controles del Anexo A (ISO/IEC 27001:2022)"))
	d.y -= 6
	type ctrlRow struct {
		ID    string
		Title string
		Count int
	}
	crows := make([]ctrlRow, 0, len(ctrlCounts))
	for id, cnt := range ctrlCounts {
		crows = append(crows, ctrlRow{ID: id, Title: ctrlTitles[id], Count: cnt})
	}
	sort.Slice(crows, func(i, j int) bool {
		if crows[i].Count != crows[j].Count {
			return crows[i].Count > crows[j].Count
		}
		return crows[i].ID < crows[j].ID
	})
	d.rectFill(pdfMargL, d.y-14, contentW, 14, 0.910, 0.922, 0.941)
	d.text("F2", 7.0, pdfMargL+6, d.y-10, 0.15, 0.17, 0.20, lbl("Annex A Control", "Control Anexo A"))
	d.text("F2", 7.0, pdfMargL+125, d.y-10, 0.15, 0.17, 0.20, lbl("Control Description", "Descripción del Control"))
	d.text("F2", 7.0, pdfMargL+contentW-110, d.y-10, 0.15, 0.17, 0.20, lbl("Events", "Eventos"))
	d.text("F2", 7.0, pdfMargL+contentW-50, d.y-10, 0.15, 0.17, 0.20, "%")
	d.y -= 14
	if len(crows) == 0 {
		d.text("F1", 7.2, pdfMargL+6, d.y-10, 0.35, 0.37, 0.40, lbl("No audit events matched the selected filters.", "No hay eventos de auditoría para los filtros seleccionados."))
		d.y -= 16
	} else {
		for idx, cr := range crows {
			d.ensureSpace(14)
			if idx%2 == 1 {
				d.rectFill(pdfMargL, d.y-13, contentW, 13, 0.975, 0.978, 0.985)
			}
			pct := 0.0
			if len(rc.Entries) > 0 {
				pct = float64(cr.Count) * 100.0 / float64(len(rc.Entries))
			}
			d.text("F3", 6.8, pdfMargL+6, d.y-9.5, 0.059, 0.384, 0.996, cr.ID)
			d.text("F1", 7.0, pdfMargL+125, d.y-9.5, 0.12, 0.14, 0.16, cr.Title)
			d.text("F1", 7.0, pdfMargL+contentW-110, d.y-9.5, 0.12, 0.14, 0.16, strconv.Itoa(cr.Count))
			d.text("F1", 7.0, pdfMargL+contentW-50, d.y-9.5, 0.12, 0.14, 0.16, fmt.Sprintf("%.1f%%", pct))
			d.line(pdfMargL, d.y-13, pdfMargL+contentW, d.y-13, 0.89, 0.90, 0.92, 0.3)
			d.y -= 13
		}
	}
	d.y -= 14

	// Section 2: User Access Rights Inventory (ISO 27001 A.5.18)
	if rc.IncludeUsers && len(rc.Users) > 0 {
		d.ensureSpace(58)
		d.text("F2", 10.5, pdfMargL, d.y, 0.059, 0.384, 0.996,
			lbl("2. User Access Rights Inventory (ISO/IEC 27001:2022 A.5.18)", "2. Inventario de Derechos de Acceso de Usuarios (ISO/IEC 27001:2022 A.5.18)"))
		d.y -= 11
		enabledUsers, disabledUsers, adminUsers := 0, 0, 0
		for _, u := range rc.Users {
			if u.Enabled {
				enabledUsers++
			} else {
				disabledUsers++
			}
			if u.Role == "admin" {
				adminUsers++
			}
		}
		d.text("F1", 7.5, pdfMargL, d.y, 0.30, 0.33, 0.37,
			fmt.Sprintf(lbl("Total accounts: %d  |  Active: %d  |  Disabled: %d  |  Administrators: %d",
				"Cuentas totales: %d  |  Activas: %d  |  Deshabilitadas: %d  |  Administradores: %d"),
				len(rc.Users), enabledUsers, disabledUsers, adminUsers))
		d.y -= 10
		drawUserHeader := func() {
			d.rectFill(pdfMargL, d.y-14, contentW, 14, 0.910, 0.922, 0.941)
			d.text("F2", 6.8, pdfMargL+5, d.y-10, 0.15, 0.17, 0.20, lbl("Email", "Correo"))
			d.text("F2", 6.8, pdfMargL+190, d.y-10, 0.15, 0.17, 0.20, lbl("Display Name", "Nombre"))
			d.text("F2", 6.8, pdfMargL+330, d.y-10, 0.15, 0.17, 0.20, lbl("Role", "Rol"))
			d.text("F2", 6.8, pdfMargL+395, d.y-10, 0.15, 0.17, 0.20, lbl("Source", "Origen"))
			d.text("F2", 6.8, pdfMargL+485, d.y-10, 0.15, 0.17, 0.20, lbl("Status", "Estado"))
			d.text("F2", 6.8, pdfMargL+548, d.y-10, 0.15, 0.17, 0.20, lbl("Org Scope", "Alcance Org."))
			d.text("F2", 6.8, pdfMargL+670, d.y-10, 0.15, 0.17, 0.20, lbl("Last Login (UTC)", "Último Acceso (UTC)"))
			d.y -= 14
		}
		drawUserHeader()
		for idx, u := range rc.Users {
			if d.y-14 < pdfMargB {
				d.newPage()
				drawUserHeader()
			}
			if idx%2 == 1 {
				d.rectFill(pdfMargL, d.y-13, contentW, 13, 0.975, 0.978, 0.985)
			}
			src := u.AuthSource
			if u.OIDCProviderName != "" {
				src += " (" + u.OIDCProviderName + ")"
			}
			status := lbl("Enabled", "Activo")
			if !u.Enabled {
				status = lbl("Disabled", "Deshab.")
			}
			orgScope := lbl("All orgs", "Todas")
			if len(u.AllowedOrgIDs) > 0 {
				orgScope = fmt.Sprintf("%d org(s)", len(u.AllowedOrgIDs))
			}
			lastLogin := lbl("Never", "Nunca")
			if u.LastLoginAt != nil {
				lastLogin = u.LastLoginAt.UTC().Format("2006-01-02 15:04")
			}
			d.text("F1", 6.8, pdfMargL+5, d.y-9.5, 0.10, 0.12, 0.15, strings.Join(wrapTextChars(u.Email, 42, 1), ""))
			d.text("F1", 6.8, pdfMargL+190, d.y-9.5, 0.10, 0.12, 0.15, strings.Join(wrapTextChars(u.DisplayName, 30, 1), ""))
			d.text("F2", 6.8, pdfMargL+330, d.y-9.5, 0.10, 0.12, 0.15, u.Role)
			d.text("F1", 6.8, pdfMargL+395, d.y-9.5, 0.25, 0.28, 0.32, strings.Join(wrapTextChars(src, 20, 1), ""))
			d.text("F1", 6.8, pdfMargL+485, d.y-9.5, 0.10, 0.12, 0.15, status)
			d.text("F1", 6.8, pdfMargL+548, d.y-9.5, 0.25, 0.28, 0.32, orgScope)
			d.text("F3", 6.5, pdfMargL+670, d.y-9.5, 0.25, 0.28, 0.32, lastLogin)
			d.line(pdfMargL, d.y-13, pdfMargL+contentW, d.y-13, 0.89, 0.90, 0.92, 0.3)
			d.y -= 13
		}
		d.y -= 14
	}

	// Section 3: Detailed Chronological Audit Event Log
	secNum := "2"
	if rc.IncludeUsers && len(rc.Users) > 0 {
		secNum = "3"
	}
	d.ensureSpace(44)
	d.text("F2", 10.5, pdfMargL, d.y, 0.059, 0.384, 0.996,
		fmt.Sprintf("%s. %s", secNum, lbl("Chronological Audit Event Log (ASC)", "Registro Cronológico de Eventos de Auditoría (ASC)")))
	d.y -= 8

	drawAuditHeader := func() {
		d.rectFill(pdfMargL, d.y-15, contentW, 15, 0.086, 0.086, 0.086)
		d.text("F2", 6.6, pdfMargL+4, d.y-10.5, 1, 1, 1, lbl("Timestamp (UTC)", "Fecha / Hora (UTC)"))
		d.text("F2", 6.6, pdfMargL+90, d.y-10.5, 1, 1, 1, lbl("ISO Ctrl", "Ctrl ISO"))
		d.text("F2", 6.6, pdfMargL+156, d.y-10.5, 1, 1, 1, lbl("Imp.", "Imp."))
		d.text("F2", 6.6, pdfMargL+188, d.y-10.5, 1, 1, 1, lbl("Actor", "Actor"))
		d.text("F2", 6.6, pdfMargL+298, d.y-10.5, 1, 1, 1, lbl("Action", "Acción"))
		d.text("F2", 6.6, pdfMargL+420, d.y-10.5, 1, 1, 1, lbl("Target", "Recurso"))
		d.text("F2", 6.6, pdfMargL+525, d.y-10.5, 1, 1, 1, lbl("Details (JSON)", "Detalles (JSON)"))
		d.y -= 15
	}
	drawAuditHeader()

	if len(rc.Entries) == 0 {
		d.text("F1", 7.5, pdfMargL+6, d.y-12, 0.35, 0.37, 0.40,
			lbl("No events recorded matching the requested scope.", "No existen eventos que coincidan con los filtros indicados."))
		d.y -= 20
	} else {
		for idx, e := range rc.Entries {
			meta := classifyISO27001(e.Action, rc.Lang)
			ts := e.CreatedAt.UTC().Format("2006-01-02 15:04:05")
			actorLines := wrapTextChars(e.Actor, 24, 2)
			actionLines := wrapTextChars(e.Action, 28, 2)
			targetStr := e.TargetType
			if e.TargetID != "" {
				tid := e.TargetID
				if len(tid) > 16 {
					tid = tid[:16]
				}
				targetStr += ":" + tid
			}
			targetLines := wrapTextChars(targetStr, 25, 2)
			detailStr := cleanAuditDetailsJSON(e)
			if detailStr == "" {
				detailStr = "-"
			}
			detailLines := wrapTextChars(detailStr, 64, 3)

			maxLines := len(actorLines)
			if len(actionLines) > maxLines {
				maxLines = len(actionLines)
			}
			if len(targetLines) > maxLines {
				maxLines = len(targetLines)
			}
			if len(detailLines) > maxLines {
				maxLines = len(detailLines)
			}
			rowH := float64(maxLines)*8.2 + 5.0
			if d.y-rowH < pdfMargB {
				d.newPage()
				drawAuditHeader()
			}
			if idx%2 == 1 {
				d.rectFill(pdfMargL, d.y-rowH, contentW, rowH, 0.972, 0.976, 0.984)
			}
			sr, sg, sb := 0.32, 0.35, 0.39
			switch meta.Impact {
			case "high":
				sr, sg, sb = 0.855, 0.118, 0.157
			case "medium":
				sr, sg, sb = 0.650, 0.450, 0.0
			case "low":
				sr, sg, sb = 0.059, 0.384, 0.996
			}
			baseY := d.y - 9.0
			d.text("F3", 6.1, pdfMargL+4, baseY, 0.15, 0.17, 0.20, ts)
			d.text("F3", 6.0, pdfMargL+90, baseY, 0.059, 0.384, 0.996, strings.Join(wrapTextChars(meta.ControlID, 15, 1), ""))
			d.text("F2", 6.1, pdfMargL+156, baseY, sr, sg, sb, strings.ToUpper(meta.Impact[:min(4, len(meta.Impact))]))
			for li, ln := range actorLines {
				d.text("F1", 6.2, pdfMargL+188, baseY-float64(li)*8.2, 0.10, 0.12, 0.15, ln)
			}
			for li, ln := range actionLines {
				d.text("F3", 5.9, pdfMargL+298, baseY-float64(li)*8.2, 0.10, 0.12, 0.15, ln)
			}
			for li, ln := range targetLines {
				d.text("F3", 5.8, pdfMargL+420, baseY-float64(li)*8.2, 0.25, 0.28, 0.32, ln)
			}
			for li, ln := range detailLines {
				d.text("F3", 5.7, pdfMargL+525, baseY-float64(li)*8.2, 0.28, 0.31, 0.35, ln)
			}
			d.line(pdfMargL, d.y-rowH, pdfMargL+contentW, d.y-rowH, 0.89, 0.90, 0.92, 0.3)
			d.y -= rowH
		}
	}

	// Section 4: Integrity Verification & Auditor Sign-off (Clause 7.5 / 9.2 / A.8.15)
	d.y -= 14
	d.ensureSpace(92)
	signSec := "3"
	if rc.IncludeUsers && len(rc.Users) > 0 {
		signSec = "4"
	}
	d.text("F2", 10.5, pdfMargL, d.y, 0.059, 0.384, 0.996,
		fmt.Sprintf("%s. %s", signSec, lbl("Integrity Verification & Audit Sign-off", "Verificación de Integridad y Firma de Auditoría")))
	d.y -= 8
	ih := 72.0
	d.rectFill(pdfMargL, d.y-ih, contentW, ih, 0.957, 0.961, 0.969)
	d.rectStroke(pdfMargL, d.y-ih, contentW, ih, 0.816, 0.835, 0.867, 0.6)
	d.text("F2", 7.3, pdfMargL+10, d.y-14, 0.20, 0.23, 0.27, lbl("Canonical Payload SHA-256:", "SHA-256 del Payload Canónico:"))
	d.text("F3", 6.8, pdfMargL+145, d.y-14, 0.086, 0.086, 0.086, rc.PayloadSHA256)
	d.text("F1", 7.0, pdfMargL+10, d.y-27, 0.30, 0.33, 0.37,
		lbl("This export action is itself recorded in the immutable audit log (action: audit.report.export) for ISO/IEC 27001:2022 A.8.15 accountability.",
			"Esta exportación queda registrada en el log inmutable de auditoría (acción: audit.report.export) conforme a ISO/IEC 27001:2022 A.8.15."))

	sigY := d.y - 54
	d.line(pdfMargL+12, sigY, pdfMargL+240, sigY, 0.35, 0.38, 0.42, 0.6)
	d.line(pdfMargL+275, sigY, pdfMargL+503, sigY, 0.35, 0.38, 0.42, 0.6)
	d.line(pdfMargL+538, sigY, pdfMargL+contentW-12, sigY, 0.35, 0.38, 0.42, 0.6)
	d.text("F1", 6.8, pdfMargL+12, sigY-10, 0.35, 0.38, 0.42, lbl("Reviewed By (Name & Role)", "Revisado por (Nombre y Cargo)"))
	d.text("F1", 6.8, pdfMargL+275, sigY-10, 0.35, 0.38, 0.42, lbl("Auditor Signature", "Firma del Auditor"))
	d.text("F1", 6.8, pdfMargL+538, sigY-10, 0.35, 0.38, 0.42, lbl("Review Date (UTC)", "Fecha de Revisión (UTC)"))

	return d.build()
}
