# Module: `internal/agent/inventory` — telemetry, asset inventory & event watchlist

## Why this module exists

The console's dashboards (fleet CPU/RAM/disk heatmaps, "stopped automatic
services", "critical Event Log entries", hardware & software assets, security
posture: BitLocker/Defender/Firewall/SecureBoot/UAC/local admins/Entra-AD)
are worth nothing unless endpoints report them **cheaply, continuously, and
without melting the machine they describe**. This module draws the careful
line between what the agent samples natively every 30 s and what it scans
deeply every 6 hours — and it does the Windows-deep parts through one baked,
isolated PowerShell probe instead of dozens of ad-hoc queries.

## What it is

One package, three surfaces:

| Surface | Cadence | Cost |
|---|---|---|
| `Sampler.CollectTelemetry` | **30 s** (`docs/agent/client` loop) | native syscalls only + (≥90 s apart) one tiny event poll |
| `BackgroundInventory` | **6 h** (+8 s after connect if stale) | full scan, 90 s budget |
| `ExecuteScanJob` | on-demand (`inventory_scan` job, `invMu`-serialized with the timer) | same scan, live `[inventory] …` progress streamed |

The `Sampler` is **stateful between ticks** (`platformSamplerState`): CPU%
is a *delta* of `GetSystemTimes` idle/kernel/user counters — you cannot
compute it from one sample — and the event poll carries a
`lastEvtTime` cursor so each beat reports only *new* critical events.

## Telemetry (30 s path, deliberately native-only)

`GetSystemTimes` (CPU delta), `GlobalMemoryStatusEx` (RAM), fixed-disk
usage (`GetLogicalDriveStringsW`/`GetDriveTypeW`/`GetDiskFreeSpaceExW`,
`DRIVE_FIXED` only), `GetTickCount64` (uptime), and the **SCM natively**
(`x/sys/windows/svc/mgr`) for *automatic services that are currently
stopped* — the classic "something died" signal. No WMI, no subprocess on
the hot path.

The exception is the **event watchlist**, polled at most every 90 s via one
isolated `Get-WinEvent` for Levels 1–2 with a curated high-signal ID list —
`7031/7034` (service crashed), `6008` (unexpected shutdown), `1001`
(BugCheck), `41` (Kernel-Power dirty reboot), `7/11/55` (disk failures) —
10 per log max, messages squashed to 280 chars. Curated on purpose: a
generic "all errors" firehose would bury the signal and spam the DB.

## Full inventory (6 h / on-demand)

Split the same way: **Go-native first, one PS enrichment probe second.**

Native: RAM/uptime/disks/network addrs+MACs (`net` package), `RtlGetVersion`
OS build, **SecureBoot** (`SYSTEM\CurrentControlSet\Control\SecureBoot\
State\UEFISecureBootEnabled`), **UAC** (`EnableLUA`), **installed software**
(both 64-bit and WOW6432 `Uninstall` hives), **all services** via SCM.

Enrichment: one baked PS script (`windowsInventoryPS`, staged under
`%ProgramData%\RMMAgent\staging\rmm-inv-*`, executed via
`RunIsolatedCommand` like `docs/agent/winupdate`) returning one JSON blob:

- CIM hardware: `Win32_ComputerSystem/BIOS/Processor/OperatingSystem/
  SystemEnclosure` (chassis-type code → "Laptop"/"Tower"/… label);
- **BitLocker** per-volume via `Get-BitLockerVolume` (status+protection
  merged onto the native disk list);
- **Defender** (`Get-MpComputerStatus`) plus third-party AV reality via
  `root/SecurityCenter2\AntivirusProduct` (enabled flag means little if
  another AV registered);
- **Firewall** per-profile (`Get-NetFirewallProfile` domain/private/public);
- **Local Administrators** members via **SID `S-1-5-32-544`** — works on any
  OS display language (the group *name* doesn't);
- **Entra ID** join (`dsregcmd /status`) and **AD domain role** (standalone/
  member/DC mapping, forest DN, AD site, whether the AD module is available);
- recent critical/error **event log** snapshot (Levels 1–2, last 15/log) on
  full scans.

`mergePSInventory` folds the PS result into the native report; **a partial
PS failure downgrades to a warning line** — you still get hardware+software+
services even if Defender is unregistered. `normalizeReport` then replaces
nil slices with `[]` so the server never has to distinguish null-from-bug
and null-from-empty.

## Gotchas & notes

- The default 90 s scan timeout is generous because **CIM queries on sick
  WMI repositories hang**; the job-object kill path (`docs/agent/executor`)
  guarantees a hung probe never becomes a zombie process fleet-wide.
- Telemetry's `StoppedAutoServices` is computed every beat from SCM — cheap,
  and how "Print Spooler died an hour ago" reaches the dashboard without
  waiting 6 h.
- Everything the agent reports is a *point-in-time snapshot* keyed by
  `CollectedAt`/`TriggerJobID`; the server keeps last-known state
  (`docs/server/hub` + `docs/server/db` inventory tables).
- `inventory_other.go` provides reduced Unix parity (no CIM/Defender/etc.)
  for dev; the Windows path is the product surface.

## Deep Physical Hardware WMI / CIM Queries (24 h cached)

Instead of maintaining a separate GLPI/OCS parser/ingestion pipeline (removed after evaluation), deep physical asset discovery lives directly in `inventory_windows.go` (gated by `-IncludeDeepHW`) and `deep_hw.go`:

- **Execution frequency guard:** Never runs on the 30 s telemetry loop. On background 6 h inventory scans, results are cached in memory and persisted to `%ProgramData%\RMMAgent\deep_hw_cache.json` with a **24 h TTL** (`DeepHardwareCacheTTL`) — intermediate 6 h scans reuse the cached snapshot without re-querying WMI. Explicit on-demand `inventory_scan` jobs (`jobID != ""` or `IncludeDeepHardware: true`) always force a fresh capture.
- **Graceful degradation & serial hygiene:** Every namespace/class query is wrapped in `try { ... } catch {}` (missing Hyper-V role, desktops/VMs without batteries, headless Server Core without `WmiMonitorID` return empty arrays) and result sets are capped (50 printers/VMs, 60 PnP peripherals). `CleanSerial` strips bogus OEM placeholders (`"To be filled by O.E.M."`, `"Default string"`, `"System Serial Number"`, `"None"`, `"N/A"`, all-zero strings).

| Asset Category | WMI / CIM Class & Namespace | Key Fields to Collect |
|---|---|---|
| **RAM Modules (DIMMs)** | `Win32_PhysicalMemory`, `Win32_PhysicalMemoryArray` (`root/cimv2`) | `DeviceLocator`, `Capacity`, `ConfiguredClockSpeed`/`Speed`, `SMBIOSMemoryType`, `Manufacturer`, `SerialNumber`, `MemoryDevices` (for empty slot count) |
| **Physical Disks & SMART** | `MSFT_PhysicalDisk` (`root/Microsoft/Windows/Storage`), `Win32_DiskDrive` (`root/cimv2`) | `FriendlyName`/`Model`, `SerialNumber`, `FirmwareVersion`, `BusType`, `MediaType` (NVMe/SSD/HDD), `Size`, `HealthStatus`, `OperationalStatus` |
| **Monitors / Displays (EDID)** | `WmiMonitorID`, `WmiMonitorBasicDisplayParams` (`root/wmi`) | Decoded `ManufacturerName`, `UserFriendlyName`, `SerialNumberID`, `YearOfManufacture`, `WeekOfManufacture` |
| **Network Adapter Details** | `Win32_NetworkAdapterConfiguration` (`IPEnabled=True`), `MSFT_NetAdapter` (`root/StandardCimv2`) | `Description`, `MACAddress`, `IPAddress`, `IPSubnet`, `DefaultIPGateway`, `DNSServerSearchOrder`, `DHCPEnabled`, `LinkSpeed`, `Status` |
| **GPUs / Video Adapters** | `Win32_VideoController` (`root/cimv2`) | `Name`, `AdapterCompatibility`, `AdapterRAM`, `DriverVersion`, `CurrentHorizontalResolution` × `CurrentVerticalResolution` |
| **Laptop Batteries** | `Win32_Battery` (`root/cimv2`), `BatteryStaticData`, `BatteryFullChargedCapacity` (`root/wmi`) | `Name`, `Manufacturer`, `SerialNumber`, `Chemistry`, `DesignedCapacity`, `FullChargedCapacity`, wear/health % |
| **Printers** | `Win32_Printer` (`root/cimv2`) | `Name`, `DriverName`, `PortName`, `Network`, `Shared`, `ShareName`, `PrinterStatus` |
| **USB / Peripherals** | `Win32_PnPEntity` (`PNPClass IN ('USB','Monitor','DiskDrive')`) / `Win32_USBControllerDevice` | `Name`, `Manufacturer`, `DeviceID` (VID/PID extraction), `PNPClass`, `Status` |
| **Motherboard & BIOS Detail** | `Win32_BaseBoard`, `Win32_BIOS`, `Win32_SystemEnclosure` (`root/cimv2`) | `Product`, `SerialNumber`, `SMBIOSAssetTag`, `ReleaseDate`, `ChassisTypes` |
| **Local VMs / Hyper-V** | `Msvm_ComputerSystem` (`root/virtualization/v2`, when Hyper-V role is present) | `ElementName`, `EnabledState`, `Name` (VM GUID) |

## See also

`docs/agent/client` (the two loops + `invMu`), `docs/agent/winupdate`
(same staged-PS-runner pattern), `docs/server/api`/`docs/server/hub`
(ingestion), `docs/shared/protocol` (`TelemetryPayload`/
`InventoryReportPayload`).
