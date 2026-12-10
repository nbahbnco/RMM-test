package admx

import (
	"encoding/binary"
	"testing"
	"unicode/utf16"
)

func TestParseRegFileV5AllTypes(t *testing.T) {
	input := `Windows Registry Editor Version 5.00

; Comment line
[HKEY_LOCAL_MACHINE\SOFTWARE\Contoso\App]
@="Default String"
"InstallPath"="C:\\Program Files\\Contoso"
"Enabled"=dword:00000001
"BigCounter"=hex(b):0a,00,00,00,00,00,00,00
"ExpandPath"=hex(2):25,00,50,00,41,00,54,00,48,00,25,00,00,00
"Lines"=hex(7):61,00,00,00,\
  62,00,00,00,00,00
"RawBytes"=hex:de,ad,be,ef
"OldValue"=-

[HKEY_CURRENT_USER\Software\Contoso\EmptyKey]

[-HKEY_LOCAL_MACHINE\SOFTWARE\Contoso\Obsolete]
`
	ops, err := ParseRegFile([]byte(input))
	if err != nil {
		t.Fatalf("ParseRegFile failed: %v", err)
	}
	if len(ops) != 10 {
		t.Fatalf("expected 10 operations, got %d: %+v", len(ops), ops)
	}

	if ops[0].Action != "set_value" || ops[0].ValueName != "" || ops[0].Value != "Default String" {
		t.Fatalf("unexpected default value op: %+v", ops[0])
	}
	if ops[1].ValueName != "InstallPath" || ops[1].Value != `C:\Program Files\Contoso` {
		t.Fatalf("unexpected escaped string op: %+v", ops[1])
	}
	if ops[2].ValueType != "REG_DWORD" || ops[2].Value != "1" {
		t.Fatalf("unexpected dword op: %+v", ops[2])
	}
	if ops[3].ValueType != "REG_QWORD" || ops[3].Value != "10" {
		t.Fatalf("unexpected qword op: %+v", ops[3])
	}
	if ops[4].ValueType != "REG_EXPAND_SZ" || ops[4].Value != "%PATH%" {
		t.Fatalf("unexpected expand_sz op: %+v", ops[4])
	}
	if ops[5].ValueType != "REG_MULTI_SZ" || len(ops[5].MultiValues) != 2 || ops[5].MultiValues[0] != "a" || ops[5].MultiValues[1] != "b" {
		t.Fatalf("unexpected multi_sz op: %+v", ops[5])
	}
	if ops[6].ValueType != "REG_BINARY" || ops[6].Value != "deadbeef" {
		t.Fatalf("unexpected binary op: %+v", ops[6])
	}
	if ops[7].Action != "delete_value" || ops[7].ValueName != "OldValue" {
		t.Fatalf("unexpected delete_value op: %+v", ops[7])
	}
	if ops[8].Action != "create_key" || ops[8].Hive != "HKCU" || ops[8].KeyPath != `Software\Contoso\EmptyKey` {
		t.Fatalf("unexpected create_key op: %+v", ops[8])
	}
	if ops[9].Action != "delete_key" || ops[9].Hive != "HKLM" || ops[9].KeyPath != `SOFTWARE\Contoso\Obsolete` {
		t.Fatalf("unexpected delete_key op: %+v", ops[9])
	}
}

func TestParseRegFileUTF16LEBOM(t *testing.T) {
	src := "Windows Registry Editor Version 5.00\r\n\r\n[HKEY_LOCAL_MACHINE\\SOFTWARE\\Test]\r\n\"Mode\"=dword:00000010\r\n"
	u16 := utf16.Encode([]rune(src))
	raw := make([]byte, 2+len(u16)*2)
	raw[0], raw[1] = 0xFF, 0xFE
	for i, c := range u16 {
		binary.LittleEndian.PutUint16(raw[2+i*2:], c)
	}
	ops, err := ParseRegFile(raw)
	if err != nil {
		t.Fatalf("UTF-16LE ParseRegFile failed: %v", err)
	}
	if len(ops) != 1 || ops[0].Value != "16" {
		t.Fatalf("unexpected UTF-16LE ops: %+v", ops)
	}
}
