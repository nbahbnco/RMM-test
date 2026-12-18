package extinv

import (
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"testing"
)

func TestCleanSerial(t *testing.T) {
	for _, junk := range []string{"", "To be filled by O.E.M.", "Default string", "System Serial Number", "0000000000", "N/A"} {
		if got := CleanSerial(junk); got != "" {
			t.Fatalf("CleanSerial(%q) = %q, want empty", junk, got)
		}
	}
	if got := CleanSerial("  5CG1234ABC  "); got != "5CG1234ABC" {
		t.Fatalf("CleanSerial valid = %q, want 5CG1234ABC", got)
	}
}

func TestParseGLPIJSON(t *testing.T) {
	sample := []byte(`{
		"action": "inventory",
		"deviceid": "WS-FIN-01-2026-12-19-00-00-01",
		"itemtype": "Computer",
		"content": {
			"versionclient": "GLPI-Agent_v1.11",
			"hardware": {
				"name": "WS-FIN-01",
				"workgroup": "corp.local",
				"lastloggeduser": "jdoe",
				"memory": 32768,
				"ipaddr": "10.0.10.55"
			},
			"bios": {
				"smanufacturer": "Lenovo",
				"smodel": "ThinkPad T14 Gen 4",
				"ssn": "PF4ABCD1",
				"bversion": "N3QET45W",
				"bdate": "2025-05-01"
			},
			"operatingsystem": {
				"full_name": "Microsoft Windows 11 Pro",
				"version": "24H2",
				"arch": "64-bit"
			},
			"cpus": [{"name": "Intel Core i7-1365U", "core": 10, "thread": 12}],
			"memories": [
				{"numslots": "DIMM 0", "capacity": 16384, "type": "DDR5", "speed": 4800, "serialnumber": "AA11"},
				{"numslots": "DIMM 1", "capacity": 16384, "type": "DDR5", "speed": 4800, "serialnumber": "BB22"}
			],
			"monitors": [{"caption": "DELL U2723QE", "manufacturer": "DEL", "serial": "CN0ABC"}],
			"storages": [{"name": "NVMe Samsung", "model": "PM9A1", "serialnumber": "S64X", "disksize": 512110, "interface": "NVMe"}],
			"batteries": [{"name": "LNV-BAT", "capacity": 52500, "real_capacity": 47250}],
			"printers": [{"name": "HP LaserJet M404", "port": "IP_10.0.10.200", "network": true}],
			"networks": [{"description": "Intel Wi-Fi 6E", "macaddr": "AA:BB:CC:DD:EE:FF", "ipaddress": "10.0.10.55", "status": "up"}],
			"softwares": [{"name": "7-Zip", "version": "26.06", "publisher": "Igor Pavlov"}]
		}
	}`)

	action, asset, err := ParseGLPIJSON(sample)
	if err != nil {
		t.Fatalf("ParseGLPIJSON: %v", err)
	}
	if action != "inventory" || asset == nil {
		t.Fatalf("unexpected action=%q asset=%v", action, asset)
	}
	if asset.Manufacturer != "Lenovo" || asset.SerialNumber != "PF4ABCD1" || asset.RAMMB != 32768 {
		t.Fatalf("unexpected summary: %+v", asset)
	}
	if len(asset.Details.Memories) != 2 || len(asset.Details.Monitors) != 1 || len(asset.Details.Storages) != 1 || len(asset.Details.Printers) != 1 || len(asset.Details.Software) != 1 {
		t.Fatalf("missing rich sections: %+v", asset.Details)
	}
	if asset.Details.Batteries[0].HealthPct != 90 {
		t.Fatalf("battery health = %v, want 90", asset.Details.Batteries[0].HealthPct)
	}

	// Non-inventory contact action returns nil asset
	act, a2, err := ParseGLPIJSON([]byte(`{"action":"contact","deviceid":"d1"}`))
	if err != nil || act != "contact" || a2 != nil {
		t.Fatalf("contact action got (%q, %v, %v)", act, a2, err)
	}
}

func TestParseOCSXMLAndCompression(t *testing.T) {
	prologXML := []byte(`<?xml version="1.0" encoding="UTF-8"?><REQUEST><DEVICEID>SRV-01-2026</DEVICEID><QUERY>PROLOG</QUERY></REQUEST>`)
	q, asset, err := ParseOCSXML(prologXML)
	if err != nil || q != "PROLOG" || asset != nil {
		t.Fatalf("PROLOG got (%q, %v, %v)", q, asset, err)
	}

	invXML := []byte(`<?xml version="1.0" encoding="UTF-8"?>
<REQUEST>
  <DEVICEID>LAP-09-2026</DEVICEID>
  <QUERY>INVENTORY</QUERY>
  <CONTENT>
    <HARDWARE>
      <NAME>LAP-09</NAME>
      <WORKGROUP>home.arpa</WORKGROUP>
      <LASTLOGGEDUSER>alice</LASTLOGGEDUSER>
      <OSNAME>Ubuntu 24.04 LTS</OSNAME>
      <OSVERSION>24.04</OSVERSION>
      <MEMORY>16384</MEMORY>
      <IPADDR>192.168.1.42</IPADDR>
      <USERAGENT>OCS-NG_unified_unix_agent_v2.10.2</USERAGENT>
    </HARDWARE>
    <BIOS>
      <SMANUFACTURER>Dell Inc.</SMANUFACTURER>
      <SMODEL>Latitude 5440</SMODEL>
      <SSN>To be filled by O.E.M.</SSN>
      <BVERSION>1.14.0</BVERSION>
    </BIOS>
    <CPUS><NAME>i5-1345U</NAME><CORES>10</CORES><LOGICAL_CPUS>12</LOGICAL_CPUS></CPUS>
    <MONITORS><CAPTION>LG UltraFine</CAPTION><MANUFACTURER>GSM</MANUFACTURER><SERIAL>LG9988</SERIAL></MONITORS>
    <STORAGES><NAME>nvme0n1</NAME><MODEL>KIOXIA KBG50</MODEL><SERIALNUMBER>KX123</SERIALNUMBER><DISKSIZE>256060 MB</DISKSIZE></STORAGES>
    <BATTERIES><NAME>DELL-BAT</NAME><DESIGNCAPACITY>54000</DESIGNCAPACITY><REALCAPACITY>43200</REALCAPACITY></BATTERIES>
    <NETWORKS><DESCRIPTION>eth0</DESCRIPTION><MACADDR>00:11:22:33:44:55</MACADDR><IPADDRESS>192.168.1.42</IPADDRESS></NETWORKS>
    <SOFTWARES><NAME>curl</NAME><VERSION>8.5.0</VERSION><PUBLISHER>Debian</PUBLISHER></SOFTWARES>
  </CONTENT>
</REQUEST>`)

	// Test zlib decompression path (native OCS agent transport)
	var zbuf bytes.Buffer
	zw := zlib.NewWriter(&zbuf)
	_, _ = zw.Write(invXML)
	_ = zw.Close()

	rawZ, err := DecompressPayload(zbuf.Bytes(), "", "application/x-compress-zlib")
	if err != nil {
		t.Fatalf("zlib decompress: %v", err)
	}
	q, asset, err = ParseOCSXML(rawZ)
	if err != nil || q != "INVENTORY" || asset == nil {
		t.Fatalf("ParseOCSXML inventory: (%q, %v, %v)", q, asset, err)
	}
	if asset.SerialNumber != "" {
		t.Fatalf("expected junk OEM serial to be stripped, got %q", asset.SerialNumber)
	}
	if asset.Hostname != "LAP-09" || asset.Details.Storages[0].SizeMB != 256060 || asset.Details.Batteries[0].HealthPct != 80 {
		t.Fatalf("unexpected OCS parsed asset: %+v", asset)
	}

	// Test gzip decompression path
	var gbuf bytes.Buffer
	gw := gzip.NewWriter(&gbuf)
	_, _ = gw.Write(prologXML)
	_ = gw.Close()
	rawG, err := DecompressPayload(gbuf.Bytes(), "gzip", "application/xml")
	if err != nil || !bytes.Contains(rawG, []byte("PROLOG")) {
		t.Fatalf("gzip decompress failed: %v", err)
	}
}
