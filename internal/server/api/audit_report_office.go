package api

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"hash/crc32"
	"sort"
	"strconv"
	"strings"
	"time"
)

type auditControlCount struct {
	ID    string
	Title string
	Count int
}

type auditSummary struct {
	UniqueActors int
	ImpactCounts map[string]int
	Controls     []auditControlCount
	DateRange    string
	Filters      string
	RecordsLabel string
}

func summarizeAuditReport(rc auditReportContext) auditSummary {
	es := strings.EqualFold(rc.Lang, "es")
	lbl := func(en, esText string) string {
		if es {
			return esText
		}
		return en
	}

	actors := map[string]struct{}{}
	impacts := map[string]int{"high": 0, "medium": 0, "low": 0, "info": 0}
	ctrlCounts := map[string]int{}
	ctrlTitles := map[string]string{}

	for _, e := range rc.Entries {
		actors[e.Actor] = struct{}{}
		m := classifyISO27001(e.Action, rc.Lang)
		impacts[m.Impact]++
		ctrlCounts[m.ControlID]++
		ctrlTitles[m.ControlID] = m.ControlTitle
	}

	controls := make([]auditControlCount, 0, len(ctrlCounts))
	for id, cnt := range ctrlCounts {
		controls = append(controls, auditControlCount{ID: id, Title: ctrlTitles[id], Count: cnt})
	}
	sort.Slice(controls, func(i, j int) bool {
		if controls[i].Count != controls[j].Count {
			return controls[i].Count > controls[j].Count
		}
		return controls[i].ID < controls[j].ID
	})

	dateRange := lbl("All available records", "Todos los registros disponibles")
	if rc.Filter.From != nil || rc.Filter.To != nil {
		fromStr, toStr := "-", "-"
		if rc.Filter.From != nil {
			fromStr = rc.Filter.From.UTC().Format("2006-01-02")
		}
		if rc.Filter.To != nil {
			toStr = rc.Filter.To.UTC().Format("2006-01-02")
		}
		dateRange = fmt.Sprintf("%s -> %s (UTC)", fromStr, toStr)
	}

	var parts []string
	if rc.Filter.Actor != "" {
		parts = append(parts, "actor="+rc.Filter.Actor)
	}
	if rc.Filter.Action != "" {
		parts = append(parts, "action="+rc.Filter.Action)
	}
	if rc.Filter.TargetType != "" {
		parts = append(parts, "target_type="+rc.Filter.TargetType)
	}
	if rc.Filter.Query != "" {
		parts = append(parts, "q="+rc.Filter.Query)
	}
	filters := lbl("None", "Ninguno")
	if len(parts) > 0 {
		filters = strings.Join(parts, ", ")
	}

	rec := fmt.Sprintf("%d / %d", len(rc.Entries), rc.TotalMatching)
	if rc.Truncated {
		rec += lbl(" (TRUNCATED at 10,000)", " (TRUNCADO a 10.000)")
	}

	return auditSummary{
		UniqueActors: len(actors),
		ImpactCounts: impacts,
		Controls:     controls,
		DateRange:    dateRange,
		Filters:      filters,
		RecordsLabel: rec,
	}
}

func xmlEsc(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(stripInvalidXMLRunes(s)))
	return b.String()
}

// stripInvalidXMLRunes removes control characters disallowed by XML 1.0.
func stripInvalidXMLRunes(s string) string {
	return strings.Map(func(r rune) rune {
		if r == 0x9 || r == 0xA || r == 0xD ||
			(r >= 0x20 && r <= 0xD7FF) ||
			(r >= 0xE000 && r <= 0xFFFD) ||
			(r >= 0x10000 && r <= 0x10FFFF) {
			return r
		}
		return ' '
	}, s)
}

type sheetCell struct {
	text    string
	num     float64
	isNum   bool
	style   int
	colSpan int // optional horizontal span (1 = normal cell)
}

const (
	stDefault = iota
	stTitle
	stSubtitle
	stSection
	stHeaderDark
	stHeaderLight
	stMetaKey
	stZebra
	stImpactHigh
	stImpactMed
	stImpactLow
	stImpactInfo
	stMono
	stMonoZebra
	stPercent
	stPercentZebra
	stSignLine
)

func strCell(s string, style int) sheetCell {
	return sheetCell{text: s, style: style}
}

func numCell(v float64, style int) sheetCell {
	return sheetCell{num: v, isNum: true, style: style}
}

type sheetRow struct {
	height float64
	cells  []sheetCell
}

type auditSheet struct {
	name       string
	colWidths  []float64
	rows       []sheetRow
	freezeRow1 bool
	autoFilter bool
}

func buildAuditSheets(rc auditReportContext) []auditSheet {
	es := strings.EqualFold(rc.Lang, "es")
	lbl := func(en, esText string) string {
		if es {
			return esText
		}
		return en
	}
	sum := summarizeAuditReport(rc)

	// Sheet 1: Executive Summary & Control Distribution
	s1 := auditSheet{
		name:      lbl("Summary", "Resumen"),
		colWidths: []float64{26, 48, 16, 14},
	}
	s1.rows = append(s1.rows,
		sheetRow{height: 26, cells: []sheetCell{
			{text: lbl("ISO/IEC 27001:2022 Security & Access Audit Report", "Informe de Auditoría de Seguridad y Accesos ISO/IEC 27001:2022"), style: stTitle, colSpan: 4},
			strCell("", stTitle), strCell("", stTitle), strCell("", stTitle),
		}},
		sheetRow{height: 18, cells: []sheetCell{
			{text: lbl("RMM Console - Aligned with Annex A & Clauses 7.5 / 9.1 / 9.2", "Consola RMM - Alineado con Anexo A y Cláusulas 7.5 / 9.1 / 9.2"), style: stSubtitle, colSpan: 4},
			strCell("", stSubtitle), strCell("", stSubtitle), strCell("", stSubtitle),
		}},
		sheetRow{},
		sheetRow{height: 20, cells: []sheetCell{
			strCell(lbl("Document Control", "Control Documental"), stSection),
		}},
		sheetRow{cells: []sheetCell{strCell(lbl("Report ID", "ID del informe"), stMetaKey), strCell(rc.ReportID, stMono)}},
		sheetRow{cells: []sheetCell{strCell(lbl("Standard", "Norma"), stMetaKey), strCell(rc.Standard, stDefault)}},
		sheetRow{cells: []sheetCell{strCell(lbl("Generated At (UTC)", "Generado (UTC)"), stMetaKey), strCell(rc.GeneratedAt.UTC().Format(time.RFC3339), stMono)}},
		sheetRow{cells: []sheetCell{strCell(lbl("Generated By", "Generado por"), stMetaKey), strCell(rc.GeneratedBy, stDefault)}},
		sheetRow{cells: []sheetCell{strCell(lbl("Organization Scope", "Alcance de org."), stMetaKey), strCell(rc.OrgScopeLabel, stDefault)}},
		sheetRow{cells: []sheetCell{strCell(lbl("Date Range", "Rango de fechas"), stMetaKey), strCell(sum.DateRange, stDefault)}},
		sheetRow{cells: []sheetCell{strCell(lbl("Classification", "Clasificación"), stMetaKey), strCell(lbl("Confidential - Internal/External Audit", "Confidencial - Auditoría Interna/Externa"), stDefault)}},
		sheetRow{cells: []sheetCell{strCell(lbl("Records (Exported/Total)", "Registros (Exp./Total)"), stMetaKey), strCell(sum.RecordsLabel, stDefault)}},
	)
	if rc.AuditedUser != nil {
		uLabel := fmt.Sprintf("%s (%s)", rc.AuditedUser.Email, rc.AuditedUser.Role)
		if rc.AuditedUser.DisplayName != "" && !strings.EqualFold(rc.AuditedUser.DisplayName, rc.AuditedUser.Email) {
			uLabel = fmt.Sprintf("%s <%s> (%s)", rc.AuditedUser.DisplayName, rc.AuditedUser.Email, rc.AuditedUser.Role)
		}
		s1.rows = append(s1.rows, sheetRow{cells: []sheetCell{strCell(lbl("Audited User", "Usuario auditado"), stMetaKey), strCell(uLabel, stDefault)}})
	}
	s1.rows = append(s1.rows,
		sheetRow{cells: []sheetCell{strCell(lbl("Applied Filters", "Filtros aplicados"), stMetaKey), strCell(sum.Filters, stDefault)}},
		sheetRow{cells: []sheetCell{strCell(lbl("Payload SHA-256", "SHA-256 del payload"), stMetaKey), strCell(rc.PayloadSHA256, stMono)}},
		sheetRow{},
		sheetRow{height: 20, cells: []sheetCell{strCell(lbl("1. Executive Summary", "1. Resumen Ejecutivo"), stSection)}},
		sheetRow{height: 20, cells: []sheetCell{
			strCell(lbl("Metric", "Métrica"), stHeaderLight),
			strCell(lbl("Value", "Valor"), stHeaderLight),
		}},
		sheetRow{cells: []sheetCell{strCell(lbl("Total Events", "Eventos totales"), stDefault), numCell(float64(len(rc.Entries)), stDefault)}},
		sheetRow{cells: []sheetCell{strCell(lbl("Unique Actors", "Actores únicos"), stZebra), numCell(float64(sum.UniqueActors), stZebra)}},
		sheetRow{cells: []sheetCell{strCell(lbl("High Impact", "Impacto alto"), stDefault), numCell(float64(sum.ImpactCounts["high"]), stImpactHigh)}},
		sheetRow{cells: []sheetCell{strCell(lbl("Medium Impact", "Impacto medio"), stZebra), numCell(float64(sum.ImpactCounts["medium"]), stImpactMed)}},
		sheetRow{cells: []sheetCell{strCell(lbl("Low Impact", "Impacto bajo"), stDefault), numCell(float64(sum.ImpactCounts["low"]), stImpactLow)}},
		sheetRow{cells: []sheetCell{strCell(lbl("Info", "Info"), stZebra), numCell(float64(sum.ImpactCounts["info"]), stImpactInfo)}},
		sheetRow{},
		sheetRow{height: 20, cells: []sheetCell{strCell(lbl("Annex A Control Distribution", "Distribución por Controles del Anexo A"), stSection)}},
		sheetRow{height: 20, cells: []sheetCell{
			strCell(lbl("Annex A Control", "Control Anexo A"), stHeaderDark),
			strCell(lbl("Control Description", "Descripción del Control"), stHeaderDark),
			strCell(lbl("Events", "Eventos"), stHeaderDark),
			strCell("%", stHeaderDark),
		}},
	)
	for i, c := range sum.Controls {
		rowSt, pctSt := stDefault, stPercent
		if i%2 == 1 {
			rowSt, pctSt = stZebra, stPercentZebra
		}
		pct := 0.0
		if len(rc.Entries) > 0 {
			pct = float64(c.Count) / float64(len(rc.Entries))
		}
		s1.rows = append(s1.rows, sheetRow{cells: []sheetCell{
			strCell(c.ID, rowSt),
			strCell(c.Title, rowSt),
			numCell(float64(c.Count), rowSt),
			numCell(pct, pctSt),
		}})
	}

	sheets := []auditSheet{s1}

	// Sheet 2: User Access Rights Inventory (ISO 27001 A.5.18)
	if rc.IncludeUsers && len(rc.Users) > 0 {
		s2 := auditSheet{
			name:       lbl("Access Review A.5.18", "Accesos A.5.18"),
			colWidths:  []float64{30, 26, 12, 22, 12, 18, 22},
			freezeRow1: true,
			autoFilter: true,
			rows: []sheetRow{{
				height: 22,
				cells: []sheetCell{
					strCell(lbl("Email", "Correo"), stHeaderDark),
					strCell(lbl("Display Name", "Nombre"), stHeaderDark),
					strCell(lbl("Role", "Rol"), stHeaderDark),
					strCell(lbl("Source", "Origen"), stHeaderDark),
					strCell(lbl("Status", "Estado"), stHeaderDark),
					strCell(lbl("Org Scope", "Alcance Org."), stHeaderDark),
					strCell(lbl("Last Login (UTC)", "Último Acceso (UTC)"), stHeaderDark),
				},
			}},
		}
		for i, u := range rc.Users {
			st, monoSt := stDefault, stMono
			if i%2 == 1 {
				st, monoSt = stZebra, stMonoZebra
			}
			src := u.AuthSource
			if u.OIDCProviderName != "" {
				src += " (" + u.OIDCProviderName + ")"
			}
			status := lbl("Enabled", "Activo")
			if !u.Enabled {
				status = lbl("Disabled", "Deshabilitado")
			}
			orgScope := lbl("All orgs", "Todas")
			if len(u.AllowedOrgIDs) > 0 {
				orgScope = fmt.Sprintf("%d org(s)", len(u.AllowedOrgIDs))
			}
			lastLogin := lbl("Never", "Nunca")
			if u.LastLoginAt != nil {
				lastLogin = u.LastLoginAt.UTC().Format("2006-01-02 15:04:05")
			}
			s2.rows = append(s2.rows, sheetRow{cells: []sheetCell{
				strCell(u.Email, st),
				strCell(u.DisplayName, st),
				strCell(u.Role, st),
				strCell(src, st),
				strCell(status, st),
				strCell(orgScope, st),
				strCell(lastLogin, monoSt),
			}})
		}
		sheets = append(sheets, s2)
	}

	// Sheet 3: Chronological Audit Event Log
	s3 := auditSheet{
		name:       lbl("Audit Events", "Eventos"),
		colWidths:  []float64{21, 17, 36, 10, 26, 26, 18, 22, 22, 54, 66},
		freezeRow1: true,
		autoFilter: true,
		rows: []sheetRow{{
			height: 22,
			cells: []sheetCell{
				strCell(lbl("Timestamp (UTC)", "Fecha / Hora (UTC)"), stHeaderDark),
				strCell(lbl("ISO Control", "Control ISO"), stHeaderDark),
				strCell(lbl("Control Title", "Descripción Control"), stHeaderDark),
				strCell(lbl("Impact", "Impacto"), stHeaderDark),
				strCell(lbl("Actor", "Actor"), stHeaderDark),
				strCell(lbl("Action", "Acción"), stHeaderDark),
				strCell(lbl("Target Type", "Tipo Recurso"), stHeaderDark),
				strCell(lbl("Target ID", "ID Recurso"), stHeaderDark),
				strCell(lbl("Organization", "Organización"), stHeaderDark),
				strCell(lbl("Details (JSON)", "Detalles (JSON)"), stHeaderDark),
				strCell(lbl("Event SHA-256", "SHA-256 Evento"), stHeaderDark),
			},
		}},
	}
	for i, e := range rc.Entries {
		st, monoSt := stDefault, stMono
		if i%2 == 1 {
			st, monoSt = stZebra, stMonoZebra
		}
		meta := classifyISO27001(e.Action, rc.Lang)
		impSt := stImpactInfo
		switch meta.Impact {
		case "high":
			impSt = stImpactHigh
		case "medium":
			impSt = stImpactMed
		case "low":
			impSt = stImpactLow
		}
		s3.rows = append(s3.rows, sheetRow{cells: []sheetCell{
			strCell(e.CreatedAt.UTC().Format("2006-01-02 15:04:05"), monoSt),
			strCell(meta.ControlID, monoSt),
			strCell(meta.ControlTitle, st),
			strCell(strings.ToUpper(meta.Impact), impSt),
			strCell(e.Actor, st),
			strCell(e.Action, monoSt),
			strCell(e.TargetType, st),
			strCell(e.TargetID, monoSt),
			strCell(e.OrgName, st),
			strCell(cleanAuditDetailsJSON(e), monoSt),
			strCell(hashAuditEntry(e), monoSt),
		}})
	}
	sheets = append(sheets, s3)

	// Sheet 4: Integrity & Auditor Sign-off
	s4 := auditSheet{
		name:      lbl("Integrity & Sign-off", "Integridad y Firma"),
		colWidths: []float64{30, 68},
		rows: []sheetRow{
			{height: 24, cells: []sheetCell{
				{text: lbl("Integrity Verification & Audit Sign-off", "Verificación de Integridad y Firma de Auditoría"), style: stTitle, colSpan: 2},
				strCell("", stTitle),
			}},
			{},
			{cells: []sheetCell{strCell(lbl("Report ID", "ID del informe"), stMetaKey), strCell(rc.ReportID, stMono)}},
			{cells: []sheetCell{strCell(lbl("Standard", "Norma"), stMetaKey), strCell(rc.Standard, stDefault)}},
			{cells: []sheetCell{strCell(lbl("Canonical Payload SHA-256", "SHA-256 del Payload Canónico"), stMetaKey), strCell(rc.PayloadSHA256, stMono)}},
			{cells: []sheetCell{strCell(lbl("Accountability Note", "Nota de trazabilidad"), stMetaKey), strCell(
				lbl("This export action is recorded in the immutable audit log (action: audit.report.export) per ISO/IEC 27001:2022 A.8.15.",
					"Esta exportación queda registrada en el log inmutable de auditoría (acción: audit.report.export) conforme a ISO/IEC 27001:2022 A.8.15."),
				stDefault,
			)}},
			{},
			{height: 20, cells: []sheetCell{strCell(lbl("Auditor Sign-off", "Firma de Auditoría"), stSection)}},
			{height: 28, cells: []sheetCell{strCell(lbl("Reviewed By (Name & Role)", "Revisado por (Nombre y Cargo)"), stMetaKey), strCell("", stSignLine)}},
			{height: 28, cells: []sheetCell{strCell(lbl("Auditor Signature", "Firma del Auditor"), stMetaKey), strCell("", stSignLine)}},
			{height: 28, cells: []sheetCell{strCell(lbl("Review Date (UTC)", "Fecha de Revisión (UTC)"), stMetaKey), strCell("", stSignLine)}},
		},
	}
	sheets = append(sheets, s4)

	return sheets
}

func xlsxColName(idx int) string {
	n := idx + 1
	var out []byte
	for n > 0 {
		n--
		out = append([]byte{byte('A' + (n % 26))}, out...)
		n /= 26
	}
	return string(out)
}

func renderAuditXLSX(rc auditReportContext) ([]byte, error) {
	sheets := buildAuditSheets(rc)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	addFile := func(name, content string) error {
		w, err := zw.Create(name)
		if err != nil {
			return err
		}
		_, err = w.Write([]byte(content))
		return err
	}

	var ctOverrides strings.Builder
	var wbSheets strings.Builder
	var wbRels strings.Builder
	for i, sh := range sheets {
		n := i + 1
		fmt.Fprintf(&ctOverrides, `<Override PartName="/xl/worksheets/sheet%d.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>`, n)
		fmt.Fprintf(&wbSheets, `<sheet name="%s" sheetId="%d" r:id="rId%d"/>`, xmlEsc(sh.name), n, n+1)
		fmt.Fprintf(&wbRels, `<Relationship Id="rId%d" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet%d.xml"/>`, n+1, n)
	}

	contentTypes := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
		`<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">` +
		`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>` +
		`<Default Extension="xml" ContentType="application/xml"/>` +
		`<Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>` +
		`<Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/>` +
		ctOverrides.String() + `</Types>`
	if err := addFile("[Content_Types].xml", contentTypes); err != nil {
		return nil, err
	}

	rootRels := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
		`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
		`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/>` +
		`</Relationships>`
	if err := addFile("_rels/.rels", rootRels); err != nil {
		return nil, err
	}

	workbook := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
		`<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">` +
		`<sheets>` + wbSheets.String() + `</sheets></workbook>`
	if err := addFile("xl/workbook.xml", workbook); err != nil {
		return nil, err
	}

	workbookRels := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
		`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
		`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/>` +
		wbRels.String() + `</Relationships>`
	if err := addFile("xl/_rels/workbook.xml.rels", workbookRels); err != nil {
		return nil, err
	}

	if err := addFile("xl/styles.xml", xlsxStylesXML()); err != nil {
		return nil, err
	}

	for i, sh := range sheets {
		if err := addFile(fmt.Sprintf("xl/worksheets/sheet%d.xml", i+1), renderXLSXWorksheet(sh)); err != nil {
			return nil, err
		}
	}

	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func xlsxStylesXML() string {
	// Fonts: 0=default, 1=title white, 2=subtitle gray, 3=section blue bold, 4=hdr white bold, 5=bold, 6=mono, 7=high, 8=med, 9=low, 10=info
	fonts := `<fonts count="11">` +
		`<font><sz val="9"/><name val="Calibri"/></font>` +
		`<font><b/><sz val="13"/><color rgb="FFFFFFFF"/><name val="Calibri"/></font>` +
		`<font><sz val="9"/><color rgb="FF525252"/><name val="Calibri"/></font>` +
		`<font><b/><sz val="10"/><color rgb="FF0F62FE"/><name val="Calibri"/></font>` +
		`<font><b/><sz val="9"/><color rgb="FFFFFFFF"/><name val="Calibri"/></font>` +
		`<font><b/><sz val="9"/><color rgb="FF161616"/><name val="Calibri"/></font>` +
		`<font><sz val="8"/><name val="Consolas"/></font>` +
		`<font><b/><sz val="9"/><color rgb="FFDA1E28"/><name val="Calibri"/></font>` +
		`<font><b/><sz val="9"/><color rgb="FF8A5A00"/><name val="Calibri"/></font>` +
		`<font><b/><sz val="9"/><color rgb="FF0F62FE"/><name val="Calibri"/></font>` +
		`<font><b/><sz val="9"/><color rgb="FF525252"/><name val="Calibri"/></font>` +
		`</fonts>`
	// Fills: 0=none, 1=gray125, 2=carbon dark, 3=hdr light, 4=zebra, 5=meta key, 6=subtitle
	fills := `<fills count="7">` +
		`<fill><patternFill patternType="none"/></fill>` +
		`<fill><patternFill patternType="gray125"/></fill>` +
		`<fill><patternFill patternType="solid"><fgColor rgb="FF161616"/></patternFill></fill>` +
		`<fill><patternFill patternType="solid"><fgColor rgb="FFE8EBF0"/></patternFill></fill>` +
		`<fill><patternFill patternType="solid"><fgColor rgb="FFF4F6F9"/></patternFill></fill>` +
		`<fill><patternFill patternType="solid"><fgColor rgb="FFEEF0F4"/></patternFill></fill>` +
		`<fill><patternFill patternType="solid"><fgColor rgb="FFF4F4F4"/></patternFill></fill>` +
		`</fills>`
	// Borders: 0=none, 1=thin subtle, 2=bottom line
	borders := `<borders count="3">` +
		`<border><left/><right/><top/><bottom/><diagonal/></border>` +
		`<border><left/><right/><top/><bottom style="thin"><color rgb="FFDDE1E6"/></bottom><diagonal/></border>` +
		`<border><left/><right/><top/><bottom style="medium"><color rgb="FF525252"/></bottom><diagonal/></border>` +
		`</borders>`
	// numFmt 10 = 0.00%
	// cellXfs indices match st* constants exactly.
	xfs := `<cellXfs count="17">` +
		`<xf numFmtId="0" fontId="0" fillId="0" borderId="1" applyAlignment="1"><alignment vertical="center" wrapText="1"/></xf>` +               // 0 default
		`<xf numFmtId="0" fontId="1" fillId="2" borderId="0" applyAlignment="1"><alignment vertical="center"/></xf>` +                            // 1 title
		`<xf numFmtId="0" fontId="2" fillId="6" borderId="1" applyAlignment="1"><alignment vertical="center"/></xf>` +                            // 2 subtitle
		`<xf numFmtId="0" fontId="3" fillId="0" borderId="1" applyAlignment="1"><alignment vertical="center"/></xf>` +                            // 3 section
		`<xf numFmtId="0" fontId="4" fillId="2" borderId="1" applyAlignment="1"><alignment vertical="center" wrapText="1"/></xf>` +               // 4 headerDark
		`<xf numFmtId="0" fontId="5" fillId="3" borderId="1" applyAlignment="1"><alignment vertical="center" wrapText="1"/></xf>` +               // 5 headerLight
		`<xf numFmtId="0" fontId="5" fillId="5" borderId="1" applyAlignment="1"><alignment vertical="center"/></xf>` +                            // 6 metaKey
		`<xf numFmtId="0" fontId="0" fillId="4" borderId="1" applyAlignment="1"><alignment vertical="center" wrapText="1"/></xf>` +               // 7 zebra
		`<xf numFmtId="0" fontId="7" fillId="0" borderId="1" applyAlignment="1"><alignment vertical="center" horizontal="center"/></xf>` +        // 8 high
		`<xf numFmtId="0" fontId="8" fillId="0" borderId="1" applyAlignment="1"><alignment vertical="center" horizontal="center"/></xf>` +        // 9 med
		`<xf numFmtId="0" fontId="9" fillId="0" borderId="1" applyAlignment="1"><alignment vertical="center" horizontal="center"/></xf>` +        // 10 low
		`<xf numFmtId="0" fontId="10" fillId="0" borderId="1" applyAlignment="1"><alignment vertical="center" horizontal="center"/></xf>` +       // 11 info
		`<xf numFmtId="0" fontId="6" fillId="0" borderId="1" applyAlignment="1"><alignment vertical="center" wrapText="1"/></xf>` +               // 12 mono
		`<xf numFmtId="0" fontId="6" fillId="4" borderId="1" applyAlignment="1"><alignment vertical="center" wrapText="1"/></xf>` +               // 13 monoZebra
		`<xf numFmtId="10" fontId="0" fillId="0" borderId="1" applyNumberFormat="1" applyAlignment="1"><alignment vertical="center"/></xf>` +     // 14 pct
		`<xf numFmtId="10" fontId="0" fillId="4" borderId="1" applyNumberFormat="1" applyAlignment="1"><alignment vertical="center"/></xf>` +     // 15 pctZebra
		`<xf numFmtId="0" fontId="0" fillId="0" borderId="2" applyAlignment="1"><alignment vertical="bottom"/></xf>` +                            // 16 signLine
		`</cellXfs>`

	return `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
		`<styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">` +
		fonts + fills + borders +
		`<cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs>` +
		xfs + `</styleSheet>`
}

func renderXLSXWorksheet(sh auditSheet) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`)
	b.WriteString(`<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">`)
	if sh.freezeRow1 {
		b.WriteString(`<sheetViews><sheetView workbookViewId="0"><pane ySplit="1" topLeftCell="A2" activePane="bottomLeft" state="frozen"/></sheetView></sheetViews>`)
	}
	if len(sh.colWidths) > 0 {
		b.WriteString(`<cols>`)
		for i, w := range sh.colWidths {
			fmt.Fprintf(&b, `<col min="%d" max="%d" width="%.1f" customWidth="1"/>`, i+1, i+1, w)
		}
		b.WriteString(`</cols>`)
	}
	b.WriteString(`<sheetData>`)
	var merges []string
	for ri, row := range sh.rows {
		rn := ri + 1
		if row.height > 0 {
			fmt.Fprintf(&b, `<row r="%d" ht="%.1f" customHeight="1">`, rn, row.height)
		} else {
			fmt.Fprintf(&b, `<row r="%d">`, rn)
		}
		for ci, c := range row.cells {
			ref := fmt.Sprintf("%s%d", xlsxColName(ci), rn)
			if c.colSpan > 1 {
				endRef := fmt.Sprintf("%s%d", xlsxColName(ci+c.colSpan-1), rn)
				merges = append(merges, fmt.Sprintf(`<mergeCell ref="%s:%s"/>`, ref, endRef))
			}
			if c.isNum {
				fmt.Fprintf(&b, `<c r="%s" s="%d"><v>%s</v></c>`, ref, c.style, strconv.FormatFloat(c.num, 'f', -1, 64))
			} else {
				// inlineStr keeps cell text strictly literal (immune to Excel formula injection).
				fmt.Fprintf(&b, `<c r="%s" s="%d" t="inlineStr"><is><t xml:space="preserve">%s</t></is></c>`, ref, c.style, xmlEsc(c.text))
			}
		}
		b.WriteString(`</row>`)
	}
	b.WriteString(`</sheetData>`)
	if len(merges) > 0 {
		fmt.Fprintf(&b, `<mergeCells count="%d">%s</mergeCells>`, len(merges), strings.Join(merges, ""))
	}
	if sh.autoFilter && len(sh.colWidths) > 0 && len(sh.rows) > 0 {
		fmt.Fprintf(&b, `<autoFilter ref="A1:%s%d"/>`, xlsxColName(len(sh.colWidths)-1), len(sh.rows))
	}
	b.WriteString(`<pageSetup paperSize="9" orientation="landscape" fitToWidth="1" fitToHeight="0"/>`)
	b.WriteString(`</worksheet>`)
	return b.String()
}

func renderAuditODS(rc auditReportContext) ([]byte, error) {
	sheets := buildAuditSheets(rc)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	// Per OpenDocument packaging rules, mimetype must be the first uncompressed entry
	// with no data descriptor (flag bit 3 = 0), so write it via CreateRaw with exact CRC/sizes.
	mimeBytes := []byte("application/vnd.oasis.opendocument.spreadsheet")
	mh := &zip.FileHeader{
		Name:               "mimetype",
		Method:             zip.Store,
		Flags:              0,
		CRC32:              crc32.ChecksumIEEE(mimeBytes),
		CompressedSize64:   uint64(len(mimeBytes)),
		UncompressedSize64: uint64(len(mimeBytes)),
	}
	mw, err := zw.CreateRaw(mh)
	if err != nil {
		return nil, err
	}
	if _, err := mw.Write(mimeBytes); err != nil {
		return nil, err
	}

	addFile := func(name, content string) error {
		w, err := zw.Create(name)
		if err != nil {
			return err
		}
		_, err = w.Write([]byte(content))
		return err
	}

	manifest := `<?xml version="1.0" encoding="UTF-8"?>` +
		`<manifest:manifest xmlns:manifest="urn:oasis:names:tc:opendocument:xmlns:manifest:1.0" manifest:version="1.2">` +
		`<manifest:file-entry manifest:full-path="/" manifest:version="1.2" manifest:media-type="application/vnd.oasis.opendocument.spreadsheet"/>` +
		`<manifest:file-entry manifest:full-path="content.xml" manifest:media-type="text/xml"/>` +
		`<manifest:file-entry manifest:full-path="styles.xml" manifest:media-type="text/xml"/>` +
		`<manifest:file-entry manifest:full-path="meta.xml" manifest:media-type="text/xml"/>` +
		`</manifest:manifest>`
	if err := addFile("META-INF/manifest.xml", manifest); err != nil {
		return nil, err
	}

	title := "ISO/IEC 27001:2022 Audit Report"
	if strings.EqualFold(rc.Lang, "es") {
		title = "Informe de Auditoría ISO/IEC 27001:2022"
	}
	meta := `<?xml version="1.0" encoding="UTF-8"?>` +
		`<office:document-meta xmlns:office="urn:oasis:names:tc:opendocument:xmlns:office:1.0" ` +
		`xmlns:meta="urn:oasis:names:tc:opendocument:xmlns:meta:1.0" ` +
		`xmlns:dc="http://purl.org/dc/elements/1.1/" office:version="1.2">` +
		`<office:meta>` +
		fmt.Sprintf(`<dc:title>%s</dc:title>`, xmlEsc(title)) +
		fmt.Sprintf(`<dc:creator>%s</dc:creator>`, xmlEsc(rc.GeneratedBy)) +
		fmt.Sprintf(`<dc:date>%s</dc:date>`, rc.GeneratedAt.UTC().Format(time.RFC3339)) +
		fmt.Sprintf(`<dc:description>Report ID: %s | SHA-256: %s</dc:description>`, xmlEsc(rc.ReportID), xmlEsc(rc.PayloadSHA256)) +
		`</office:meta></office:document-meta>`
	if err := addFile("meta.xml", meta); err != nil {
		return nil, err
	}

	styles := `<?xml version="1.0" encoding="UTF-8"?>` +
		`<office:document-styles xmlns:office="urn:oasis:names:tc:opendocument:xmlns:office:1.0" ` +
		`xmlns:style="urn:oasis:names:tc:opendocument:xmlns:style:1.0" ` +
		`xmlns:fo="urn:oasis:names:tc:opendocument:xmlns:xsl-fo-compatible:1.0" office:version="1.2">` +
		`<office:automatic-styles>` +
		`<style:page-layout style:name="pm1"><style:page-layout-properties fo:page-width="29.7cm" fo:page-height="21cm" style:print-orientation="landscape" fo:margin="1cm"/></style:page-layout>` +
		`</office:automatic-styles>` +
		`<office:master-styles><style:master-page style:name="Default" style:page-layout-name="pm1"/></office:master-styles>` +
		`</office:document-styles>`
	if err := addFile("styles.xml", styles); err != nil {
		return nil, err
	}

	if err := addFile("content.xml", renderODSContentXML(sheets)); err != nil {
		return nil, err
	}

	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func odsStyleName(st int) string {
	switch st {
	case stTitle:
		return "ceTitle"
	case stSubtitle:
		return "ceSub"
	case stSection:
		return "ceSec"
	case stHeaderDark:
		return "ceHdrD"
	case stHeaderLight:
		return "ceHdrL"
	case stMetaKey:
		return "ceKey"
	case stZebra:
		return "ceZeb"
	case stImpactHigh:
		return "ceHigh"
	case stImpactMed:
		return "ceMed"
	case stImpactLow:
		return "ceLow"
	case stImpactInfo:
		return "ceInfo"
	case stMono:
		return "ceMono"
	case stMonoZebra:
		return "ceMonoZ"
	case stPercent:
		return "cePct"
	case stPercentZebra:
		return "cePctZ"
	case stSignLine:
		return "ceSign"
	default:
		return "ceDef"
	}
}

func renderODSContentXML(sheets []auditSheet) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>`)
	b.WriteString(`<office:document-content xmlns:office="urn:oasis:names:tc:opendocument:xmlns:office:1.0" `)
	b.WriteString(`xmlns:table="urn:oasis:names:tc:opendocument:xmlns:table:1.0" `)
	b.WriteString(`xmlns:text="urn:oasis:names:tc:opendocument:xmlns:text:1.0" `)
	b.WriteString(`xmlns:style="urn:oasis:names:tc:opendocument:xmlns:style:1.0" `)
	b.WriteString(`xmlns:fo="urn:oasis:names:tc:opendocument:xmlns:xsl-fo-compatible:1.0" `)
	b.WriteString(`xmlns:number="urn:oasis:names:tc:opendocument:xmlns:datastyle:1.0" office:version="1.2">`)
	b.WriteString(`<office:automatic-styles>`)
	b.WriteString(`<number:percentage-style style:name="Npct"><number:number number:decimal-places="1" number:min-integer-digits="1"/><number:text>%</number:text></number:percentage-style>`)
	b.WriteString(`<style:style style:name="ceDef" style:family="table-cell"><style:table-cell-properties fo:border-bottom="0.5pt solid #dde1e6" fo:padding="2pt" style:vertical-align="middle"/><style:text-properties fo:font-size="9pt"/></style:style>`)
	b.WriteString(`<style:style style:name="ceZeb" style:family="table-cell"><style:table-cell-properties fo:background-color="#f4f6f9" fo:border-bottom="0.5pt solid #dde1e6" fo:padding="2pt" style:vertical-align="middle"/><style:text-properties fo:font-size="9pt"/></style:style>`)
	b.WriteString(`<style:style style:name="ceTitle" style:family="table-cell"><style:table-cell-properties fo:background-color="#161616" fo:padding="4pt" style:vertical-align="middle"/><style:text-properties fo:color="#ffffff" fo:font-weight="bold" fo:font-size="13pt"/></style:style>`)
	b.WriteString(`<style:style style:name="ceSub" style:family="table-cell"><style:table-cell-properties fo:background-color="#f4f4f4" fo:border-bottom="0.5pt solid #dde1e6" fo:padding="2pt"/><style:text-properties fo:color="#525252" fo:font-size="9pt"/></style:style>`)
	b.WriteString(`<style:style style:name="ceSec" style:family="table-cell"><style:table-cell-properties fo:padding="2pt"/><style:text-properties fo:color="#0f62fe" fo:font-weight="bold" fo:font-size="10pt"/></style:style>`)
	b.WriteString(`<style:style style:name="ceHdrD" style:family="table-cell"><style:table-cell-properties fo:background-color="#161616" fo:padding="3pt" style:vertical-align="middle"/><style:text-properties fo:color="#ffffff" fo:font-weight="bold" fo:font-size="9pt"/></style:style>`)
	b.WriteString(`<style:style style:name="ceHdrL" style:family="table-cell"><style:table-cell-properties fo:background-color="#e8ebf0" fo:border-bottom="0.5pt solid #dde1e6" fo:padding="3pt"/><style:text-properties fo:color="#161616" fo:font-weight="bold" fo:font-size="9pt"/></style:style>`)
	b.WriteString(`<style:style style:name="ceKey" style:family="table-cell"><style:table-cell-properties fo:background-color="#eef0f4" fo:border-bottom="0.5pt solid #dde1e6" fo:padding="2pt"/><style:text-properties fo:font-weight="bold" fo:font-size="9pt"/></style:style>`)
	b.WriteString(`<style:style style:name="ceHigh" style:family="table-cell"><style:table-cell-properties fo:border-bottom="0.5pt solid #dde1e6" fo:padding="2pt"/><style:text-properties fo:color="#da1e28" fo:font-weight="bold" fo:font-size="9pt"/></style:style>`)
	b.WriteString(`<style:style style:name="ceMed" style:family="table-cell"><style:table-cell-properties fo:border-bottom="0.5pt solid #dde1e6" fo:padding="2pt"/><style:text-properties fo:color="#8a5a00" fo:font-weight="bold" fo:font-size="9pt"/></style:style>`)
	b.WriteString(`<style:style style:name="ceLow" style:family="table-cell"><style:table-cell-properties fo:border-bottom="0.5pt solid #dde1e6" fo:padding="2pt"/><style:text-properties fo:color="#0f62fe" fo:font-weight="bold" fo:font-size="9pt"/></style:style>`)
	b.WriteString(`<style:style style:name="ceInfo" style:family="table-cell"><style:table-cell-properties fo:border-bottom="0.5pt solid #dde1e6" fo:padding="2pt"/><style:text-properties fo:color="#525252" fo:font-weight="bold" fo:font-size="9pt"/></style:style>`)
	b.WriteString(`<style:style style:name="ceMono" style:family="table-cell"><style:table-cell-properties fo:border-bottom="0.5pt solid #dde1e6" fo:padding="2pt" fo:wrap-option="wrap"/><style:text-properties style:font-name="Courier New" fo:font-size="8pt"/></style:style>`)
	b.WriteString(`<style:style style:name="ceMonoZ" style:family="table-cell"><style:table-cell-properties fo:background-color="#f4f6f9" fo:border-bottom="0.5pt solid #dde1e6" fo:padding="2pt" fo:wrap-option="wrap"/><style:text-properties style:font-name="Courier New" fo:font-size="8pt"/></style:style>`)
	b.WriteString(`<style:style style:name="cePct" style:family="table-cell" style:data-style-name="Npct"><style:table-cell-properties fo:border-bottom="0.5pt solid #dde1e6" fo:padding="2pt"/><style:text-properties fo:font-size="9pt"/></style:style>`)
	b.WriteString(`<style:style style:name="cePctZ" style:family="table-cell" style:data-style-name="Npct"><style:table-cell-properties fo:background-color="#f4f6f9" fo:border-bottom="0.5pt solid #dde1e6" fo:padding="2pt"/><style:text-properties fo:font-size="9pt"/></style:style>`)
	b.WriteString(`<style:style style:name="ceSign" style:family="table-cell"><style:table-cell-properties fo:border-bottom="1pt solid #525252" fo:padding="4pt"/></style:style>`)
	for si, sh := range sheets {
		for ci, w := range sh.colWidths {
			cm := w * 0.21
			if cm < 1.8 {
				cm = 1.8
			}
			fmt.Fprintf(&b, `<style:style style:name="co%d_%d" style:family="table-column"><style:table-column-properties style:column-width="%.2fcm"/></style:style>`, si, ci, cm)
		}
	}
	b.WriteString(`</office:automatic-styles><office:body><office:spreadsheet>`)
	for si, sh := range sheets {
		fmt.Fprintf(&b, `<table:table table:name="%s">`, xmlEsc(sh.name))
		for ci := range sh.colWidths {
			fmt.Fprintf(&b, `<table:table-column table:style-name="co%d_%d"/>`, si, ci)
		}
		for _, row := range sh.rows {
			b.WriteString(`<table:table-row>`)
			skip := 0
			for _, c := range row.cells {
				if skip > 0 {
					b.WriteString(`<table:covered-table-cell/>`)
					skip--
					continue
				}
				sn := odsStyleName(c.style)
				spanAttr := ""
				if c.colSpan > 1 {
					spanAttr = fmt.Sprintf(` table:number-columns-spanned="%d"`, c.colSpan)
					skip = c.colSpan - 1
				}
				if c.isNum {
					fmt.Fprintf(&b, `<table:table-cell table:style-name="%s"%s office:value-type="float" office:value="%s"><text:p>%s</text:p></table:table-cell>`,
						sn, spanAttr, strconv.FormatFloat(c.num, 'f', -1, 64), strconv.FormatFloat(c.num, 'f', -1, 64))
				} else {
					fmt.Fprintf(&b, `<table:table-cell table:style-name="%s"%s office:value-type="string"><text:p>%s</text:p></table:table-cell>`,
						sn, spanAttr, xmlEsc(c.text))
				}
			}
			b.WriteString(`</table:table-row>`)
		}
		b.WriteString(`</table:table>`)
	}
	b.WriteString(`</office:spreadsheet></office:body></office:document-content>`)
	return b.String()
}
