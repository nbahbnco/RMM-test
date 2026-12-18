package bitlocker

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/ivan/rmm/internal/server/ad"
)

const (
	ScanMarker = "RMM_BITLOCKER_SCAN_JSON="
)

// KeyProtectorInfo describes a BitLocker volume key protector (never includes the plaintext recovery password).
type KeyProtectorInfo struct {
	ID   string `json:"id"`
	Type string `json:"type"` // Tpm, RecoveryPassword, TpmPin, ExternalKey, etc.
}

// VolumeInfo captures detailed BitLocker status for a fixed volume.
type VolumeInfo struct {
	MountPoint           string             `json:"mount_point"`
	VolumeType           string             `json:"volume_type"`
	VolumeStatus         string             `json:"volume_status"`
	ProtectionStatus     string             `json:"protection_status"`
	EncryptionMethod     string             `json:"encryption_method"`
	EncryptionPercentage float64            `json:"encryption_percentage"`
	LockStatus           string             `json:"lock_status"`
	KeyProtectors        []KeyProtectorInfo `json:"key_protectors"`
}

// FVEPolicyState captures live HKLM:\SOFTWARE\Policies\Microsoft\FVE AD backup policy settings on an endpoint.
type FVEPolicyState struct {
	OSRecovery                     *int `json:"os_recovery,omitempty"`
	OSRecoveryPassword             *int `json:"os_recovery_password,omitempty"`
	OSActiveDirectoryBackup        *int `json:"os_ad_backup,omitempty"`
	OSRequireActiveDirectoryBackup *int `json:"os_require_ad_backup,omitempty"`
	OSActiveDirectoryInfoToStore   *int `json:"os_ad_info_to_store,omitempty"`
	EncryptionMethodWithXtsOs      *int `json:"encryption_method_xts_os,omitempty"`
}

// ScanOutput is emitted by BuildScanBitLockerScript and BuildSetupBitLockerScript.
type ScanOutput struct {
	ComputerName            string         `json:"computer_name"`
	DomainJoined            bool           `json:"domain_joined"`
	DomainName              string         `json:"domain_name"`
	TPMPresent              bool           `json:"tpm_present"`
	TPMReady                bool           `json:"tpm_ready"`
	TPMEnabled              bool           `json:"tpm_enabled"`
	TPMActivated            bool           `json:"tpm_activated"`
	ADBackupPolicyCompliant bool           `json:"ad_backup_policy_compliant"`
	FVEPolicy               FVEPolicyState `json:"fve_policy"`
	Volumes                 []VolumeInfo   `json:"volumes"`
	ActionNote              string         `json:"action_note,omitempty"`
	BackedUpToAD            bool           `json:"backed_up_to_ad,omitempty"`
	BackedUpProtectorIDs    []string       `json:"backed_up_protector_ids,omitempty"`
}

var reDrive = regexp.MustCompile(`^[A-Za-z]:$`)

func NormalizeMountPoint(mp string) (string, error) {
	mp = strings.TrimSpace(mp)
	if mp == "" {
		return "C:", nil
	}
	if len(mp) == 1 && ((mp[0] >= 'A' && mp[0] <= 'Z') || (mp[0] >= 'a' && mp[0] <= 'z')) {
		mp = strings.ToUpper(mp) + ":"
	}
	mp = strings.ToUpper(mp)
	if !reDrive.MatchString(mp) {
		return "", fmt.Errorf("invalid mount point %q (expected drive letter such as C:)", mp)
	}
	return mp, nil
}

func psQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

// psScanSnippet returns reusable PowerShell code that builds the ScanOutput object ($payload).
const psScanSnippet = `
$comp = $env:COMPUTERNAME
$cs = Get-CimInstance -ClassName Win32_ComputerSystem -ErrorAction SilentlyContinue
$domainJoined = $false
$domainName = ''
if ($cs) {
  $domainJoined = [bool]$cs.PartOfDomain
  $domainName = [string]$cs.Domain
}

$tpmPresent = $false; $tpmReady = $false; $tpmEnabled = $false; $tpmActivated = $false
try {
  $t = Get-Tpm -ErrorAction Stop
  $tpmPresent = [bool]$t.TpmPresent
  $tpmReady = [bool]$t.TpmReady
  $tpmEnabled = [bool]$t.TpmEnabled
  $tpmActivated = [bool]$t.TpmActivated
} catch {}

$fvePath = 'HKLM:\SOFTWARE\Policies\Microsoft\FVE'
$fve = [ordered]@{}
$adPolicyOk = $false
if (Test-Path $fvePath) {
  $p = Get-ItemProperty -Path $fvePath -ErrorAction SilentlyContinue
  if ($null -ne $p.OSRecovery) { $fve['os_recovery'] = [int]$p.OSRecovery }
  if ($null -ne $p.OSRecoveryPassword) { $fve['os_recovery_password'] = [int]$p.OSRecoveryPassword }
  if ($null -ne $p.OSActiveDirectoryBackup) { $fve['os_ad_backup'] = [int]$p.OSActiveDirectoryBackup }
  if ($null -ne $p.OSRequireActiveDirectoryBackup) { $fve['os_require_ad_backup'] = [int]$p.OSRequireActiveDirectoryBackup }
  if ($null -ne $p.OSActiveDirectoryInfoToStore) { $fve['os_ad_info_to_store'] = [int]$p.OSActiveDirectoryInfoToStore }
  if ($null -ne $p.EncryptionMethodWithXtsOs) { $fve['encryption_method_xts_os'] = [int]$p.EncryptionMethodWithXtsOs }
  if (($p.OSActiveDirectoryBackup -eq 1) -and ($p.OSRequireActiveDirectoryBackup -eq 1)) {
    $adPolicyOk = $true
  }
}

$volsOut = New-Object System.Collections.Generic.List[object]
try {
  $vols = @(Get-BitLockerVolume -ErrorAction Stop)
  foreach ($v in $vols) {
    $prots = New-Object System.Collections.Generic.List[object]
    foreach ($kp in @($v.KeyProtector)) {
      $prots.Add([ordered]@{
        id   = [string]$kp.KeyProtectorId
        type = [string]$kp.KeyProtectorType
      })
    }
    $volsOut.Add([ordered]@{
      mount_point           = [string]$v.MountPoint
      volume_type           = [string]$v.VolumeType
      volume_status         = [string]$v.VolumeStatus
      protection_status     = [string]$v.ProtectionStatus
      encryption_method     = [string]$v.EncryptionMethod
      encryption_percentage = [double]$v.EncryptionPercentage
      lock_status           = [string]$v.LockStatus
      key_protectors        = $prots.ToArray()
    })
  }
} catch {
  # BitLocker cmdlets unavailable (e.g., Windows Home or feature not installed)
}

$payload = [ordered]@{
  computer_name              = $comp
  domain_joined              = $domainJoined
  domain_name                = $domainName
  tpm_present                = $tpmPresent
  tpm_ready                  = $tpmReady
  tpm_enabled                = $tpmEnabled
  tpm_activated              = $tpmActivated
  ad_backup_policy_compliant = $adPolicyOk
  fve_policy                 = $fve
  volumes                    = $volsOut.ToArray()
}
`

// BuildScanBitLockerScript collects detailed BitLocker volume, protector, TPM, and FVE AD-backup policy state.
func BuildScanBitLockerScript() string {
	return `$ErrorActionPreference = 'Stop'
` + psScanSnippet + `
Write-Output ("` + ScanMarker + `" + ($payload | ConvertTo-Json -Depth 6 -Compress))
`
}

// SetupSpec configures orchestrated BitLocker enablement & AD DS recovery key backup on an endpoint.
type SetupSpec struct {
	MountPoint         string
	ApplyFVEADPolicy   bool   // Write HKLM:\SOFTWARE\Policies\Microsoft\FVE AD backup policy keys before enabling
	EncryptionMethod   string // XtsAes256 (default) | XtsAes128
	UsedSpaceOnly      bool
	RequireADBackup    bool // Fail if not domain-joined or if Backup-BitLockerKeyProtector fails
	BackupToADIfJoined bool
}

// BuildSetupBitLockerScript orchestrates BitLocker policy alignment, enablement, RecoveryPassword protector,
// and AD DS escrow (Backup-BitLockerKeyProtector -> msFVE-RecoveryInformation).
func BuildSetupBitLockerScript(spec SetupSpec) (string, error) {
	mp, err := NormalizeMountPoint(spec.MountPoint)
	if err != nil {
		return "", err
	}
	method := "XtsAes256"
	if strings.EqualFold(strings.TrimSpace(spec.EncryptionMethod), "XtsAes128") {
		method = "XtsAes128"
	}
	applyPolicy := "$false"
	if spec.ApplyFVEADPolicy {
		applyPolicy = "$true"
	}
	usedOnly := "$false"
	if spec.UsedSpaceOnly {
		usedOnly = "$true"
	}
	reqAD := "$false"
	if spec.RequireADBackup {
		reqAD = "$true"
	}
	backupAD := "$false"
	if spec.BackupToADIfJoined || spec.RequireADBackup {
		backupAD = "$true"
	}

	return fmt.Sprintf(`$ErrorActionPreference = 'Stop'
$mp = %s
$encMethod = %s
$applyFvePolicy = %s
$usedSpaceOnly = %s
$requireAD = %s
$backupAD = %s

$cs = Get-CimInstance -ClassName Win32_ComputerSystem -ErrorAction Stop
$isDomain = [bool]$cs.PartOfDomain
if ($requireAD -and -not $isDomain) {
  throw "Endpoint $env:COMPUTERNAME is not joined to Active Directory (WORKGROUP); cannot require AD DS BitLocker recovery escrow"
}

if ($applyFvePolicy) {
  $fvePath = 'HKLM:\SOFTWARE\Policies\Microsoft\FVE'
  if (-not (Test-Path $fvePath)) { New-Item -Path $fvePath -Force | Out-Null }
  New-ItemProperty -Path $fvePath -Name 'OSRecovery' -Value 1 -PropertyType DWord -Force | Out-Null
  New-ItemProperty -Path $fvePath -Name 'OSRecoveryPassword' -Value 1 -PropertyType DWord -Force | Out-Null
  New-ItemProperty -Path $fvePath -Name 'OSActiveDirectoryBackup' -Value 1 -PropertyType DWord -Force | Out-Null
  New-ItemProperty -Path $fvePath -Name 'OSActiveDirectoryInfoToStore' -Value 1 -PropertyType DWord -Force | Out-Null
  if ($isDomain) {
    New-ItemProperty -Path $fvePath -Name 'OSRequireActiveDirectoryBackup' -Value 1 -PropertyType DWord -Force | Out-Null
  }
  $xtsVal = if ($encMethod -eq 'XtsAes128') { 6 } else { 7 }
  New-ItemProperty -Path $fvePath -Name 'EncryptionMethodWithXtsOs' -Value $xtsVal -PropertyType DWord -Force | Out-Null
}

$vol = Get-BitLockerVolume -MountPoint $mp -ErrorAction Stop
$notes = New-Object System.Collections.Generic.List[string]
$backedUpIds = New-Object System.Collections.Generic.List[string]
$backedUp = $false

# 1. Ensure volume is encrypted / protection resumed (with RecoveryPasswordProtector first to satisfy FVE AD-backup policies)
if ($vol.VolumeStatus -eq 'FullyDecrypted') {
  $tpm = Get-Tpm -ErrorAction SilentlyContinue
  if (-not $tpm -or -not $tpm.TpmReady) {
    throw "Hardware/virtual TPM is not ready on $env:COMPUTERNAME; refusing to enable BitLocker without TPM"
  }
  $enParams = @{
    MountPoint                = $mp
    EncryptionMethod          = $encMethod
    RecoveryPasswordProtector = $true
    SkipHardwareTest          = $true
    ErrorAction               = 'Stop'
  }
  if ($usedSpaceOnly) { $enParams['UsedSpaceOnly'] = $true }
  Enable-BitLocker @enParams | Out-Null
  $volAfter = Get-BitLockerVolume -MountPoint $mp -ErrorAction Stop
  $hasTpmProt = @($volAfter.KeyProtector | Where-Object { $_.KeyProtectorType -eq 'Tpm' }).Count -gt 0
  if (-not $hasTpmProt) {
    Add-BitLockerKeyProtector -MountPoint $mp -TpmProtector -ErrorAction Stop | Out-Null
  }
  $notes.Add("Enabled BitLocker ($encMethod + RecoveryPassword + TPM) on $mp")
} elseif ($vol.ProtectionStatus -eq 'Off') {
  try {
    Resume-BitLocker -MountPoint $mp -ErrorAction Stop | Out-Null
    $notes.Add("Resumed BitLocker protection on $mp")
  } catch {
    $notes.Add("Volume already encrypted; protection state: $($vol.ProtectionStatus)")
  }
} else {
  $notes.Add("BitLocker already active on $mp ($($vol.VolumeStatus))")
}

# 2. Ensure a 48-digit RecoveryPassword protector exists
$vol = Get-BitLockerVolume -MountPoint $mp -ErrorAction Stop
$rpProts = @($vol.KeyProtector | Where-Object { $_.KeyProtectorType -eq 'RecoveryPassword' })
if ($rpProts.Count -eq 0) {
  Add-BitLockerKeyProtector -MountPoint $mp -RecoveryPasswordProtector -ErrorAction Stop | Out-Null
  $notes.Add("Added 48-digit RecoveryPassword protector on $mp")
  $vol = Get-BitLockerVolume -MountPoint $mp -ErrorAction Stop
  $rpProts = @($vol.KeyProtector | Where-Object { $_.KeyProtectorType -eq 'RecoveryPassword' })
}

# 3. Backup recovery password protector(s) to AD DS (msFVE-RecoveryInformation) if domain-joined
if ($backupAD -and $isDomain) {
  foreach ($kp in $rpProts) {
    Backup-BitLockerKeyProtector -MountPoint $mp -KeyProtectorId $kp.KeyProtectorId -ErrorAction Stop | Out-Null
    $backedUpIds.Add([string]$kp.KeyProtectorId)
  }
  $backedUp = ($backedUpIds.Count -gt 0)
  $notes.Add("Backed up $($backedUpIds.Count) recovery protector(s) to Active Directory (msFVE-RecoveryInformation)")
} elseif (-not $isDomain) {
  $notes.Add("Endpoint is WORKGROUP (non-AD); AD DS msFVE-RecoveryInformation escrow skipped")
}
`+psScanSnippet+`
$payload['action_note'] = ($notes -join '; ')
$payload['backed_up_to_ad'] = $backedUp
$payload['backed_up_protector_ids'] = $backedUpIds.ToArray()
Write-Output ("`+ScanMarker+`" + ($payload | ConvertTo-Json -Depth 6 -Compress))
`, psQuote(mp), psQuote(method), applyPolicy, usedOnly, reqAD, backupAD), nil
}

// BuildBackupBitLockerToADScript backs up existing RecoveryPassword key protector(s) to AD DS.
func BuildBackupBitLockerToADScript(mountPoint string) (string, error) {
	mp, err := NormalizeMountPoint(mountPoint)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf(`$ErrorActionPreference = 'Stop'
$mp = %s
$cs = Get-CimInstance -ClassName Win32_ComputerSystem -ErrorAction Stop
if (-not $cs.PartOfDomain) {
  throw "Endpoint $env:COMPUTERNAME is not domain-joined; Active Directory msFVE-RecoveryInformation backup requires AD DS membership"
}
$vol = Get-BitLockerVolume -MountPoint $mp -ErrorAction Stop
$rpProts = @($vol.KeyProtector | Where-Object { $_.KeyProtectorType -eq 'RecoveryPassword' })
if ($rpProts.Count -eq 0) {
  Add-BitLockerKeyProtector -MountPoint $mp -RecoveryPasswordProtector -ErrorAction Stop | Out-Null
  $vol = Get-BitLockerVolume -MountPoint $mp -ErrorAction Stop
  $rpProts = @($vol.KeyProtector | Where-Object { $_.KeyProtectorType -eq 'RecoveryPassword' })
}
$ids = New-Object System.Collections.Generic.List[string]
foreach ($kp in $rpProts) {
  Backup-BitLockerKeyProtector -MountPoint $mp -KeyProtectorId $kp.KeyProtectorId -ErrorAction Stop | Out-Null
  $ids.Add([string]$kp.KeyProtectorId)
}
`+psScanSnippet+`
$payload['action_note'] = "Backed up $($ids.Count) BitLocker recovery password(s) to AD DS on $mp"
$payload['backed_up_to_ad'] = ($ids.Count -gt 0)
$payload['backed_up_protector_ids'] = $ids.ToArray()
Write-Output ("`+ScanMarker+`" + ($payload | ConvertTo-Json -Depth 6 -Compress))
`, psQuote(mp)), nil
}

// BuildRotateRecoveryKeyScript generates a fresh 48-digit RecoveryPassword protector, backs it up to AD DS
// when domain-joined, and removes superseded recovery password protectors.
func BuildRotateRecoveryKeyScript(mountPoint string, backupToAD bool) (string, error) {
	mp, err := NormalizeMountPoint(mountPoint)
	if err != nil {
		return "", err
	}
	bFlag := "$false"
	if backupToAD {
		bFlag = "$true"
	}
	return fmt.Sprintf(`$ErrorActionPreference = 'Stop'
$mp = %s
$backupAD = %s
$cs = Get-CimInstance -ClassName Win32_ComputerSystem -ErrorAction Stop
$isDomain = [bool]$cs.PartOfDomain
$vol = Get-BitLockerVolume -MountPoint $mp -ErrorAction Stop
$oldIds = @($vol.KeyProtector | Where-Object { $_.KeyProtectorType -eq 'RecoveryPassword' } | ForEach-Object { [string]$_.KeyProtectorId })

Add-BitLockerKeyProtector -MountPoint $mp -RecoveryPasswordProtector -ErrorAction Stop | Out-Null
$volAfter = Get-BitLockerVolume -MountPoint $mp -ErrorAction Stop
$newProts = @($volAfter.KeyProtector | Where-Object { $_.KeyProtectorType -eq 'RecoveryPassword' -and ($oldIds -notcontains [string]$_.KeyProtectorId) })
if ($newProts.Count -eq 0) {
  throw "Failed to identify newly added RecoveryPassword protector on $mp"
}
$backedUpIds = New-Object System.Collections.Generic.List[string]
if ($backupAD -and $isDomain) {
  foreach ($kp in $newProts) {
    Backup-BitLockerKeyProtector -MountPoint $mp -KeyProtectorId $kp.KeyProtectorId -ErrorAction Stop | Out-Null
    $backedUpIds.Add([string]$kp.KeyProtectorId)
  }
}
foreach ($oldId in $oldIds) {
  Remove-BitLockerKeyProtector -MountPoint $mp -KeyProtectorId $oldId -ErrorAction Stop | Out-Null
}
`+psScanSnippet+`
$payload['action_note'] = "Rotated BitLocker RecoveryPassword on $mp (removed $($oldIds.Count) old protector(s))"
$payload['backed_up_to_ad'] = ($backedUpIds.Count -gt 0)
$payload['backed_up_protector_ids'] = $backedUpIds.ToArray()
Write-Output ("`+ScanMarker+`" + ($payload | ConvertTo-Json -Depth 6 -Compress))
`, psQuote(mp), bFlag), nil
}

// ParseScanOutput extracts RMM_BITLOCKER_SCAN_JSON from job stdout.
func ParseScanOutput(stdout string) (*ScanOutput, bool) {
	var out ScanOutput
	if !ad.ParseMarkedJSON(stdout, ScanMarker, &out) {
		return nil, false
	}
	if out.Volumes == nil {
		out.Volumes = []VolumeInfo{}
	}
	return &out, true
}
