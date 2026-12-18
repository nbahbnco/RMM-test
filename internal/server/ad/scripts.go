package ad

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"strings"
	"time"
)

// RolePreset defines a curated Windows Server role administration template for JIT AD accounts.
type RolePreset struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Groups      []string `json:"groups"`
	Tier0       bool     `json:"tier0"`
	Protocols   []string `json:"protocols"` // RDP, RPC, WinRM, MMC
}

// BuiltinRolePresets lists the standard Windows Server role presets for RDP & RPC administration.
func BuiltinRolePresets() []RolePreset {
	return []RolePreset{
		{
			ID:          "server_admin_rdp_rpc",
			Name:        "Windows Server Role Admin (RDP + RPC)",
			Description: "Day-to-day Windows Server role management over Kerberos RDP, MMC, WMI/RPC, and WinRM without full Domain Admin.",
			Groups:      []string{"Remote Desktop Users", "Server Operators"},
			Tier0:       false,
			Protocols:   []string{"RDP", "RPC", "MMC", "WinRM"},
		},
		{
			ID:          "dns_dhcp_admin",
			Name:        "DNS & DHCP Server Role Admin",
			Description: "Delegated management of Windows DNS Server and DHCP Server roles via RSAT/MMC/RPC and RDP.",
			Groups:      []string{"Remote Desktop Users", "DNSAdmins", "DHCP Administrators"},
			Tier0:       false,
			Protocols:   []string{"RDP", "RPC", "MMC"},
		},
		{
			ID:          "backup_storage_admin",
			Name:        "Backup & Storage Operator",
			Description: "Server backup, volume shadow copy, and file services maintenance via RDP and RPC.",
			Groups:      []string{"Remote Desktop Users", "Backup Operators"},
			Tier0:       false,
			Protocols:   []string{"RDP", "RPC"},
		},
		{
			ID:          "domain_admin_tier0",
			Name:        "Domain Admin (Tier-0 Full Control)",
			Description: "Full Active Directory & member server control (AD DS, GPO, Failover Cluster, Hyper-V, IIS, RPC/RDP). Subject to Tier-0 Four-Eyes approval when enabled.",
			Groups:      []string{"Domain Admins"},
			Tier0:       true,
			Protocols:   []string{"RDP", "RPC", "MMC", "WinRM", "LDAP"},
		},
	}
}

var tier0GroupSet = map[string]bool{
	"domain admins":               true,
	"enterprise admins":           true,
	"schema admins":               true,
	"administrators":              true,
	"account operators":           true,
	"group policy creator owners": true,
	"dnsadmins":                   false,
}

// IsTier0Groups returns true if any requested AD group is a Tier-0 control-plane group.
func IsTier0Groups(groups []string) bool {
	for _, g := range groups {
		if tier0GroupSet[strings.ToLower(strings.TrimSpace(g))] {
			return true
		}
	}
	return false
}

// GenerateComplexPassword creates an AD-policy-compliant password (guarantees upper, lower, digit, symbol).
func GenerateComplexPassword(length int) (string, error) {
	if length < 16 {
		length = 20
	}
	const (
		upper  = "ABCDEFGHJKLMNPQRSTUVWXYZ"
		lower  = "abcdefghijkmnopqrstuvwxyz"
		digits = "23456789"
		symbol = "!@#%^&*-_+="
	)
	all := upper + lower + digits + symbol
	pick := func(charset string) (byte, error) {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(charset))))
		if err != nil {
			return 0, err
		}
		return charset[n.Int64()], nil
	}

	buf := make([]byte, length)
	sets := []string{upper, lower, digits, symbol}
	for i, cs := range sets {
		ch, err := pick(cs)
		if err != nil {
			return "", err
		}
		buf[i] = ch
	}
	for i := len(sets); i < length; i++ {
		ch, err := pick(all)
		if err != nil {
			return "", err
		}
		buf[i] = ch
	}
	// Fisher-Yates shuffle with crypto/rand
	for i := len(buf) - 1; i > 0; i-- {
		jBig, err := rand.Int(rand.Reader, big.NewInt(int64(i+1)))
		if err != nil {
			return "", err
		}
		j := int(jBig.Int64())
		buf[i], buf[j] = buf[j], buf[i]
	}
	return string(buf), nil
}

var samSafeRe = regexp.MustCompile(`[^a-zA-Z0-9._-]`)

// GenerateSAMAccountName builds a NetBIOS/SAM-safe username (<= 20 chars) like "rmm-jit-a1b2c3".
func GenerateSAMAccountName(prefix string) (string, error) {
	prefix = strings.ToLower(strings.TrimSpace(prefix))
	prefix = samSafeRe.ReplaceAllString(prefix, "")
	if prefix == "" {
		prefix = "rmm-jit-"
	}
	if len(prefix) > 12 {
		prefix = prefix[:12]
	}
	const hexChars = "abcdefghijklmnopqrstuvwxyz0123456789"
	suffixLen := 20 - len(prefix)
	if suffixLen > 6 {
		suffixLen = 6
	}
	if suffixLen < 4 {
		suffixLen = 4
		prefix = prefix[:16]
	}
	b := make([]byte, suffixLen)
	for i := range b {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(hexChars))))
		if err != nil {
			return "", err
		}
		b[i] = hexChars[n.Int64()]
	}
	return prefix + string(b), nil
}

// psResolveADGroupHelper defines a PowerShell helper that resolves an AD group by name
// or by canonical well-known SID/RID (supporting non-English Windows Server locales like Spanish/French/German).
const psResolveADGroupHelper = `function Resolve-RmmADGroup {
    param([string]$GroupName)
    try { return (Get-ADGroup -Identity $GroupName -ErrorAction Stop) } catch {}
    $domSid = ''
    try { $domSid = [string](Get-ADDomain -ErrorAction Stop).DomainSID } catch {}
    $rootSid = $domSid
    try { $rootSid = [string](Get-ADDomain -Identity (Get-ADForest -ErrorAction Stop).RootDomain -ErrorAction Stop).DomainSID } catch {}
    $wellKnown = @{
        'administrators'              = 'S-1-5-32-544'
        'users'                       = 'S-1-5-32-545'
        'guests'                      = 'S-1-5-32-546'
        'account operators'           = 'S-1-5-32-548'
        'server operators'            = 'S-1-5-32-549'
        'print operators'             = 'S-1-5-32-550'
        'backup operators'            = 'S-1-5-32-551'
        'remote desktop users'        = 'S-1-5-32-555'
        'performance monitor users'   = 'S-1-5-32-558'
        'event log readers'           = 'S-1-5-32-573'
        'domain admins'               = if ($domSid) { "$domSid-512" } else { '' }
        'domain users'                = if ($domSid) { "$domSid-513" } else { '' }
        'schema admins'               = if ($rootSid) { "$rootSid-518" } else { '' }
        'enterprise admins'           = if ($rootSid) { "$rootSid-519" } else { '' }
        'group policy creator owners' = if ($domSid) { "$domSid-520" } else { '' }
    }
    $sid = $wellKnown[$GroupName.Trim().ToLowerInvariant()]
    if (-not [string]::IsNullOrWhiteSpace($sid)) {
        return (Get-ADGroup -Identity $sid -ErrorAction Stop)
    }
    throw "Active Directory group not found: $GroupName"
}
`

// psSingleQuote escapes a string safely for PowerShell single-quoted literals.
func psSingleQuote(s string) string {
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

var safeGroupRe = regexp.MustCompile(`^[a-zA-Z0-9 ._\-()]{1,128}$`)
var safeDNRe = regexp.MustCompile(`^[a-zA-Z0-9 =,._\-()]{3,256}$`)
var safeHostRe = regexp.MustCompile(`^[a-zA-Z0-9._\-]{1,64}$`)

type ProvisionSpec struct {
	SAMAccountName    string
	UserPrincipalName string
	DisplayName       string
	Description       string
	DomainDN          string
	OUDN              string
	Groups            []string
	ExpiresAtUTC      time.Time
	LogonWorkstations []string // optional NetBIOS hostnames to restrict RDP/RPC logon
}

type RevokeSpec struct {
	SAMAccountName    string
	DistinguishedName string
	DomainDN          string
	ExpiryAction      string // "delete" | "disable"
}

type ExtendSpec struct {
	SAMAccountName    string
	DistinguishedName string
	DomainDN          string
	NewExpiresAtUTC   time.Time
}

func validateGroups(groups []string) ([]string, error) {
	out := make([]string, 0, len(groups))
	seen := make(map[string]bool)
	for _, g := range groups {
		g = strings.TrimSpace(g)
		if g == "" {
			continue
		}
		if !safeGroupRe.MatchString(g) {
			return nil, fmt.Errorf("invalid AD group name %q", g)
		}
		k := strings.ToLower(g)
		if !seen[k] {
			seen[k] = true
			out = append(out, g)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("at least one AD security group is required")
	}
	return out, nil
}

// BuildDiscoverADScript generates a signed PowerShell script to discover AD Forest, Domain DN,
// Domain Controllers, Organizational Units, and Security Groups on a tenant DC or domain-joined server.
func BuildDiscoverADScript() string {
	return `$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [System.Text.Encoding]::UTF8

$cs = Get-CimInstance -ClassName Win32_ComputerSystem
$drInt = [int]$cs.DomainRole
$isDC = ($drInt -eq 4 -or $drInt -eq 5)
if (-not ([bool]$cs.PartOfDomain -or $isDC)) {
    throw "This endpoint is not joined to an Active Directory domain (DomainRole=$drInt)."
}

$domainName = [string]$cs.Domain
$forestName = ''
$domainDN = ''
$siteName = ''
$dcs = @()
$ous = @()
$groups = @()
$mode = 'adsi'

try {
    $dom = [System.DirectoryServices.ActiveDirectory.Domain]::GetComputerDomain()
    $domainName = [string]$dom.Name
    $forestName = [string]$dom.Forest.Name
    $domainDN = [string]$dom.GetDirectoryEntry().distinguishedName
    foreach ($dc in $dom.DomainControllers) { $dcs += [string]$dc.Name }
} catch {
    throw "Failed to contact Active Directory domain: $($_.Exception.Message)"
}
try { $siteName = [string][System.DirectoryServices.ActiveDirectory.ActiveDirectorySite]::GetComputerSite().Name } catch {}

if (Get-Module -ListAvailable -Name ActiveDirectory) {
    $mode = 'activedirectory_module'
    Import-Module ActiveDirectory -ErrorAction Stop
    $ous = @(Get-ADOrganizationalUnit -Filter * -SearchBase $domainDN -ErrorAction SilentlyContinue | Select-Object -First 100 | ForEach-Object { [string]$_.DistinguishedName })
    $groups = @(Get-ADGroup -Filter 'GroupCategory -eq "Security"' -SearchBase $domainDN -ErrorAction SilentlyContinue | Select-Object -First 200 | Sort-Object Name | ForEach-Object { [string]$_.Name })
} else {
    $root = New-Object System.DirectoryServices.DirectoryEntry("LDAP://$domainDN")
    $ouSearch = New-Object System.DirectoryServices.DirectorySearcher($root)
    $ouSearch.Filter = "(objectCategory=organizationalUnit)"
    $ouSearch.PageSize = 100
    $ouSearch.SizeLimit = 100
    [void]$ouSearch.PropertiesToLoad.Add("distinguishedName")
    foreach ($r in $ouSearch.FindAll()) {
        if ($r.Properties["distinguishedname"].Count -gt 0) { $ous += [string]$r.Properties["distinguishedname"][0] }
    }
    $grpSearch = New-Object System.DirectoryServices.DirectorySearcher($root)
    $grpSearch.Filter = "(&(objectCategory=group)(groupType:1.2.840.113556.1.4.803:=2147483648))"
    $grpSearch.PageSize = 200
    $grpSearch.SizeLimit = 200
    [void]$grpSearch.PropertiesToLoad.Add("name")
    foreach ($r in $grpSearch.FindAll()) {
        if ($r.Properties["name"].Count -gt 0) { $groups += [string]$r.Properties["name"][0] }
    }
    $groups = @($groups | Sort-Object -Unique)
}

$out = [PSCustomObject]@{
    domain_name = $domainName
    forest_name = $forestName
    domain_dn = $domainDN
    site_name = $siteName
    is_dc = [bool]$isDC
    mode = $mode
    domain_controllers = @($dcs)
    ous = @($ous)
    groups = @($groups)
}
Write-Output ("RMM_AD_DISCOVERY_JSON=" + ($out | ConvertTo-Json -Compress -Depth 4))
`
}

// BuildProvisionJITUserScript builds an Ed25519-signable PowerShell script that creates the ephemeral AD user
// using password from $env:RMM_JIT_PASS (never CLI args), sets AccountExpirationDate, optional LogonWorkstations,
// and adds the user to every requested AD security group.
func BuildProvisionJITUserScript(spec ProvisionSpec) (string, error) {
	sam := strings.TrimSpace(spec.SAMAccountName)
	if sam == "" || len(sam) > 20 || samSafeRe.MatchString(sam) {
		return "", fmt.Errorf("invalid sAMAccountName %q", sam)
	}
	groups, err := validateGroups(spec.Groups)
	if err != nil {
		return "", err
	}
	ouDN := strings.TrimSpace(spec.OUDN)
	if ouDN != "" && !safeDNRe.MatchString(ouDN) {
		return "", fmt.Errorf("invalid OU DN %q", ouDN)
	}
	domDN := strings.TrimSpace(spec.DomainDN)
	if domDN != "" && !safeDNRe.MatchString(domDN) {
		return "", fmt.Errorf("invalid Domain DN %q", domDN)
	}
	var workstations []string
	for _, w := range spec.LogonWorkstations {
		w = strings.TrimSpace(w)
		if w == "" {
			continue
		}
		if !safeHostRe.MatchString(w) {
			return "", fmt.Errorf("invalid workstation name %q", w)
		}
		// AD userWorkstations uses NetBIOS hostname (strip DNS suffix if present)
		if idx := strings.Index(w, "."); idx > 0 {
			w = w[:idx]
		}
		workstations = append(workstations, strings.ToUpper(w))
	}

	groupLiterals := make([]string, len(groups))
	for i, g := range groups {
		groupLiterals[i] = psSingleQuote(g)
	}
	wsCSV := strings.Join(workstations, ",")

	return fmt.Sprintf(`$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [System.Text.Encoding]::UTF8

$sam = %s
$upn = %s
$displayName = %s
$desc = %s
$targetOU = %s
$domainDN = %s
$expiresUTC = [DateTime]::Parse(%s).ToUniversalTime()
$groups = @(%s)
$workstations = %s

$plainPass = $env:RMM_JIT_PASS
if ([string]::IsNullOrEmpty($plainPass)) { throw "RMM_JIT_PASS environment variable is missing" }

if ([string]::IsNullOrWhiteSpace($domainDN)) {
    $dom = [System.DirectoryServices.ActiveDirectory.Domain]::GetComputerDomain()
    $domainDN = [string]$dom.GetDirectoryEntry().distinguishedName
}
if ([string]::IsNullOrWhiteSpace($upn)) {
    $dom = [System.DirectoryServices.ActiveDirectory.Domain]::GetComputerDomain()
    $upn = "$sam@$($dom.Name)"
}

$useModule = [bool](Get-Module -ListAvailable -Name ActiveDirectory)
$addedGroups = @()
$userDN = ''
$objGuid = ''
$userSid = ''

if ($useModule) {
    Import-Module ActiveDirectory -ErrorAction Stop
` + psResolveADGroupHelper + `
    $containerDN = "CN=Users,$domainDN"
    if (-not [string]::IsNullOrWhiteSpace($targetOU)) {
        try {
            $null = Get-ADOrganizationalUnit -Identity $targetOU -ErrorAction Stop
            $containerDN = $targetOU
        } catch {
            if ($targetOU -match '^OU=([^,]+),(.+)$') {
                $ouName = $Matches[1]
                $ouParent = $Matches[2]
                try {
                    New-ADOrganizationalUnit -Name $ouName -Path $ouParent -ProtectedFromAccidentalDeletion $false -ErrorAction Stop
                    $containerDN = $targetOU
                } catch {
                    $containerDN = "CN=Users,$domainDN"
                }
            }
        }
    }

    $secPass = ConvertTo-SecureString -String $plainPass -AsPlainText -Force
    $params = @{
        Name                   = $sam
        SamAccountName         = $sam
        UserPrincipalName      = $upn
        DisplayName            = $displayName
        Description            = $desc
        Path                   = $containerDN
        AccountPassword        = $secPass
        Enabled                = $true
        PasswordNeverExpires   = $false
        CannotChangePassword   = $true
        ChangePasswordAtLogon  = $false
        AccountExpirationDate  = $expiresUTC.ToLocalTime()
    }
    if (-not [string]::IsNullOrWhiteSpace($workstations)) {
        $params['LogonWorkstations'] = $workstations
    }
    New-ADUser @params -ErrorAction Stop
    $u = Get-ADUser -Identity $sam -Properties ObjectGUID, SID, DistinguishedName -ErrorAction Stop
    $userDN = [string]$u.DistinguishedName
    $objGuid = [string]$u.ObjectGUID
    $userSid = [string]$u.SID

    foreach ($g in $groups) {
        $resolvedGrp = Resolve-RmmADGroup -GroupName $g
        Add-ADGroupMember -Identity $resolvedGrp -Members $sam -ErrorAction Stop
        $addedGroups += [string]$resolvedGrp.Name
    }
} else {
    $containerDN = "CN=Users,$domainDN"
    if (-not [string]::IsNullOrWhiteSpace($targetOU)) {
        try {
            $testOU = New-Object System.DirectoryServices.DirectoryEntry("LDAP://$targetOU")
            if ($testOU.distinguishedName) { $containerDN = $targetOU }
        } catch {}
    }
    $container = New-Object System.DirectoryServices.DirectoryEntry("LDAP://$containerDN")
    $u = $container.Create("user", "CN=$sam")
    $u.Put("sAMAccountName", $sam)
    $u.Put("userPrincipalName", $upn)
    $u.Put("displayName", $displayName)
    $u.Put("description", $desc)
    if (-not [string]::IsNullOrWhiteSpace($workstations)) {
        $u.Put("userWorkstations", $workstations)
    }
    $u.SetInfo()
    $u.Invoke("SetPassword", @($plainPass))
    $u.Put("accountExpires", $expiresUTC.ToFileTimeUtc().ToString())
    # NORMAL_ACCOUNT (512) + PASSWD_CANT_CHANGE (64)
    $u.Put("userAccountControl", 576)
    $u.SetInfo()
    $userDN = [string]$u.distinguishedName
    $objGuid = ([Guid]$u.NativeGuid).ToString()

    $root = New-Object System.DirectoryServices.DirectoryEntry("LDAP://$domainDN")
    foreach ($g in $groups) {
        $search = New-Object System.DirectoryServices.DirectorySearcher($root)
        $escapedG = $g -replace '([\\*()])', '\$1'
        $search.Filter = "(&(objectCategory=group)(|(cn=$escapedG)(sAMAccountName=$escapedG)))"
        $res = $search.FindOne()
        if (-not $res) { throw "AD group not found: $g" }
        $grp = $res.GetDirectoryEntry()
        $grp.Add("LDAP://$userDN")
        $grp.CommitChanges()
        $addedGroups += $g
    }
}

$out = [PSCustomObject]@{
    sam_account_name    = $sam
    user_principal_name = $upn
    distinguished_name  = $userDN
    object_guid         = $objGuid
    sid                 = $userSid
    groups              = @($addedGroups)
    expires_at_utc      = $expiresUTC.ToString('o')
    workstations        = $workstations
}
Write-Output ("RMM_JIT_RESULT_JSON=" + ($out | ConvertTo-Json -Compress -Depth 4))
`,
		psSingleQuote(sam),
		psSingleQuote(spec.UserPrincipalName),
		psSingleQuote(spec.DisplayName),
		psSingleQuote(spec.Description),
		psSingleQuote(ouDN),
		psSingleQuote(domDN),
		psSingleQuote(spec.ExpiresAtUTC.UTC().Format(time.RFC3339)),
		strings.Join(groupLiterals, ", "),
		psSingleQuote(wsCSV),
	), nil
}

// BuildExtendJITUserScript updates AccountExpirationDate on an active JIT AD account.
func BuildExtendJITUserScript(spec ExtendSpec) (string, error) {
	sam := strings.TrimSpace(spec.SAMAccountName)
	if sam == "" || len(sam) > 20 || samSafeRe.MatchString(sam) {
		return "", fmt.Errorf("invalid sAMAccountName %q", sam)
	}
	return fmt.Sprintf(`$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [System.Text.Encoding]::UTF8
$sam = %s
$dn = %s
$expiresUTC = [DateTime]::Parse(%s).ToUniversalTime()

if (Get-Module -ListAvailable -Name ActiveDirectory) {
    Import-Module ActiveDirectory -ErrorAction Stop
    Set-ADAccountExpiration -Identity $sam -DateTime $expiresUTC.ToLocalTime() -ErrorAction Stop
} else {
    if ([string]::IsNullOrWhiteSpace($dn)) { throw "DistinguishedName required for ADSI extend" }
    $u = New-Object System.DirectoryServices.DirectoryEntry("LDAP://$dn")
    $u.Put("accountExpires", $expiresUTC.ToFileTimeUtc().ToString())
    $u.SetInfo()
}
Write-Output ("RMM_JIT_EXTEND_JSON=" + (@{ sam_account_name=$sam; expires_at_utc=$expiresUTC.ToString('o'); ok=$true } | ConvertTo-Json -Compress))
`, psSingleQuote(sam), psSingleQuote(spec.DistinguishedName), psSingleQuote(spec.NewExpiresAtUTC.UTC().Format(time.RFC3339))), nil
}

// BuildRevokeJITUserScript strips AD group memberships, scrambles password, and deletes or disables the JIT AD account.
func BuildRevokeJITUserScript(spec RevokeSpec) (string, error) {
	sam := strings.TrimSpace(spec.SAMAccountName)
	if sam == "" || len(sam) > 20 || samSafeRe.MatchString(sam) {
		return "", fmt.Errorf("invalid sAMAccountName %q", sam)
	}
	action := strings.ToLower(strings.TrimSpace(spec.ExpiryAction))
	if action != "disable" {
		action = "delete"
	}
	return fmt.Sprintf(`$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [System.Text.Encoding]::UTF8
$sam = %s
$dn = %s
$action = %s

$status = 'not_found'
if (Get-Module -ListAvailable -Name ActiveDirectory) {
    Import-Module ActiveDirectory -ErrorAction Stop
    $u = Get-ADUser -Filter "SamAccountName -eq '$sam'" -Properties MemberOf -ErrorAction SilentlyContinue
    if ($u) {
        foreach ($grpDN in @($u.MemberOf)) {
            try { Remove-ADGroupMember -Identity $grpDN -Members $u -Confirm:$false -ErrorAction SilentlyContinue } catch {}
        }
        Disable-ADAccount -Identity $u -ErrorAction SilentlyContinue
        if ($action -eq 'delete') {
            Remove-ADUser -Identity $u -Confirm:$false -ErrorAction Stop
            $status = 'deleted'
        } else {
            $randPass = ConvertTo-SecureString -String ([Guid]::NewGuid().ToString('N') + 'Aa1!') -AsPlainText -Force
            Set-ADAccountPassword -Identity $u -Reset -NewPassword $randPass -ErrorAction SilentlyContinue
            $status = 'disabled'
        }
    }
} else {
    if (-not [string]::IsNullOrWhiteSpace($dn)) {
        try {
            $u = New-Object System.DirectoryServices.DirectoryEntry("LDAP://$dn")
            if ($u.distinguishedName) {
                foreach ($grpDN in @($u.Properties["memberOf"])) {
                    try {
                        $grp = New-Object System.DirectoryServices.DirectoryEntry("LDAP://$grpDN")
                        $grp.Remove("LDAP://$dn")
                        $grp.CommitChanges()
                    } catch {}
                }
                if ($action -eq 'delete') {
                    $parent = $u.Parent
                    $parent.Children.Remove($u)
                    $parent.CommitChanges()
                    $status = 'deleted'
                } else {
                    $u.Put("userAccountControl", 514) # ACCOUNTDISABLE
                    $u.Invoke("SetPassword", @([Guid]::NewGuid().ToString('N') + 'Aa1!'))
                    $u.SetInfo()
                    $status = 'disabled'
                }
            }
        } catch {}
    }
}
Write-Output ("RMM_JIT_REVOKE_JSON=" + (@{ sam_account_name=$sam; status=$status } | ConvertTo-Json -Compress))
`, psSingleQuote(sam), psSingleQuote(spec.DistinguishedName), psSingleQuote(action)), nil
}

type DiscoveryOutput struct {
	DomainName        string   `json:"domain_name"`
	ForestName        string   `json:"forest_name"`
	DomainDN          string   `json:"domain_dn"`
	SiteName          string   `json:"site_name"`
	IsDC              bool     `json:"is_dc"`
	Mode              string   `json:"mode"`
	DomainControllers []string `json:"domain_controllers"`
	OUs               []string `json:"ous"`
	Groups            []string `json:"groups"`
}

type ProvisionOutput struct {
	SAMAccountName    string   `json:"sam_account_name"`
	UserPrincipalName string   `json:"user_principal_name"`
	DistinguishedName string   `json:"distinguished_name"`
	ObjectGUID        string   `json:"object_guid"`
	SID               string   `json:"sid"`
	Groups            []string `json:"groups"`
	ExpiresAtUTC      string   `json:"expires_at_utc"`
	Workstations      string   `json:"workstations"`
}

// ParseMarkedJSON extracts the JSON object following a marker prefix (e.g., "RMM_JIT_RESULT_JSON=") from script output.
func ParseMarkedJSON(output, marker string, dst any) bool {
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if idx := strings.Index(line, marker); idx >= 0 {
			raw := strings.TrimSpace(line[idx+len(marker):])
			if err := json.Unmarshal([]byte(raw), dst); err == nil {
				return true
			}
		}
	}
	return false
}
