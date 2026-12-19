package api

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"io"
	"strings"
	"testing"
)

func TestRenderAuditXLSX(t *testing.T) {
	rc := sampleAuditContext(12, "es")
	raw, err := renderAuditXLSX(rc)
	if err != nil {
		t.Fatalf("renderAuditXLSX: %v", err)
	}
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatalf("invalid xlsx zip: %v", err)
	}
	found := map[string][]byte{}
	for _, f := range zr.File {
		r, err := f.Open()
		if err != nil {
			t.Fatalf("open %s: %v", f.Name, err)
		}
		b, _ := io.ReadAll(r)
		_ = r.Close()
		found[f.Name] = b
		if strings.HasSuffix(f.Name, ".xml") || strings.HasSuffix(f.Name, ".rels") {
			dec := xml.NewDecoder(bytes.NewReader(b))
			for {
				if _, err := dec.Token(); err != nil {
					if err == io.EOF {
						break
					}
					t.Fatalf("invalid XML in %s: %v", f.Name, err)
				}
			}
		}
	}
	for _, req := range []string{
		"[Content_Types].xml",
		"_rels/.rels",
		"xl/workbook.xml",
		"xl/_rels/workbook.xml.rels",
		"xl/styles.xml",
		"xl/worksheets/sheet1.xml",
		"xl/worksheets/sheet2.xml",
		"xl/worksheets/sheet3.xml",
		"xl/worksheets/sheet4.xml",
	} {
		if _, ok := found[req]; !ok {
			t.Errorf("missing required XLSX entry: %s", req)
		}
	}
	wb := string(found["xl/workbook.xml"])
	if !strings.Contains(wb, "Resumen") || !strings.Contains(wb, "Accesos A.5.18") || !strings.Contains(wb, "Eventos") {
		t.Fatalf("unexpected workbook sheets: %s", wb)
	}
	s3 := string(found["xl/worksheets/sheet3.xml"])
	if !strings.Contains(s3, "Impacto") || strings.Contains(s3, "Severidad") {
		t.Fatalf("expected Impacto terminology in Events sheet")
	}
	if strings.Contains(s3, `"empty"`) || strings.Contains(s3, `"org_id"`) {
		t.Fatalf("empty/superfluous JSON fields leaked into XLSX")
	}
	if !strings.Contains(string(found["xl/worksheets/sheet1.xml"]), rc.PayloadSHA256) {
		t.Fatalf("missing payload SHA-256 in Summary sheet")
	}
}

func TestRenderAuditODS(t *testing.T) {
	rc := sampleAuditContext(12, "en")
	raw, err := renderAuditODS(rc)
	if err != nil {
		t.Fatalf("renderAuditODS: %v", err)
	}
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatalf("invalid ods zip: %v", err)
	}
	if len(zr.File) == 0 || zr.File[0].Name != "mimetype" || zr.File[0].Method != zip.Store || (zr.File[0].Flags&0x8) != 0 {
		t.Fatalf("ODS mimetype must be first uncompressed entry without data descriptor, got %+v", zr.File[0])
	}
	found := map[string][]byte{}
	for _, f := range zr.File {
		r, err := f.Open()
		if err != nil {
			t.Fatalf("open %s: %v", f.Name, err)
		}
		b, _ := io.ReadAll(r)
		_ = r.Close()
		found[f.Name] = b
		if strings.HasSuffix(f.Name, ".xml") {
			dec := xml.NewDecoder(bytes.NewReader(b))
			for {
				if _, err := dec.Token(); err != nil {
					if err == io.EOF {
						break
					}
					t.Fatalf("invalid XML in %s: %v", f.Name, err)
				}
			}
		}
	}
	if string(found["mimetype"]) != "application/vnd.oasis.opendocument.spreadsheet" {
		t.Fatalf("unexpected ODS mimetype: %q", string(found["mimetype"]))
	}
	content := string(found["content.xml"])
	if !strings.Contains(content, "Summary") || !strings.Contains(content, "Access Review A.5.18") || !strings.Contains(content, "Audit Events") {
		t.Fatalf("missing expected ODS sheets")
	}
	if !strings.Contains(content, rc.PayloadSHA256) {
		t.Fatalf("missing payload SHA-256 in ODS content.xml")
	}
	if strings.Contains(content, `"empty"`) || strings.Contains(content, `"org_id"`) {
		t.Fatalf("empty/superfluous JSON fields leaked into ODS")
	}
}
