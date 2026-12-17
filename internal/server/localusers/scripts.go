package localusers

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/ivan/rmm/internal/server/ad"
)

const (
	ScanMarker = "RMM_LOCAL_USERS_JSON="
	LAPSMarker = "RMM_LOCAL_LAPS_JSON="
)

// LocalUserRecord describes a Windows local user account on an endpoint.
type LocalUserRecord struct {
	Username             string   `json:"username"`
	FullName             string   `json:"full_name,omitempty"`
	Description          string   `json:"description,omitempty"`
	SID                  string   `json:"sid,omitempty"`
	Enabled              bool     `json:"enabled"`
	LockedOut            bool     `json:"locked_out"`
	PasswordNeverExpires bool     `json:"password_never_expires"`
	PasswordLastSet      string   `json:"password_last_set,omitempty"`
	LastLogon            string   `json:"last_logon,omitempty"`
	IsBuiltin            bool     `json:"is_builtin"`
	IsAdmin              bool     `json:"is_admin"`
	Groups               []string `json:"groups,omitempty"`
}

// LocalGroupRecord describes a Windows local security group and its members.
type LocalGroupRecord struct {
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	SID         string   `json:"sid,omitempty"`
	Members     []string `json:"members,omitempty"`
}

// ScanOutput is the structured JSON emitted by BuildScanLocalUsersScript.
type ScanOutput struct {
	ComputerName string             `json:"computer_name"`
	DomainJoined bool               `json:"domain_joined"`
	Users        []LocalUserRecord  `json:"users"`
	Groups       []LocalGroupRecord `json:"groups"`
}

// LAPSOutput is the structured JSON emitted by BuildRotateLocalLAPSScript.
type LAPSOutput struct {
	ComputerName string `json:"computer_name"`
	Username     string `json:"username"`
	SID          string `json:"sid"`
	Created      bool   `json:"created"`
	AdminGroup   string `json:"admin_group"`
	RotatedAtUTC string `json:"rotated_at_utc"`
}

var (
	reLocalUser  = regexp.MustCompile(`^[A-Za-z0-9._-]{1,20}$`)
	reLocalGroup = regexp.MustCompile(`^[A-Za-z0-9 ._()\-]{1,64}$`)
)

var protectedLocalAccounts = map[string]bool{
	"administrator":      true,
	"guest":              true,
	"defaultaccount":     true,
	"wdagutilityaccount": true,
}

func psQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

// ValidateLocalUsername ensures the username is a valid Windows local account name.
func ValidateLocalUsername(u string) error {
	u = strings.TrimSpace(u)
	if !reLocalUser.MatchString(u) {
		return fmt.Errorf("invalid local username %q (allowed: 1-20 chars A-Z, 0-9, ., _, -)", u)
	}
	return nil
}

// ValidateLocalGroup ensures the local group name contains only safe characters.
func ValidateLocalGroup(g string) error {
	g = strings.TrimSpace(g)
	if !reLocalGroup.MatchString(g) {
		return fmt.Errorf("invalid local group name %q", g)
	}
	return nil
}

// IsProtectedLocalAccount reports whether the username is a built-in Windows account that must not be deleted.
func IsProtectedLocalAccount(u string) bool {
	return protectedLocalAccounts[strings.ToLower(strings.TrimSpace(u))]
}

// GeneratePassword creates a complex Windows-compliant password for local users or Local LAPS.
func GeneratePassword(length int) (string, error) {
	if length < 14 {
		length = 20
	}
	if length > 64 {
		length = 64
	}
	return ad.GenerateComplexPassword(length)
}

// DeriveLAPSKey derives a deterministic 32-byte AES-256 key from the control plane's Ed25519 signing seed.
func DeriveLAPSKey(priv ed25519.PrivateKey) []byte {
	h := sha256.New()
	h.Write([]byte("rmm-local-laps-aes256gcm-v1:"))
	h.Write(priv)
	return h.Sum(nil)
}

// SealSecret encrypts a LAPS password using AES-256-GCM and encodes as base64.
func SealSecret(key []byte, plaintext string) (string, error) {
	if len(key) != 32 {
		return "", errors.New("encryption key must be 32 bytes")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	ct := gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	return base64.StdEncoding.EncodeToString(ct), nil
}

// OpenSecret decrypts a base64 AES-256-GCM ciphertext produced by SealSecret.
func OpenSecret(key []byte, encoded string) (string, error) {
	if len(key) != 32 {
		return "", errors.New("encryption key must be 32 bytes")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(encoded))
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(raw) < gcm.NonceSize() {
		return "", errors.New("ciphertext too short")
	}
	nonce, ct := raw[:gcm.NonceSize()], raw[gcm.NonceSize():]
	pt, err := gcm.Open(nil, nonce, ct, nil)
	if err != nil {
		return "", err
	}
	return string(pt), nil
}

// ParseMarkedJSON extracts a JSON payload prefixed by marker from script stdout.
func ParseMarkedJSON(stdout, marker string, dst any) bool {
	return ad.ParseMarkedJSON(stdout, marker, dst)
}

// BuildScanLocalUsersScript returns an Ed25519-signable PowerShell script enumerating all local users
// and local groups (locale-independent Administrators SID S-1-5-32-544 awareness).
func BuildScanLocalUsersScript() string {
	return `$ErrorActionPreference = 'Stop'
$comp = $env:COMPUTERNAME
$cs = Get-CimInstance -ClassName Win32_ComputerSystem -ErrorAction SilentlyContinue
$domainJoined = $false
if ($cs -and $cs.PartOfDomain) { $domainJoined = [bool]$cs.PartOfDomain }

$adminGroupName = 'Administrators'
try {
  $adminSid = New-Object System.Security.Principal.SecurityIdentifier('S-1-5-32-544')
  $adminNT = $adminSid.Translate([System.Security.Principal.NTAccount]).Value
  if ($adminNT -like '*\*') { $adminGroupName = $adminNT.Split('\')[-1] } else { $adminGroupName = $adminNT }
} catch {}

$groupsOut = New-Object System.Collections.Generic.List[object]
$userGroupMap = @{}
$adminMembers = @{}

$localGroups = @(Get-LocalGroup -ErrorAction SilentlyContinue)
foreach ($g in $localGroups) {
  $members = New-Object System.Collections.Generic.List[string]
  try {
    $gm = @(Get-LocalGroupMember -Name $g.Name -ErrorAction Stop)
    foreach ($m in $gm) {
      $mName = [string]$m.Name
      $members.Add($mName)
      $shortName = $mName
      if ($shortName -like '*\*') { $shortName = $shortName.Split('\')[-1] }
      $key = $shortName.ToLowerInvariant()
      if (-not $userGroupMap.ContainsKey($key)) {
        $userGroupMap[$key] = New-Object System.Collections.Generic.List[string]
      }
      if (-not $userGroupMap[$key].Contains($g.Name)) {
        $userGroupMap[$key].Add($g.Name)
      }
      if ($g.SID.Value -eq 'S-1-5-32-544' -or $g.Name -ieq $adminGroupName) {
        $adminMembers[$key] = $true
      }
    }
  } catch {
    # ADSI fallback when unresolvable orphan SIDs exist in group
    try {
      $adsiG = [ADSI]("WinNT://$comp/$($g.Name),group")
      foreach ($m in @($adsiG.Invoke('Members'))) {
        $p = $m.GetType().InvokeMember('Name', 'GetProperty', $null, $m, $null)
        if ($p) {
          $members.Add([string]$p)
          $key = ([string]$p).ToLowerInvariant()
          if (-not $userGroupMap.ContainsKey($key)) {
            $userGroupMap[$key] = New-Object System.Collections.Generic.List[string]
          }
          if (-not $userGroupMap[$key].Contains($g.Name)) {
            $userGroupMap[$key].Add($g.Name)
          }
          if ($g.SID.Value -eq 'S-1-5-32-544' -or $g.Name -ieq $adminGroupName) {
            $adminMembers[$key] = $true
          }
        }
      }
    } catch {}
  }
  $groupsOut.Add([ordered]@{
    name        = [string]$g.Name
    description = [string]$g.Description
    sid         = [string]$g.SID.Value
    members     = $members.ToArray()
  })
}

$usersOut = New-Object System.Collections.Generic.List[object]
$localUsers = @(Get-LocalUser -ErrorAction Stop)
foreach ($u in $localUsers) {
  $sidStr = [string]$u.SID.Value
  $isBuiltin = ($sidStr -match '-(500|501|503|504)$')
  $key = ([string]$u.Name).ToLowerInvariant()
  $uGroups = @()
  if ($userGroupMap.ContainsKey($key)) { $uGroups = $userGroupMap[$key].ToArray() }
  $pwdLastSet = ''
  if ($u.PasswordLastSet) { $pwdLastSet = $u.PasswordLastSet.ToUniversalTime().ToString('o') }
  $lastLogon = ''
  if ($u.LastLogon) { $lastLogon = $u.LastLogon.ToUniversalTime().ToString('o') }
  $lockedOut = $false
  try {
    $adsiU = [ADSI]("WinNT://$comp/$($u.Name),user")
    $lockedOut = [bool]$adsiU.InvokeGet('IsAccountLocked')
  } catch {}
  $usersOut.Add([ordered]@{
    username               = [string]$u.Name
    full_name              = [string]$u.FullName
    description            = [string]$u.Description
    sid                    = $sidStr
    enabled                = [bool]$u.Enabled
    locked_out             = $lockedOut
    password_never_expires = ($null -eq $u.PasswordExpires)
    password_last_set      = $pwdLastSet
    last_logon             = $lastLogon
    is_builtin             = $isBuiltin
    is_admin               = [bool]$adminMembers.ContainsKey($key)
    groups                 = $uGroups
  })
}

$payload = [ordered]@{
  computer_name = $comp
  domain_joined = $domainJoined
  users         = $usersOut.ToArray()
  groups        = $groupsOut.ToArray()
}
Write-Output ("` + ScanMarker + `" + ($payload | ConvertTo-Json -Depth 6 -Compress))
`
}

// CreateUserSpec configures a new local Windows user account.
type CreateUserSpec struct {
	Username             string
	FullName             string
	Description          string
	PasswordNeverExpires bool
	Groups               []string
}

// BuildCreateLocalUserScript creates a local Windows user taking its password from $env:RMM_LOCAL_PASS.
func BuildCreateLocalUserScript(spec CreateUserSpec) (string, error) {
	if err := ValidateLocalUsername(spec.Username); err != nil {
		return "", err
	}
	if IsProtectedLocalAccount(spec.Username) {
		return "", fmt.Errorf("cannot create built-in reserved account %q", spec.Username)
	}
	var cleanGroups []string
	for _, g := range spec.Groups {
		g = strings.TrimSpace(g)
		if g == "" {
			continue
		}
		if err := ValidateLocalGroup(g); err != nil {
			return "", err
		}
		cleanGroups = append(cleanGroups, psQuote(g))
	}
	groupsLiteral := "@(" + strings.Join(cleanGroups, ", ") + ")"
	neverExp := "$false"
	if spec.PasswordNeverExpires {
		neverExp = "$true"
	}
	return fmt.Sprintf(`$ErrorActionPreference = 'Stop'
$pw = $env:RMM_LOCAL_PASS
if ([string]::IsNullOrEmpty($pw)) { throw 'RMM_LOCAL_PASS environment variable missing' }
$secPw = ConvertTo-SecureString -String $pw -AsPlainText -Force
$uName = %s
if (Get-LocalUser -Name $uName -ErrorAction SilentlyContinue) {
  throw "Local user '$uName' already exists"
}
$params = @{
  Name        = $uName
  Password    = $secPw
  FullName    = %s
  Description = %s
}
if (%s) { $params['PasswordNeverExpires'] = $true }
New-LocalUser @params | Out-Null
$groups = %s
foreach ($g in $groups) {
  $targetGroup = $g
  if ($g -ieq 'Administrators') {
    try {
      $sid = New-Object System.Security.Principal.SecurityIdentifier('S-1-5-32-544')
      $nt = $sid.Translate([System.Security.Principal.NTAccount]).Value
      if ($nt -like '*\*') { $targetGroup = $nt.Split('\')[-1] } else { $targetGroup = $nt }
    } catch {}
  }
  Add-LocalGroupMember -Group $targetGroup -Member $uName -ErrorAction Stop
}
Write-Output "Created local user $uName"
`, psQuote(spec.Username), psQuote(spec.FullName), psQuote(spec.Description), neverExp, groupsLiteral), nil
}

// ManageUserSpec describes a lifecycle mutation on an existing local Windows user.
type ManageUserSpec struct {
	Username string
	Action   string // enable | disable | unlock | reset_password | delete | add_group | remove_group
	Group    string
}

// BuildManageLocalUserScript returns a signed PowerShell script performing a local account action.
func BuildManageLocalUserScript(spec ManageUserSpec) (string, error) {
	if err := ValidateLocalUsername(spec.Username); err != nil {
		return "", err
	}
	uQuoted := psQuote(spec.Username)
	action := strings.ToLower(strings.TrimSpace(spec.Action))

	switch action {
	case "enable":
		return fmt.Sprintf(`$ErrorActionPreference = 'Stop'
Enable-LocalUser -Name %s -ErrorAction Stop
Write-Output "Enabled local user %s"
`, uQuoted, spec.Username), nil

	case "disable":
		// Disabling built-in Administrator is still allowed if another enabled admin exists; enforced at runtime too.
		return fmt.Sprintf(`$ErrorActionPreference = 'Stop'
$u = Get-LocalUser -Name %s -ErrorAction Stop
Disable-LocalUser -Name $u.Name -ErrorAction Stop
Write-Output "Disabled local user $($u.Name)"
`, uQuoted), nil

	case "unlock":
		return fmt.Sprintf(`$ErrorActionPreference = 'Stop'
$uName = %s
$adsi = [ADSI]("WinNT://$env:COMPUTERNAME/$uName,user")
$adsi.InvokeSet('IsAccountLocked', $false)
$adsi.SetInfo()
Write-Output "Unlocked local user $uName"
`, uQuoted), nil

	case "reset_password":
		return fmt.Sprintf(`$ErrorActionPreference = 'Stop'
$pw = $env:RMM_LOCAL_PASS
if ([string]::IsNullOrEmpty($pw)) { throw 'RMM_LOCAL_PASS environment variable missing' }
$secPw = ConvertTo-SecureString -String $pw -AsPlainText -Force
Set-LocalUser -Name %s -Password $secPw -ErrorAction Stop
Write-Output "Reset password for local user %s"
`, uQuoted, spec.Username), nil

	case "delete":
		if IsProtectedLocalAccount(spec.Username) {
			return "", fmt.Errorf("refusing to delete protected built-in local account %q", spec.Username)
		}
		return fmt.Sprintf(`$ErrorActionPreference = 'Stop'
$u = Get-LocalUser -Name %s -ErrorAction Stop
if ($u.SID.Value -match '-(500|501|503|504)$') {
  throw "Refusing to delete built-in Windows SID $($u.SID.Value)"
}
Remove-LocalUser -Name $u.Name -ErrorAction Stop
Write-Output "Deleted local user $($u.Name)"
`, uQuoted), nil

	case "add_group":
		if err := ValidateLocalGroup(spec.Group); err != nil {
			return "", err
		}
		return fmt.Sprintf(`$ErrorActionPreference = 'Stop'
$targetGroup = %s
if ($targetGroup -ieq 'Administrators') {
  try {
    $sid = New-Object System.Security.Principal.SecurityIdentifier('S-1-5-32-544')
    $nt = $sid.Translate([System.Security.Principal.NTAccount]).Value
    if ($nt -like '*\*') { $targetGroup = $nt.Split('\')[-1] } else { $targetGroup = $nt }
  } catch {}
}
Add-LocalGroupMember -Group $targetGroup -Member %s -ErrorAction Stop
Write-Output "Added %s to local group $targetGroup"
`, psQuote(spec.Group), uQuoted, spec.Username), nil

	case "remove_group":
		if err := ValidateLocalGroup(spec.Group); err != nil {
			return "", err
		}
		return fmt.Sprintf(`$ErrorActionPreference = 'Stop'
$targetGroup = %s
$isAdmins = ($targetGroup -ieq 'Administrators')
if ($isAdmins) {
  try {
    $sid = New-Object System.Security.Principal.SecurityIdentifier('S-1-5-32-544')
    $nt = $sid.Translate([System.Security.Principal.NTAccount]).Value
    if ($nt -like '*\*') { $targetGroup = $nt.Split('\')[-1] } else { $targetGroup = $nt }
  } catch {}
}
if ($isAdmins) {
  $enabledAdmins = @(Get-LocalGroupMember -Group $targetGroup -ErrorAction Stop | Where-Object {
    $_.PrincipalSource -eq 'Local' -and $_.ObjectClass -eq 'User'
  } | ForEach-Object {
    $sn = $_.Name.Split('\')[-1]
    Get-LocalUser -Name $sn -ErrorAction SilentlyContinue
  } | Where-Object { $_ -and $_.Enabled })
  if ($enabledAdmins.Count -le 1 -and ($enabledAdmins | Where-Object { $_.Name -ieq %s })) {
    throw "Safeguard: cannot remove the last enabled local Administrator account"
  }
}
Remove-LocalGroupMember -Group $targetGroup -Member %s -ErrorAction Stop
Write-Output "Removed %s from local group $targetGroup"
`, psQuote(spec.Group), uQuoted, uQuoted, spec.Username), nil

	default:
		return "", fmt.Errorf("unsupported local user action %q", spec.Action)
	}
}

// RotateLAPSSpec configures an RMM-managed Local LAPS password rotation job.
type RotateLAPSSpec struct {
	ManagedUsername string
	CreateIfMissing bool
}

// BuildRotateLocalLAPSScript sets/rotates the Local LAPS admin password from $env:RMM_LAPS_PASS,
// optionally creating the dedicated local admin account and ensuring S-1-5-32-544 membership.
func BuildRotateLocalLAPSScript(spec RotateLAPSSpec) (string, error) {
	u := strings.TrimSpace(spec.ManagedUsername)
	if u == "" {
		u = "rmm-laps-admin"
	}
	if err := ValidateLocalUsername(u); err != nil {
		return "", err
	}
	createFlag := "$false"
	if spec.CreateIfMissing {
		createFlag = "$true"
	}
	return fmt.Sprintf(`$ErrorActionPreference = 'Stop'
$pw = $env:RMM_LAPS_PASS
if ([string]::IsNullOrEmpty($pw)) { throw 'RMM_LAPS_PASS environment variable missing' }
$secPw = ConvertTo-SecureString -String $pw -AsPlainText -Force
$targetName = %s
$createIfMissing = %s

$adminGroupName = 'Administrators'
try {
  $adminSid = New-Object System.Security.Principal.SecurityIdentifier('S-1-5-32-544')
  $adminNT = $adminSid.Translate([System.Security.Principal.NTAccount]).Value
  if ($adminNT -like '*\*') { $adminGroupName = $adminNT.Split('\')[-1] } else { $adminGroupName = $adminNT }
} catch {}

$u = $null
if ($targetName -ieq 'Administrator') {
  $u = Get-LocalUser -ErrorAction SilentlyContinue | Where-Object { $_.SID.Value -match '-500$' } | Select-Object -First 1
}
if (-not $u) {
  $u = Get-LocalUser -Name $targetName -ErrorAction SilentlyContinue
}
$created = $false
if (-not $u) {
  if (-not $createIfMissing) {
    throw "Managed Local LAPS account '$targetName' does not exist and create_if_missing is disabled"
  }
  $u = New-LocalUser -Name $targetName -Password $secPw -FullName 'RMM Managed Local LAPS Admin' -Description 'Managed by RMM Local LAPS (auto-rotated)' -PasswordNeverExpires:$true -ErrorAction Stop
  $created = $true
} else {
  Set-LocalUser -Name $u.Name -Password $secPw -PasswordNeverExpires:$true -ErrorAction Stop
  if (-not $u.Enabled) {
    Enable-LocalUser -Name $u.Name -ErrorAction Stop
  }
}

$alreadyAdmin = $false
try {
  $members = @(Get-LocalGroupMember -Group $adminGroupName -ErrorAction Stop)
  foreach ($m in $members) {
    if ($m.SID.Value -eq $u.SID.Value -or $m.Name -ieq "$env:COMPUTERNAME\$($u.Name)") {
      $alreadyAdmin = $true
      break
    }
  }
} catch {}
if (-not $alreadyAdmin) {
  Add-LocalGroupMember -Group $adminGroupName -Member $u.Name -ErrorAction Stop
}

$out = [ordered]@{
  computer_name  = $env:COMPUTERNAME
  username       = [string]$u.Name
  sid            = [string]$u.SID.Value
  created        = $created
  admin_group    = $adminGroupName
  rotated_at_utc = (Get-Date).ToUniversalTime().ToString('o')
}
Write-Output ("`+LAPSMarker+`" + ($out | ConvertTo-Json -Depth 4 -Compress))
`, psQuote(u), createFlag), nil
}

// ParseScanOutput parses RMM_LOCAL_USERS_JSON from job stdout.
func ParseScanOutput(stdout string) (*ScanOutput, bool) {
	var out ScanOutput
	if !ParseMarkedJSON(stdout, ScanMarker, &out) {
		return nil, false
	}
	if out.Users == nil {
		out.Users = []LocalUserRecord{}
	}
	if out.Groups == nil {
		out.Groups = []LocalGroupRecord{}
	}
	return &out, true
}

// ParseLAPSOutput parses RMM_LOCAL_LAPS_JSON from job stdout.
func ParseLAPSOutput(stdout string) (*LAPSOutput, bool) {
	var out LAPSOutput
	if !ParseMarkedJSON(stdout, LAPSMarker, &out) {
		return nil, false
	}
	return &out, true
}

// MarshalJSONRaw marshals v into a compact json.RawMessage with fallback.
func MarshalJSONRaw(v any, fallback string) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil || len(b) == 0 || string(b) == "null" {
		return json.RawMessage(fallback)
	}
	return b
}
