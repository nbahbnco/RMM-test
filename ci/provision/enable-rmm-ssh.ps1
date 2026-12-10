<#
.SYNOPSIS
  Provisions a clean Windows machine for the RMM CI/CD-over-SSH workflow.
.DESCRIPTION
  1. Installs the built-in OpenSSH Server feature at system level.
  2. Configures sshd: auto-start, port, PowerShell default shell, pubkey auth,
     password auth disabled.
  3. Creates the local user RMMCICD and adds it to the Administrators group
     (resolved by SID S-1-5-32-544 so it works on localized Windows).
  4. Binds an SSH public key into C:\ProgramData\ssh\administrators_authorized_keys
     with the strict ACLs Windows OpenSSH requires (SYSTEM + Administrators +
     the key-owning user only -- wrong ACLs silently disable key auth).
  Idempotent: safe to re-run. Must run from an elevated PowerShell.
.EXAMPLE
  .\enable-rmm-ssh.ps1 -PublicKeyFile C:\ci\controller.pub
  .\enable-rmm-ssh.ps1 -PublicKey 'ssh-ed25519 AAAA...' -SetPassword (ConvertTo-SecureString 'P@ss...' -AsPlainText -Force)
#>
[CmdletBinding()]
param(
  [string]$UserName      = 'RMMCICD',
  [ValidateSet('ssh-rsa','ssh-dss','ssh-ed25519','ecdsa-sha2-nistp256','ecdsa-sha2-nistp384','ecdsa-sha2-nistp521')]
  [string]$KeyType       = 'ssh-ed25519',
  [string]$PublicKey     = '',
  [string]$PublicKeyFile = '',
  [SecureString]$SetPassword,
  [int]$Port             = 22
)

$ErrorActionPreference = 'Stop'
function Write-Step($m) { Write-Host ("[rmm-ssh] " + $m) }

if ($PSVersionTable.PSVersion.Major -lt 5) { throw 'PowerShell 5.1 or later required.' }

# --- 0. Preconditions ---------------------------------------------------
$identity = [Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()
if (-not $identity.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
  throw 'Run this script from an elevated (Administrator) PowerShell session.'
}

$sshdDir    = Join-Path $env:ProgramData 'ssh'
$sshdConfig = Join-Path $sshdDir 'sshd_config'
$adminKeys  = Join-Path $sshdDir 'administrators_authorized_keys'
if (-not (Test-Path $sshdConfig)) {
  throw "sshd_config not found at $sshdConfig -- the OpenSSH Server feature is not installed yet."
}

# --- 1. Resolve the public key (file wins over inline) -------------------
if ($PublicKeyFile) {
  if (-not (Test-Path $PublicKeyFile)) { throw "PublicKeyFile not found: $PublicKeyFile" }
  $keyText = (Get-Content -Path $PublicKeyFile -Raw).Trim()
} elseif ($PublicKey) {
  $keyText = $PublicKey.Trim()
} else {
  $keyText = ''
}
if ($keyText -and $keyText -notmatch '^(ssh-(rsa|dss|ed25519)|ecdsa-sha2-nistp(256|384|521))\s+[A-Za-z0-9+/=]+') {
  throw 'The provided key does not look like a valid SSH public key (<type> <base64> [comment]).'
}

# --- 2. Install the OpenSSH Server feature (system level) ----------------
$feature = Get-WindowsCapability -Online -Name 'OpenSSH.Server*' |
  Where-Object { $_.Name -eq 'OpenSSH.Server~~~~0.0.1.0' }
if ($null -eq $feature) { throw 'OpenSSH Server capability not found (requires Windows 10 1809+ / Server 2019+).' }
if ($feature.State -ne 'Installed') {
  Write-Step 'Installing OpenSSH Server capability'
  $r = Add-WindowsCapability -Online -Name 'OpenSSH.Server~~~~0.0.1.0'
  if ($r.RestartNeeded) { Write-Step 'Installed (a restart may be required)' } else { Write-Step 'Installed (no reboot required)' }
} else {
  Write-Step 'OpenSSH Server already installed'
}

# --- 3. User + group ------------------------------------------------------
$existing = Get-LocalUser -Name $UserName -ErrorAction SilentlyContinue
if (-not $existing) {
  Write-Step "Creating local user '$UserName'"
  New-LocalUser -Name $UserName -AccountNeverExpires -Description 'RMM CI/CD provisioning account (elevated)' | Out-Null
} else {
  Write-Step "User '$UserName' already exists"
}

$adminsGroup = (Get-LocalGroup | Where-Object { $_.SID -eq 'S-1-5-32-544' }).Name
if (-not $adminsGroup) { throw 'Could not resolve the Administrators group (S-1-5-32-544).' }
Write-Step "Adding '$UserName' to '$adminsGroup'"
Add-LocalGroupMember -Group $adminsGroup -Member $UserName -ErrorAction SilentlyContinue

if ($SetPassword) {
  Write-Step 'Setting / resetting the password'
  Set-LocalUser -Name $UserName -Password $SetPassword -PasswordNeverExpires
} elseif (-not $existing) {
  # Windows sshd rejects blank-password accounts even for key auth, so the
  # account must have a password. Generate a strong one, print it ONCE, and
  # store nothing -- the SSH key is the only login path the CI uses.
  Write-Step 'Generating a one-time random password (stored nowhere)'
  $plain  = -join ((48..57) + (65..90) + (97..122) | Get-Random -Count 20 | ForEach-Object { [char]$_ })
  $secure = ConvertTo-SecureString $plain -AsPlainText -Force
  Set-LocalUser -Name $UserName -Password $secure -PasswordNeverExpires
  Write-Warning ("Password for {0} (shown once, not stored): {1}" -f $UserName, $plain)
} else {
  Write-Step "No -SetPassword given and user exists -- leaving its password untouched"
}

# --- 4. Bind the public key ----------------------------------------------
if ($keyText) {
  Write-Step "Binding public key ($KeyType) into $adminKeys"
  if (-not (Test-Path $sshdDir)) { New-Item -ItemType Directory -Path $sshdDir -Force | Out-Null }
  if (-not (Test-Path $adminKeys)) { New-Item -ItemType File -Path $adminKeys -Force | Out-Null }

  # administrators_authorized_keys: only SYSTEM, Administrators and the
  # account's own user may read it -- Windows sshd ignores it otherwise.
  $acl = New-Object System.Security.AccessControl.FileSecurity
  $acl.SetAccessRuleProtection($true, $false)
  $sidSystem         = New-Object System.Security.Principal.SecurityIdentifier 'S-1-5-18'
  $sidAdministrators = New-Object System.Security.Principal.SecurityIdentifier 'S-1-5-32-544'
  $ownerSid          = (New-Object System.Security.Principal.NTAccount($UserName)).Translate([System.Security.Principal.SecurityIdentifier])
  foreach ($sid in @($sidSystem, $sidAdministrators, $ownerSid)) {
    $acl.AddAccessRule((New-Object System.Security.AccessControl.FileSystemAccessRule($sid, 'FullControl', 'Allow')))
  }
  Set-Acl -Path $adminKeys -AclObject $acl

  $current = Get-Content -Path $adminKeys | Where-Object { $_.Trim() }
  if ($current -notcontains $keyText) {
    Add-Content -Path $adminKeys -Value $keyText
  } else {
    Write-Step 'Key already present -- skipped'
  }
} else {
  Write-Step 'No public key provided -- skipping key binding (rerun with -PublicKeyFile)'
}

# --- 5. Configure sshd -----------------------------------------------------
Write-Step 'Configuring sshd_config (shell, auth, port)'
$cfg = Get-Content -Path $sshdConfig
$cfg = $cfg | Where-Object { $_ -notmatch '^\s*(DefaultShell|Subsystem|PubkeyAuthentication|PasswordAuthentication)\b' }
$cfg += 'DefaultShell "C:\Windows\System32\WindowsPowerShell\v1.0\powershell.exe"'
$cfg += 'Subsystem sftp sftp-server.exe'
$cfg += 'PubkeyAuthentication yes'
$cfg += 'PasswordAuthentication no'
$cfg += "Port $Port"
Set-Content -Path $sshdConfig -Value $cfg

$regPath = 'HKLM:\SOFTWARE\OpenSSH'
if (-not (Test-Path $regPath)) { New-Item -Path $regPath -Force | Out-Null }
Set-ItemProperty -Path $regPath -Name 'DefaultShell' -Value 'C:\Windows\System32\WindowsPowerShell\v1.0\powershell.exe'

# --- 6. Service + firewall --------------------------------------------------
Write-Step 'Ensuring sshd is Automatic and running'
Set-Service -Name sshd -StartupType Automatic
Start-Service -Name sshd

Write-Step "Ensuring firewall rule allows TCP/$Port inbound"
$fw = Get-NetFirewallRule -DisplayName 'OpenSSH Server (sshd)' -ErrorAction SilentlyContinue
if (-not $fw) {
  New-NetFirewallRule -DisplayName 'OpenSSH Server (sshd)' -Direction Inbound -Protocol TCP -LocalPort $Port -Action Allow | Out-Null
} elseif (($fw | Get-NetFirewallPortFilter).LocalPort -notcontains [string]$Port) {
  Set-NetFirewallRule -DisplayName 'OpenSSH Server (sshd)' -LocalPort $Port
}

# --- 7. Summary -------------------------------------------------------------
Write-Host ''
Write-Host '=== RMM SSH provisioning summary ==='
Write-Host "  user          : $UserName ($adminsGroup)"
Write-Host "  sshd          : Automatic / running (port $Port)"
Write-Host '  default shell : PowerShell'
if ($keyText) { Write-Host "  public key    : bound ($KeyType)" }
Write-Host '  test with     : ssh RMMCICD@<host>'
Write-Host '===================================='