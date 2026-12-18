package ad

import (
	"fmt"
	"regexp"
	"strings"
)

const (
	DirSyncMarker         = "RMM_AD_DIR_SYNC_JSON="
	BitLockerMetaMarker   = "RMM_AD_BITLOCKER_META_JSON="
	BitLockerSecretMarker = "RMM_AD_BITLOCKER_SECRET_JSON="
	GPOBackupMarker       = "RMM_AD_GPO_BACKUP_JSON="
	EndpointRSOPMarker    = "RMM_ENDPOINT_RSOP_JSON="
)

// ADUserEntry represents a synced Active Directory user object.
type ADUserEntry struct {
	SAMAccountName       string   `json:"sam_account_name"`
	UserPrincipalName    string   `json:"user_principal_name,omitempty"`
	DisplayName          string   `json:"display_name,omitempty"`
	Email                string   `json:"email,omitempty"`
	Department           string   `json:"department,omitempty"`
	Title                string   `json:"title,omitempty"`
	DistinguishedName    string   `json:"distinguished_name"`
	Enabled              bool     `json:"enabled"`
	LockedOut            bool     `json:"locked_out"`
	PasswordNeverExpires bool     `json:"password_never_expires"`
	Stale90d             bool     `json:"stale_90d"`
	LastLogon            string   `json:"last_logon,omitempty"`
	Created              string   `json:"created,omitempty"`
	Groups               []string `json:"groups,omitempty"`
}

// ADGroupEntry represents a synced Active Directory group and its direct members.
type ADGroupEntry struct {
	Name              string   `json:"name"`
	SAMAccountName    string   `json:"sam_account_name,omitempty"`
	DistinguishedName string   `json:"distinguished_name"`
	Category          string   `json:"category,omitempty"` // Security | Distribution
	Scope             string   `json:"scope,omitempty"`    // Global | DomainLocal | Universal
	Description       string   `json:"description,omitempty"`
	IsTier0           bool     `json:"is_tier0"`
	Members           []string `json:"members,omitempty"`
}

// ADComputerEntry represents a synced Active Directory computer object.
type ADComputerEntry struct {
	Name              string `json:"name"`
	DNSHostName       string `json:"dns_host_name,omitempty"`
	DistinguishedName string `json:"distinguished_name"`
	OperatingSystem   string `json:"operating_system,omitempty"`
	Enabled           bool   `json:"enabled"`
	LastLogon         string `json:"last_logon,omitempty"`
	Created           string `json:"created,omitempty"`
	HasLAPS           bool   `json:"has_laps"`
}

// ADGPOEntry summarizes an Active Directory Group Policy Object and its OU links.
type ADGPOEntry struct {
	GUID       string   `json:"guid"`
	Name       string   `json:"name"`
	Status     string   `json:"status,omitempty"`
	WMIFilter  string   `json:"wmi_filter,omitempty"`
	Links      []string `json:"links,omitempty"`
	ModifiedAt string   `json:"modified_at,omitempty"`
}

// ADReplicationEntry summarizes an AD DS replication partner status.
type ADReplicationEntry struct {
	Server           string `json:"server"`
	Partner          string `json:"partner"`
	Partition        string `json:"partition,omitempty"`
	LastSuccess      string `json:"last_success,omitempty"`
	ConsecutiveFails int    `json:"consecutive_fails"`
	LastResult       int    `json:"last_result"`
}

// ADHealthSummary summarizes FSMO roles, DC replication, SYSVOL/DFSR, and dcdiag checks.
type ADHealthSummary struct {
	ForestName           string               `json:"forest_name,omitempty"`
	DomainName           string               `json:"domain_name,omitempty"`
	SchemaMaster         string               `json:"schema_master,omitempty"`
	DomainNamingMaster   string               `json:"domain_naming_master,omitempty"`
	PDCEmulator          string               `json:"pdc_emulator,omitempty"`
	RIDMaster            string               `json:"rid_master,omitempty"`
	InfrastructureMaster string               `json:"infrastructure_master,omitempty"`
	SYSVOLShared         bool                 `json:"sysvol_shared"`
	DFSRServiceRunning   bool                 `json:"dfsr_service_running"`
	RecycleBinEnabled    bool                 `json:"recycle_bin_enabled"`
	Replication          []ADReplicationEntry `json:"replication,omitempty"`
	DCDiagSummary        string               `json:"dcdiag_summary,omitempty"`
}

// ADDeletedObject represents a restorable object in the Active Directory Recycle Bin.
type ADDeletedObject struct {
	ObjectGUID      string `json:"object_guid"`
	Name            string `json:"name"`
	ObjectClass     string `json:"object_class"`
	LastKnownParent string `json:"last_known_parent,omitempty"`
	DeletedAt       string `json:"deleted_at,omitempty"`
}

// DirectorySyncOutput is emitted by BuildSyncDirectoryScript.
type DirectorySyncOutput struct {
	DomainName string            `json:"domain_name"`
	ForestName string            `json:"forest_name"`
	DomainDN   string            `json:"domain_dn"`
	Users      []ADUserEntry     `json:"users"`
	Groups     []ADGroupEntry    `json:"groups"`
	OUs        []string          `json:"ous"`
	Computers  []ADComputerEntry `json:"computers"`
	GPOs       []ADGPOEntry      `json:"gpos"`
	Health     ADHealthSummary   `json:"health"`
	RecycleBin []ADDeletedObject `json:"recycle_bin"`
}

// ADBitLockerMetaItem holds non-secret metadata for an AD msFVE-RecoveryInformation object.
type ADBitLockerMetaItem struct {
	ObjectGUID    string `json:"object_guid"`
	ComputerName  string `json:"computer_name"`
	ComputerDN    string `json:"computer_dn"`
	RecoveryKeyID string `json:"recovery_key_id"`
	VolumeGUID    string `json:"volume_guid,omitempty"`
	CreatedAtAD   string `json:"created_at_ad,omitempty"`
}

// ADBitLockerMetaOutput is emitted by BuildSyncADBitLockerMetadataScript.
type ADBitLockerMetaOutput struct {
	DomainDN string                `json:"domain_dn"`
	Items    []ADBitLockerMetaItem `json:"items"`
}

// ADBitLockerSecretOutput is emitted transiently by BuildFetchADBitLockerKeyScript and immediately
// stripped from job stdout into short-lived Valkey storage (never persisted in PostgreSQL!).
type ADBitLockerSecretOutput struct {
	ComputerName     string `json:"computer_name"`
	ComputerDN       string `json:"computer_dn"`
	RecoveryKeyID    string `json:"recovery_key_id"`
	VolumeGUID       string `json:"volume_guid,omitempty"`
	RecoveryPassword string `json:"recovery_password"`
	CreatedAtAD      string `json:"created_at_ad,omitempty"`
}

// GPOBackupOutput is emitted by BuildBackupGPOScript after uploading the GPO zip to SeaweedFS S3.
type GPOBackupOutput struct {
	GPOGUID   string `json:"gpo_guid"`
	GPOName   string `json:"gpo_name"`
	SizeBytes int64  `json:"size_bytes"`
	SHA256    string `json:"sha256"`
}

var (
	reGUID = regexp.MustCompile(`^\{?[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}\}?$`)
	reDN   = regexp.MustCompile(`^[A-Za-z0-9 ,.=_\-\\()/+]{3,512}$`)
	reName = regexp.MustCompile(`^[A-Za-z0-9._\-$ ]{1,128}$`)
)

func psQuote(s string) string { return psSingleQuote(s) }

func ValidateGUID(g string) error {
	if !reGUID.MatchString(strings.TrimSpace(g)) {
		return fmt.Errorf("invalid GUID %q", g)
	}
	return nil
}

func ValidateDN(dn string) error {
	dn = strings.TrimSpace(dn)
	if !reDN.MatchString(dn) || !strings.Contains(dn, "=") {
		return fmt.Errorf("invalid Distinguished Name %q", dn)
	}
	return nil
}

func ValidateADIdentifier(v string) error {
	v = strings.TrimSpace(v)
	if !reName.MatchString(v) {
		return fmt.Errorf("invalid AD identifier %q", v)
	}
	return nil
}

// BuildSyncDirectoryScript enumerates per-tenant AD Users, Groups, OUs, Computers, GPOs, AD DS Health,
// and AD Recycle Bin over the outbound-mTLS DC Connector (with ADSI/LDAP fallback when RSAT AD module is absent).
func BuildSyncDirectoryScript() string {
	return `$ErrorActionPreference = 'Stop'
$hasAD = [bool](Get-Module -ListAvailable -Name ActiveDirectory -ErrorAction SilentlyContinue)
$hasGP = [bool](Get-Module -ListAvailable -Name GroupPolicy -ErrorAction SilentlyContinue)

$domainName = ''; $forestName = ''; $domainDN = ''
$usersOut = New-Object System.Collections.Generic.List[object]
$groupsOut = New-Object System.Collections.Generic.List[object]
$ousOut = New-Object System.Collections.Generic.List[string]
$compsOut = New-Object System.Collections.Generic.List[object]
$gposOut = New-Object System.Collections.Generic.List[object]
$replOut = New-Object System.Collections.Generic.List[object]
$binOut = New-Object System.Collections.Generic.List[object]
$tier0Set = @('domain admins','enterprise admins','schema admins','administrators','account operators','group policy creator owners')
$staleCutoff = (Get-Date).ToUniversalTime().AddDays(-90)

$health = [ordered]@{
  forest_name           = ''
  domain_name           = ''
  schema_master         = ''
  domain_naming_master  = ''
  pdc_emulator          = ''
  rid_master            = ''
  infrastructure_master = ''
  sysvol_shared         = $false
  dfsr_service_running  = $false
  recycle_bin_enabled   = $false
  replication           = @()
  dcdiag_summary        = ''
}

try {
  $sysvol = Get-SmbShare -Name 'SYSVOL' -ErrorAction SilentlyContinue
  if ($sysvol) { $health['sysvol_shared'] = $true }
} catch {}
try {
  $dfsr = Get-Service -Name 'DFSR' -ErrorAction SilentlyContinue
  if ($dfsr -and $dfsr.Status -eq 'Running') { $health['dfsr_service_running'] = $true }
} catch {}

if ($hasAD) {
  Import-Module ActiveDirectory -ErrorAction Stop
  $dom = Get-ADDomain -ErrorAction Stop
  $for = Get-ADForest -ErrorAction Stop
  $domainName = [string]$dom.DNSRoot
  $forestName = [string]$for.Name
  $domainDN = [string]$dom.DistinguishedName
  $health['domain_name'] = $domainName
  $health['forest_name'] = $forestName
  $health['schema_master'] = [string]$for.SchemaMaster
  $health['domain_naming_master'] = [string]$for.DomainNamingMaster
  $health['pdc_emulator'] = [string]$dom.PDCEmulator
  $health['rid_master'] = [string]$dom.RIDMaster
  $health['infrastructure_master'] = [string]$dom.InfrastructureMaster

  try {
    $rb = Get-ADOptionalFeature -Filter 'Name -like "Recycle Bin Feature"' -ErrorAction SilentlyContinue
    if ($rb -and @($rb.EnabledScopes).Count -gt 0) { $health['recycle_bin_enabled'] = $true }
  } catch {}

  # Users (cap 1000)
  $adUsers = @(Get-ADUser -Filter * -ResultSetSize 1000 -Properties DisplayName,EmailAddress,Department,Title,Enabled,LockedOut,PasswordNeverExpires,LastLogonDate,Created,MemberOf -ErrorAction SilentlyContinue)
  foreach ($u in $adUsers) {
    $ll = ''; $stale = $false
    if ($u.LastLogonDate) {
      $llUtc = $u.LastLogonDate.ToUniversalTime()
      $ll = $llUtc.ToString('o')
      if ($u.Enabled -and $llUtc -lt $staleCutoff) { $stale = $true }
    } elseif ($u.Enabled -and $u.Created -and $u.Created.ToUniversalTime() -lt $staleCutoff) {
      $stale = $true
    }
    $uGroups = @()
    foreach ($gdn in @($u.MemberOf)) {
      if ($gdn -match '^CN=([^,]+),') { $uGroups += $Matches[1] }
    }
    $usersOut.Add([ordered]@{
      sam_account_name       = [string]$u.SamAccountName
      user_principal_name    = [string]$u.UserPrincipalName
      display_name           = [string]$u.DisplayName
      email                  = [string]$u.EmailAddress
      department             = [string]$u.Department
      title                  = [string]$u.Title
      distinguished_name     = [string]$u.DistinguishedName
      enabled                = [bool]$u.Enabled
      locked_out             = [bool]$u.LockedOut
      password_never_expires = [bool]$u.PasswordNeverExpires
      stale_90d              = $stale
      last_logon             = $ll
      created                = if ($u.Created) { $u.Created.ToUniversalTime().ToString('o') } else { '' }
      groups                 = $uGroups
    })
  }

  # Groups (cap 500) — detect Tier-0 by both canonical well-known SID/RID (locale-independent) and name
  $adGroups = @(Get-ADGroup -Filter * -ResultSetSize 500 -Properties Description,Members,SID -ErrorAction SilentlyContinue)
  foreach ($g in $adGroups) {
    $sidStr = [string]$g.SID
    $isT0 = ($tier0Set -contains ([string]$g.Name).ToLowerInvariant()) -or
            ($sidStr -eq 'S-1-5-32-544') -or ($sidStr -eq 'S-1-5-32-548') -or
            ($sidStr -match '-(512|518|519|520)$')
    $mList = New-Object System.Collections.Generic.List[string]
    foreach ($mdn in @($g.Members)) {
      if ($mdn -match '^CN=([^,]+),') { $mList.Add($Matches[1]) } else { $mList.Add([string]$mdn) }
    }
    $groupsOut.Add([ordered]@{
      name               = [string]$g.Name
      sam_account_name   = [string]$g.SamAccountName
      distinguished_name = [string]$g.DistinguishedName
      category           = [string]$g.GroupCategory
      scope              = [string]$g.GroupScope
      description        = [string]$g.Description
      is_tier0           = [bool]$isT0
      members            = $mList.ToArray()
    })
  }

  # OUs
  foreach ($ou in @(Get-ADOrganizationalUnit -Filter * -ResultSetSize 500 -ErrorAction SilentlyContinue)) {
    $ousOut.Add([string]$ou.DistinguishedName)
  }

  # Computers (cap 1000) — safely probe optional LAPS schema attributes
  $baseCompProps = @('DNSHostName','OperatingSystem','Enabled','LastLogonDate','Created')
  $adComps = @()
  try {
    $adComps = @(Get-ADComputer -Filter * -ResultSetSize 1000 -Properties ($baseCompProps + @('msLAPS-PasswordExpirationTime','ms-Mcs-AdmPwdExpirationTime')) -ErrorAction Stop)
  } catch {
    try {
      $adComps = @(Get-ADComputer -Filter * -ResultSetSize 1000 -Properties ($baseCompProps + @('msLAPS-PasswordExpirationTime')) -ErrorAction Stop)
    } catch {
      $adComps = @(Get-ADComputer -Filter * -ResultSetSize 1000 -Properties $baseCompProps -ErrorAction SilentlyContinue)
    }
  }
  foreach ($c in $adComps) {
    $hasLaps = ($null -ne $c.PSObject.Properties['msLAPS-PasswordExpirationTime'] -and $null -ne $c.'msLAPS-PasswordExpirationTime') -or
               ($null -ne $c.PSObject.Properties['ms-Mcs-AdmPwdExpirationTime'] -and $null -ne $c.'ms-Mcs-AdmPwdExpirationTime')
    $compsOut.Add([ordered]@{
      name               = [string]$c.Name
      dns_host_name      = [string]$c.DNSHostName
      distinguished_name = [string]$c.DistinguishedName
      operating_system   = [string]$c.OperatingSystem
      enabled            = [bool]$c.Enabled
      last_logon         = if ($c.LastLogonDate) { $c.LastLogonDate.ToUniversalTime().ToString('o') } else { '' }
      created            = if ($c.Created) { $c.Created.ToUniversalTime().ToString('o') } else { '' }
      has_laps           = [bool]$hasLaps
    })
  }

  # Replication health
  try {
    $reps = @(Get-ADReplicationPartnerMetadata -Target * -Partition * -ErrorAction Stop)
    foreach ($rp in $reps) {
      $replOut.Add([ordered]@{
        server            = [string]$rp.Server
        partner           = [string]$rp.Partner
        partition         = [string]$rp.Partition
        last_success      = if ($rp.LastReplicationSuccess) { $rp.LastReplicationSuccess.ToUniversalTime().ToString('o') } else { '' }
        consecutive_fails = [int]$rp.ConsecutiveReplicationFailures
        last_result       = [int]$rp.LastReplicationResult
      })
    }
  } catch {}

  # Recycle bin deleted objects (cap 100)
  if ($health['recycle_bin_enabled']) {
    try {
      $del = @(Get-ADObject -Filter 'isDeleted -eq $true -and Name -ne "Deleted Objects"' -IncludeDeletedObjects -Properties ObjectClass,LastKnownParent,WhenChanged -ErrorAction SilentlyContinue | Select-Object -First 100)
      foreach ($d in $del) {
        $binOut.Add([ordered]@{
          object_guid       = [string]$d.ObjectGUID
          name              = [string]$d.Name
          object_class      = [string]$d.ObjectClass
          last_known_parent = [string]$d.LastKnownParent
          deleted_at        = if ($d.WhenChanged) { $d.WhenChanged.ToUniversalTime().ToString('o') } else { '' }
        })
      }
    } catch {}
  }
} else {
  # .NET System.DirectoryServices ADSI/LDAP fallback
  $root = [ADSI]'LDAP://RootDSE'
  $domainDN = [string]$root.defaultNamingContext
  $dom = [System.DirectoryServices.ActiveDirectory.Domain]::GetCurrentDomain()
  $domainName = $dom.Name
  $forestName = $dom.Forest.Name
  $health['domain_name'] = $domainName
  $health['forest_name'] = $forestName
  $health['pdc_emulator'] = [string]$dom.PdcRoleOwner.Name
  $health['rid_master'] = [string]$dom.RidRoleOwner.Name
  $health['infrastructure_master'] = [string]$dom.InfrastructureRoleOwner.Name

  $searcher = New-Object System.DirectoryServices.DirectorySearcher([ADSI]("LDAP://$domainDN"))
  $searcher.PageSize = 500
  $searcher.Filter = '(&(objectCategory=person)(objectClass=user))'
  foreach ($r in @($searcher.FindAll() | Select-Object -First 1000)) {
    $p = $r.Properties
    $uac = if ($p['useraccountcontrol'].Count -gt 0) { [int]$p['useraccountcontrol'][0] } else { 0 }
    $usersOut.Add([ordered]@{
      sam_account_name       = if ($p['samaccountname'].Count -gt 0) { [string]$p['samaccountname'][0] } else { '' }
      user_principal_name    = if ($p['userprincipalname'].Count -gt 0) { [string]$p['userprincipalname'][0] } else { '' }
      display_name           = if ($p['displayname'].Count -gt 0) { [string]$p['displayname'][0] } else { '' }
      email                  = if ($p['mail'].Count -gt 0) { [string]$p['mail'][0] } else { '' }
      distinguished_name     = if ($p['distinguishedname'].Count -gt 0) { [string]$p['distinguishedname'][0] } else { '' }
      enabled                = (($uac -band 2) -eq 0)
      locked_out             = (($uac -band 16) -ne 0)
      password_never_expires = (($uac -band 65536) -ne 0)
      stale_90d              = $false
      groups                 = @()
    })
  }
  $searcher.Filter = '(objectCategory=organizationalUnit)'
  foreach ($r in @($searcher.FindAll() | Select-Object -First 500)) {
    if ($r.Properties['distinguishedname'].Count -gt 0) { $ousOut.Add([string]$r.Properties['distinguishedname'][0]) }
  }
  $searcher.Filter = '(objectCategory=computer)'
  foreach ($r in @($searcher.FindAll() | Select-Object -First 1000)) {
    $p = $r.Properties
    $uac = if ($p['useraccountcontrol'].Count -gt 0) { [int]$p['useraccountcontrol'][0] } else { 0 }
    $compsOut.Add([ordered]@{
      name               = if ($p['cn'].Count -gt 0) { [string]$p['cn'][0] } else { '' }
      dns_host_name      = if ($p['dnshostname'].Count -gt 0) { [string]$p['dnshostname'][0] } else { '' }
      distinguished_name = if ($p['distinguishedname'].Count -gt 0) { [string]$p['distinguishedname'][0] } else { '' }
      operating_system   = if ($p['operatingsystem'].Count -gt 0) { [string]$p['operatingsystem'][0] } else { '' }
      enabled            = (($uac -band 2) -eq 0)
      has_laps           = $false
    })
  }
}

# GPOs (best-effort via GroupPolicy module)
if ($hasGP) {
  try {
    Import-Module GroupPolicy -ErrorAction Stop
    foreach ($gpo in @(Get-GPO -All -ErrorAction SilentlyContinue)) {
      $links = New-Object System.Collections.Generic.List[string]
      try {
        [xml]$rep = Get-GPOReport -Guid $gpo.Id -ReportType Xml -ErrorAction SilentlyContinue
        foreach ($lk in @($rep.GPO.LinksTo)) {
          if ($lk.SOMPath) { $links.Add([string]$lk.SOMPath) }
        }
      } catch {}
      $gposOut.Add([ordered]@{
        guid        = [string]$gpo.Id
        name        = [string]$gpo.DisplayName
        status      = [string]$gpo.GpoStatus
        wmi_filter  = if ($gpo.WmiFilter) { [string]$gpo.WmiFilter.Name } else { '' }
        links       = $links.ToArray()
        modified_at = if ($gpo.ModificationTime) { $gpo.ModificationTime.ToUniversalTime().ToString('o') } else { '' }
      })
    }
  } catch {}
}

# Quick dcdiag summary (DNS / Services / Replications)
try {
  $dcOut = & dcdiag.exe /q 2>&1 | Out-String
  if ([string]::IsNullOrWhiteSpace($dcOut)) {
    $health['dcdiag_summary'] = 'All dcdiag /q checks passed cleanly'
  } else {
    $health['dcdiag_summary'] = $dcOut.Trim().Substring(0, [Math]::Min($dcOut.Trim().Length, 800))
  }
} catch {}

$health['replication'] = $replOut.ToArray()
$payload = [ordered]@{
  domain_name = $domainName
  forest_name = $forestName
  domain_dn   = $domainDN
  users       = $usersOut.ToArray()
  groups      = $groupsOut.ToArray()
  ous         = $ousOut.ToArray()
  computers   = $compsOut.ToArray()
  gpos        = $gposOut.ToArray()
  health      = $health
  recycle_bin = $binOut.ToArray()
}
Write-Output ("` + DirSyncMarker + `" + ($payload | ConvertTo-Json -Depth 7 -Compress))
`
}

// BuildSyncADBitLockerMetadataScript enumerates msFVE-RecoveryInformation metadata across the tenant AD
// without outputting any plaintext recovery passwords.
func BuildSyncADBitLockerMetadataScript(domainDN string) string {
	return fmt.Sprintf(`$ErrorActionPreference = 'Stop'
$baseDN = %s
if ([string]::IsNullOrWhiteSpace($baseDN)) {
  $baseDN = [string]([ADSI]'LDAP://RootDSE').defaultNamingContext
}
$items = New-Object System.Collections.Generic.List[object]
$searcher = New-Object System.DirectoryServices.DirectorySearcher([ADSI]("LDAP://$baseDN"))
$searcher.PageSize = 500
$searcher.Filter = '(objectClass=msFVE-RecoveryInformation)'
$null = $searcher.PropertiesToLoad.AddRange(@('distinguishedName','cn','objectGUID','msFVE-VolumeGuid','whenCreated'))
foreach ($res in @($searcher.FindAll())) {
  $p = $res.Properties
  $dn = if ($p['distinguishedname'].Count -gt 0) { [string]$p['distinguishedname'][0] } else { '' }
  $cn = if ($p['cn'].Count -gt 0) { [string]$p['cn'][0] } else { '' }
  $guidStr = ''
  if ($p['objectguid'].Count -gt 0) {
    $guidStr = (New-Object Guid (,[byte[]]$p['objectguid'][0])).ToString()
  }
  $volGuid = ''
  if ($p['msfve-volumeguid'].Count -gt 0) {
    try { $volGuid = (New-Object Guid (,[byte[]]$p['msfve-volumeguid'][0])).ToString() } catch {}
  }
  $created = ''
  if ($p['whencreated'].Count -gt 0) {
    $created = ([datetime]$p['whencreated'][0]).ToUniversalTime().ToString('o')
  }
  # Parent computer DN = everything after first comma in msFVE-RecoveryInformation DN
  $compDN = ''
  $compName = ''
  $comma = $dn.IndexOf(',')
  if ($comma -gt 0) {
    $compDN = $dn.Substring($comma + 1)
    if ($compDN -match '^CN=([^,]+),') { $compName = $Matches[1] }
  }
  # CN format is typically: YYYY-MM-DDTHH:MM:SS-HH:MM{GUID}
  $recKeyID = $cn
  if ($cn -match '(\{[0-9a-fA-F\-]{36}\})') { $recKeyID = $Matches[1] }
  $items.Add([ordered]@{
    object_guid     = $guidStr
    computer_name   = $compName
    computer_dn     = $compDN
    recovery_key_id = $recKeyID
    volume_guid     = $volGuid
    created_at_ad   = $created
  })
}
$out = [ordered]@{
  domain_dn = $baseDN
  items     = $items.ToArray()
}
Write-Output ("`+BitLockerMetaMarker+`" + ($out | ConvertTo-Json -Depth 5 -Compress))
`, psQuote(strings.TrimSpace(domainDN)))
}

// BuildFetchADBitLockerKeyScript retrieves a single msFVE-RecoveryPassword live from AD DS via the DC Connector.
// The Hub immediately intercepts RMM_AD_BITLOCKER_SECRET_JSON, stores the password in short-lived Valkey,
// and redacts the marker before persisting stdout to PostgreSQL!
func BuildFetchADBitLockerKeyScript(computerDN, objectGUID, recoveryKeyID string) (string, error) {
	computerDN = strings.TrimSpace(computerDN)
	objectGUID = strings.TrimSpace(objectGUID)
	recoveryKeyID = strings.TrimSpace(recoveryKeyID)
	if computerDN != "" {
		if err := ValidateDN(computerDN); err != nil {
			return "", err
		}
	}
	if objectGUID != "" {
		if err := ValidateGUID(objectGUID); err != nil {
			return "", err
		}
	}
	if computerDN == "" && objectGUID == "" {
		return "", fmt.Errorf("computer_dn or object_guid is required to retrieve AD BitLocker recovery key")
	}
	return fmt.Sprintf(`$ErrorActionPreference = 'Stop'
$compDN = %s
$targetGuid = %s
$targetKeyId = %s
$searchBase = if (-not [string]::IsNullOrWhiteSpace($compDN)) { $compDN } else { [string]([ADSI]'LDAP://RootDSE').defaultNamingContext }

$searcher = New-Object System.DirectoryServices.DirectorySearcher([ADSI]("LDAP://$searchBase"))
$searcher.Filter = '(objectClass=msFVE-RecoveryInformation)'
$null = $searcher.PropertiesToLoad.AddRange(@('distinguishedName','cn','objectGUID','msFVE-RecoveryPassword','msFVE-VolumeGuid','whenCreated'))
$found = $null
foreach ($res in @($searcher.FindAll())) {
  $p = $res.Properties
  $guidStr = if ($p['objectguid'].Count -gt 0) { (New-Object Guid (,[byte[]]$p['objectguid'][0])).ToString() } else { '' }
  $cn = if ($p['cn'].Count -gt 0) { [string]$p['cn'][0] } else { '' }
  if (-not [string]::IsNullOrWhiteSpace($targetGuid) -and $guidStr -ieq $targetGuid) { $found = $p; break }
  if (-not [string]::IsNullOrWhiteSpace($targetKeyId) -and $cn -like "*$targetKeyId*") { $found = $p; break }
  if ([string]::IsNullOrWhiteSpace($targetGuid) -and [string]::IsNullOrWhiteSpace($targetKeyId)) { $found = $p }
}
if (-not $found) {
  throw "No matching msFVE-RecoveryInformation object found in Active Directory"
}
$pw = if ($found['msfve-recoverypassword'].Count -gt 0) { [string]$found['msfve-recoverypassword'][0] } else { '' }
if ([string]::IsNullOrWhiteSpace($pw)) {
  throw "msFVE-RecoveryPassword attribute is empty or unreadable by DC Connector"
}
$dn = [string]$found['distinguishedname'][0]
$cn = [string]$found['cn'][0]
$recId = $cn
if ($cn -match '(\{[0-9a-fA-F\-]{36}\})') { $recId = $Matches[1] }
$cDN = if ($dn.IndexOf(',') -gt 0) { $dn.Substring($dn.IndexOf(',') + 1) } else { $compDN }
$cName = ''
if ($cDN -match '^CN=([^,]+),') { $cName = $Matches[1] }
$volGuid = if ($found['msfve-volumeguid'].Count -gt 0) { try { (New-Object Guid (,[byte[]]$found['msfve-volumeguid'][0])).ToString() } catch { '' } } else { '' }
$created = if ($found['whencreated'].Count -gt 0) { ([datetime]$found['whencreated'][0]).ToUniversalTime().ToString('o') } else { '' }

$out = [ordered]@{
  computer_name     = $cName
  computer_dn       = $cDN
  recovery_key_id   = $recId
  volume_guid       = $volGuid
  recovery_password = $pw
  created_at_ad     = $created
}
Write-Output ("`+BitLockerSecretMarker+`" + ($out | ConvertTo-Json -Depth 4 -Compress))
`, psQuote(computerDN), psQuote(objectGUID), psQuote(recoveryKeyID)), nil
}

// CreateADUserSpec configures creating a standard tenant AD user account.
type CreateADUserSpec struct {
	SAMAccountName        string
	UserPrincipalName     string
	DisplayName           string
	Email                 string
	Department            string
	Title                 string
	OUDN                  string
	Groups                []string
	ChangePasswordAtLogon bool
}

// BuildCreateADUserScript creates an AD user taking its initial password from $env:RMM_AD_PASS.
func BuildCreateADUserScript(spec CreateADUserSpec) (string, error) {
	if err := ValidateADIdentifier(spec.SAMAccountName); err != nil {
		return "", err
	}
	if strings.TrimSpace(spec.OUDN) != "" {
		if err := ValidateDN(spec.OUDN); err != nil {
			return "", err
		}
	}
	var quotedGroups []string
	for _, g := range spec.Groups {
		g = strings.TrimSpace(g)
		if g == "" {
			continue
		}
		if err := ValidateADIdentifier(g); err != nil {
			return "", err
		}
		quotedGroups = append(quotedGroups, psQuote(g))
	}
	chg := "$true"
	if !spec.ChangePasswordAtLogon {
		chg = "$false"
	}
	return fmt.Sprintf(`$ErrorActionPreference = 'Stop'
Import-Module ActiveDirectory -ErrorAction Stop
`+psResolveADGroupHelper+`
$pw = $env:RMM_AD_PASS
if ([string]::IsNullOrEmpty($pw)) { throw 'RMM_AD_PASS environment variable missing' }
$secPw = ConvertTo-SecureString -String $pw -AsPlainText -Force
$sam = %s
$disp = %s
if ([string]::IsNullOrWhiteSpace($disp)) { $disp = $sam }
$params = @{
  Name                  = $disp
  SamAccountName        = $sam
  DisplayName           = $disp
  AccountPassword       = $secPw
  Enabled               = $true
  ChangePasswordAtLogon = %s
}
$upn = %s; if (-not [string]::IsNullOrWhiteSpace($upn)) { $params['UserPrincipalName'] = $upn }
$mail = %s; if (-not [string]::IsNullOrWhiteSpace($mail)) { $params['EmailAddress'] = $mail }
$dept = %s; if (-not [string]::IsNullOrWhiteSpace($dept)) { $params['Department'] = $dept }
$title = %s; if (-not [string]::IsNullOrWhiteSpace($title)) { $params['Title'] = $title }
$ou = %s; if (-not [string]::IsNullOrWhiteSpace($ou)) { $params['Path'] = $ou }
New-ADUser @params -ErrorAction Stop
foreach ($g in @(%s)) {
  $resolvedGrp = Resolve-RmmADGroup -GroupName $g
  Add-ADGroupMember -Identity $resolvedGrp -Members $sam -ErrorAction Stop
}
Write-Output "Created Active Directory user $sam"
`, psQuote(spec.SAMAccountName), psQuote(spec.DisplayName), chg, psQuote(spec.UserPrincipalName),
		psQuote(spec.Email), psQuote(spec.Department), psQuote(spec.Title), psQuote(spec.OUDN), strings.Join(quotedGroups, ", ")), nil
}

// ManageADUserSpec describes a lifecycle mutation on an existing AD user.
type ManageADUserSpec struct {
	SAMAccountName        string
	Action                string // enable | disable | unlock | reset_password | move_ou | offboard
	TargetOUDN            string
	ChangePasswordAtLogon bool
}

// BuildManageADUserScript generates an Ed25519-signable AD user lifecycle script.
func BuildManageADUserScript(spec ManageADUserSpec) (string, error) {
	if err := ValidateADIdentifier(spec.SAMAccountName); err != nil {
		return "", err
	}
	samQ := psQuote(spec.SAMAccountName)
	act := strings.ToLower(strings.TrimSpace(spec.Action))
	switch act {
	case "enable":
		return fmt.Sprintf(`$ErrorActionPreference = 'Stop'
Import-Module ActiveDirectory -ErrorAction Stop
Enable-ADAccount -Identity %s -ErrorAction Stop
Write-Output "Enabled AD user %s"
`, samQ, spec.SAMAccountName), nil
	case "disable":
		return fmt.Sprintf(`$ErrorActionPreference = 'Stop'
Import-Module ActiveDirectory -ErrorAction Stop
Disable-ADAccount -Identity %s -ErrorAction Stop
Write-Output "Disabled AD user %s"
`, samQ, spec.SAMAccountName), nil
	case "unlock":
		return fmt.Sprintf(`$ErrorActionPreference = 'Stop'
Import-Module ActiveDirectory -ErrorAction Stop
Unlock-ADAccount -Identity %s -ErrorAction Stop
Write-Output "Unlocked AD user %s"
`, samQ, spec.SAMAccountName), nil
	case "reset_password":
		chg := "$true"
		if !spec.ChangePasswordAtLogon {
			chg = "$false"
		}
		return fmt.Sprintf(`$ErrorActionPreference = 'Stop'
Import-Module ActiveDirectory -ErrorAction Stop
$pw = $env:RMM_AD_PASS
if ([string]::IsNullOrEmpty($pw)) { throw 'RMM_AD_PASS environment variable missing' }
$secPw = ConvertTo-SecureString -String $pw -AsPlainText -Force
Set-ADAccountPassword -Identity %s -Reset -NewPassword $secPw -ErrorAction Stop
Set-ADUser -Identity %s -ChangePasswordAtLogon %s -ErrorAction Stop
Write-Output "Reset password for AD user %s"
`, samQ, samQ, chg, spec.SAMAccountName), nil
	case "move_ou":
		if err := ValidateDN(spec.TargetOUDN); err != nil {
			return "", err
		}
		return fmt.Sprintf(`$ErrorActionPreference = 'Stop'
Import-Module ActiveDirectory -ErrorAction Stop
$u = Get-ADUser -Identity %s -ErrorAction Stop
Move-ADObject -Identity $u.DistinguishedName -TargetPath %s -ErrorAction Stop
Write-Output "Moved AD user %s to %s"
`, samQ, psQuote(spec.TargetOUDN), spec.SAMAccountName, spec.TargetOUDN), nil
	case "offboard":
		if strings.TrimSpace(spec.TargetOUDN) != "" {
			if err := ValidateDN(spec.TargetOUDN); err != nil {
				return "", err
			}
		}
		return fmt.Sprintf(`$ErrorActionPreference = 'Stop'
Import-Module ActiveDirectory -ErrorAction Stop
$u = Get-ADUser -Identity %s -Properties MemberOf -ErrorAction Stop
Disable-ADAccount -Identity $u.SamAccountName -ErrorAction Stop
$pw = $env:RMM_AD_PASS
if (-not [string]::IsNullOrEmpty($pw)) {
  $secPw = ConvertTo-SecureString -String $pw -AsPlainText -Force
  Set-ADAccountPassword -Identity $u.SamAccountName -Reset -NewPassword $secPw -ErrorAction Stop
}
$removed = 0
foreach ($gdn in @($u.MemberOf)) {
  try {
    Remove-ADGroupMember -Identity $gdn -Members $u.SamAccountName -Confirm:$false -ErrorAction Stop
    $removed++
  } catch {}
}
$targetOU = %s
if (-not [string]::IsNullOrWhiteSpace($targetOU)) {
  Move-ADObject -Identity $u.DistinguishedName -TargetPath $targetOU -ErrorAction Stop
}
Write-Output "Offboarded AD user $($u.SamAccountName) (disabled, password scrambled, removed from $removed group(s))"
`, samQ, psQuote(spec.TargetOUDN)), nil
	default:
		return "", fmt.Errorf("unsupported AD user action %q", spec.Action)
	}
}

// BuildManageADGroupMemberScript adds or removes a member from an AD group.
func BuildManageADGroupMemberScript(groupName, memberSAM, action string) (string, error) {
	if err := ValidateADIdentifier(groupName); err != nil {
		return "", err
	}
	if err := ValidateADIdentifier(memberSAM); err != nil {
		return "", err
	}
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "add":
		return fmt.Sprintf(`$ErrorActionPreference = 'Stop'
Import-Module ActiveDirectory -ErrorAction Stop
`+psResolveADGroupHelper+`
$resolvedGrp = Resolve-RmmADGroup -GroupName %s
Add-ADGroupMember -Identity $resolvedGrp -Members %s -ErrorAction Stop
Write-Output "Added %s to AD group $($resolvedGrp.Name)"
`, psQuote(groupName), psQuote(memberSAM), memberSAM), nil
	case "remove":
		return fmt.Sprintf(`$ErrorActionPreference = 'Stop'
Import-Module ActiveDirectory -ErrorAction Stop
`+psResolveADGroupHelper+`
$resolvedGrp = Resolve-RmmADGroup -GroupName %s
Remove-ADGroupMember -Identity $resolvedGrp -Members %s -Confirm:$false -ErrorAction Stop
Write-Output "Removed %s from AD group $($resolvedGrp.Name)"
`, psQuote(groupName), psQuote(memberSAM), memberSAM), nil
	default:
		return "", fmt.Errorf("unsupported group membership action %q (expected add|remove)", action)
	}
}

// BuildManageADComputerScript enables, disables, moves, or deletes an AD computer object.
func BuildManageADComputerScript(computerName, action, targetOUDN string) (string, error) {
	if err := ValidateADIdentifier(computerName); err != nil {
		return "", err
	}
	cQ := psQuote(computerName)
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "enable":
		return fmt.Sprintf(`$ErrorActionPreference = 'Stop'
Import-Module ActiveDirectory -ErrorAction Stop
Enable-ADAccount -Identity (Get-ADComputer -Identity %s -ErrorAction Stop) -ErrorAction Stop
Write-Output "Enabled AD computer %s"
`, cQ, computerName), nil
	case "disable":
		return fmt.Sprintf(`$ErrorActionPreference = 'Stop'
Import-Module ActiveDirectory -ErrorAction Stop
Disable-ADAccount -Identity (Get-ADComputer -Identity %s -ErrorAction Stop) -ErrorAction Stop
Write-Output "Disabled AD computer %s"
`, cQ, computerName), nil
	case "move_ou":
		if err := ValidateDN(targetOUDN); err != nil {
			return "", err
		}
		return fmt.Sprintf(`$ErrorActionPreference = 'Stop'
Import-Module ActiveDirectory -ErrorAction Stop
$c = Get-ADComputer -Identity %s -ErrorAction Stop
Move-ADObject -Identity $c.DistinguishedName -TargetPath %s -ErrorAction Stop
Write-Output "Moved AD computer %s to %s"
`, cQ, psQuote(targetOUDN), computerName, targetOUDN), nil
	case "delete":
		return fmt.Sprintf(`$ErrorActionPreference = 'Stop'
Import-Module ActiveDirectory -ErrorAction Stop
Remove-ADComputer -Identity %s -Confirm:$false -ErrorAction Stop
Write-Output "Deleted AD computer %s"
`, cQ, computerName), nil
	default:
		return "", fmt.Errorf("unsupported AD computer action %q", action)
	}
}

// BuildRestoreADObjectScript restores a deleted object from the AD Recycle Bin by ObjectGUID.
func BuildRestoreADObjectScript(objectGUID string) (string, error) {
	if err := ValidateGUID(objectGUID); err != nil {
		return "", err
	}
	return fmt.Sprintf(`$ErrorActionPreference = 'Stop'
Import-Module ActiveDirectory -ErrorAction Stop
Restore-ADObject -Identity %s -ErrorAction Stop
Write-Output "Restored AD object %s from Recycle Bin"
`, psQuote(strings.TrimSpace(objectGUID)), strings.TrimSpace(objectGUID)), nil
}

// BuildBackupGPOScript backs up an Active Directory GPO, zips it, and uploads it via presigned S3 PUT URL.
func BuildBackupGPOScript(gpoGUID, presignedPutURL string) (string, error) {
	if err := ValidateGUID(gpoGUID); err != nil {
		return "", err
	}
	if !strings.HasPrefix(presignedPutURL, "http://") && !strings.HasPrefix(presignedPutURL, "https://") {
		return "", fmt.Errorf("invalid presigned S3 upload URL")
	}
	return fmt.Sprintf(`$ErrorActionPreference = 'Stop'
Import-Module GroupPolicy -ErrorAction Stop
$guid = %s
$gpo = Get-GPO -Guid $guid -ErrorAction Stop
$tmpDir = Join-Path $env:TEMP ("rmm-gpo-" + [guid]::NewGuid().ToString('N'))
$zipPath = $tmpDir + ".zip"
New-Item -ItemType Directory -Path $tmpDir -Force | Out-Null
try {
  Backup-GPO -Guid $gpo.Id -Path $tmpDir -ErrorAction Stop | Out-Null
  Compress-Archive -Path (Join-Path $tmpDir '*') -DestinationPath $zipPath -Force
  $fi = Get-Item $zipPath
  $sha = (Get-FileHash -Path $zipPath -Algorithm SHA256).Hash.ToLowerInvariant()
  Invoke-WebRequest -Uri %s -Method Put -InFile $zipPath -ContentType 'application/zip' -UseBasicParsing -ErrorAction Stop | Out-Null
  $out = [ordered]@{
    gpo_guid   = [string]$gpo.Id
    gpo_name   = [string]$gpo.DisplayName
    size_bytes = [int64]$fi.Length
    sha256     = $sha
  }
  Write-Output ("`+GPOBackupMarker+`" + ($out | ConvertTo-Json -Depth 4 -Compress))
} finally {
  Remove-Item -Path $tmpDir -Recurse -Force -ErrorAction SilentlyContinue
  Remove-Item -Path $zipPath -Force -ErrorAction SilentlyContinue
}
`, psQuote(strings.TrimSpace(gpoGUID)), psQuote(presignedPutURL)), nil
}

// BuildEndpointRSOPScript collects Applied Group Policy (RSOP) summary from any Windows endpoint.
func BuildEndpointRSOPScript() string {
	return `$ErrorActionPreference = 'Stop'
$raw = & gpresult.exe /Scope Computer /R 2>&1 | Out-String
Write-Output $raw
`
}
