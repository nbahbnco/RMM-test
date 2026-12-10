<#
.SYNOPSIS
  Provisions a clean Windows machine for the RMM CI/CD-over-SSH workflow.
.DESCRIPTION
  Two-phase, reboot-aware provisioning:
    Phase 1 (this run) installs everything it can. When the OpenSSH capability
    or the service genuinely needs a reboot to materialize, the script stages a
    phase-2 continuation (scheduled task 'RMMProvisionPhase2', ONSTART, SYSTEM,
    highest) and exits with code 3010. The task re-runs this same script with
    -Phase2 after the next boot and removes itself on success (a failed phase 2
    is retried at the next startup). Some builds never place a default
    sshd_config at all -- that is NOT a reboot case: the script writes a
    minimal RMM CI default instead and finishes in one pass.
  Steps:
    1. Installs the built-in OpenSSH Server feature at system level.
    2. Installs PowerShell 7 (pwsh) from the official GitHub releases (portable
       ZIP, SHA256-verified when the expected hash is known) when pwsh is not
       already present, and adds its directory to the machine PATH.
    3. Account for SSH logons. DEFAULT: use the built-in Administrator
       account, detected by SID suffix -500 so the localized name
       ('Administrador' / 'Administrator' / ...) does not matter -- it is
       then RENAMED to -UserName (default RMMCICD) so every machine offers
       the same stable ssh interface regardless of Windows language. It is
       enabled if disabled, exempt from UAC remote token filtering (SSH
       sessions are elevated), and its password is reset to the one-time
       random value below. If -UserName is already taken by another account,
       the rename is skipped (with a warning) and ssh uses the detected
       localized name. With -CreateUser a dedicated local account
       (-UserName) is used instead: added to Administrators (group resolved
       by SID S-1-5-32-544) and LocalAccountTokenFilterPolicy=1 is set,
       because SSH logons are network logons and UAC filtering would
       otherwise hand a plain admin member a NON-elevated token.
       The account password is ALWAYS a generated one-time random value
       (printed once; the account is SSH-only -- key auth is the real
       credential).
    4. Binds the RMM CI controller SSH public key -- embedded below (public
       material only; the private key never ships with this script/ISO) -- into
       C:\ProgramData\ssh\administrators_authorized_keys with the strict ACLs
       Windows OpenSSH requires (SYSTEM + Administrators + key owner only).
    5. Configures sshd: pubkey auth on, password auth off, port, firewall,
       service restart. The default shell (pwsh, 5.1 fallback) is set through
       HKLM\SOFTWARE\OpenSSH\DefaultShell -- NOT through sshd_config, where an
       unrecognized keyword would make sshd refuse to start. The previous
       sshd_config is backed up (*.rmm-bak) before the rewrite; if sshd fails
       to start with the new config, diagnostics are collected (sshd -t,
       port listeners, host keys), the backup is restored and sshd is retried,
       so a bad rewrite can never lock SSH out. Managed directives are always
       written in the GLOBAL context -- never inside a Match block (a Match
       section runs to EOF, and the canonical 'Match Group administrators'
       block is what makes administrators_authorized_keys effective for admin
       users).
  Idempotent: safe to re-run. Requires an elevated PowerShell session.
  NOTE: the sshd restart at the end can drop the very SSH session that is
  running this script; if that happens, reconnect and re-run (idempotent).
  Exit codes: 0 = provisioned; 3010 = staged for phase 2, reboot pending.
  Phase 2 runs as SYSTEM with no console: everything is transcribed to
  %ProgramData%\RMM\enable-rmm-ssh-phase2.log (ACL-protected; it contains the
  one-time generated password -- treat it as sensitive and delete after use).
  Controller side: private key = ~/.ssh/rmm_ci_ed25519 (ed25519,
  fingerprint SHA256:Q+ANLXOrqWZf2mDimJDMRzbMlFQ0eAnP6DqN9toIeOg).
  Connect with:  ssh -i ~/.ssh/rmm_ci_ed25519 RMMCICD@<host>
.EXAMPLE
  .\enable-rmm-ssh.ps1                       # built-in Administrator, renamed to RMMCICD (default)
.EXAMPLE
  .\enable-rmm-ssh.ps1 -CreateUser           # dedicated RMMCICD account instead
.EXAMPLE
  .\enable-rmm-ssh.ps1 -AutoReboot
.EXAMPLE
  .\enable-rmm-ssh.ps1 -PwshVersion 7.4.6 -PublicKeyFile C:\ci\other-controller.pub
#>
[CmdletBinding()]
param(
  # Stable SSH account name: default mode RENAMES the built-in Administrator
  # (SID -500) to it; with -CreateUser it is the dedicated account to
  # create/use instead.
  [string]$UserName      = 'RMMCICD',
  # Embedded RMM CI controller PUBLIC key (ed25519, comment rmm-ci-controller).
  # Override with -PublicKey / -PublicKeyFile to trust a different controller.
  [string]$PublicKey     = 'ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIJXTDIgxk0TMf5smbzs8nYsvK9YJfeztHvKku6PQBYMh rmm-ci-controller',
  [string]$PublicKeyFile = '',
  [SecureString]$SetPassword,
  [int]$Port             = 22,
  # Empty = latest release via the GitHub API; otherwise pin e.g. '7.4.6'.
  [string]$PwshVersion   = '',
  # Set when re-running as the staged post-reboot continuation (SYSTEM task).
  [switch]$Phase2,
  # Reboot immediately instead of waiting when provisioning gets staged.
  [switch]$AutoReboot,
  # Create/use a dedicated local account (-UserName, default RMMCICD) instead
  # of the built-in Administrator (the default). The dedicated-account path
  # also sets LocalAccountTokenFilterPolicy=1 so its SSH sessions are elevated.
  [switch]$CreateUser
)

$ErrorActionPreference = 'Stop'
$ProgressPreference    = 'SilentlyContinue'   # Invoke-WebRequest is unusably slow with the progress UI

# Pinned fallback used only when the GitHub API is unreachable (rate limit /
# offline). Keep the SHA256 in sync with the pinned version's win-x64 ZIP.
$PinnedPwshVersion = '7.7.1'
$PinnedPwshSha256  = '8F4C3878C8DA9A5A599C23294FD585AB3C4269A4EC140CF18B7904CDCA132A48'

$Phase2TaskName    = 'RMMProvisionPhase2'
$Phase2LogDir      = Join-Path $env:ProgramData 'RMM'
$Phase2LogPath     = Join-Path $Phase2LogDir 'enable-rmm-ssh-phase2.log'
$transcriptStarted = $false

function Write-Step($m) { Write-Host ("[rmm-ssh] " + $m) }

if ($PSVersionTable.PSVersion.Major -lt 5) { throw 'PowerShell 5.1 or later required.' }

# --- Phase 2 mode: transcript everything (a SYSTEM task has no visible
# --- console, and the log will contain the one-time generated password, so
# --- the log directory is ACL-protected to SYSTEM + Administrators).
if ($Phase2) {
  if (-not (Test-Path $Phase2LogDir)) {
    New-Item -ItemType Directory -Path $Phase2LogDir -Force | Out-Null
    $dsec = New-Object System.Security.AccessControl.DirectorySecurity
    $dsec.SetAccessRuleProtection($true, $false)
    foreach ($sid in @((New-Object System.Security.Principal.SecurityIdentifier 'S-1-5-18'),
                       (New-Object System.Security.Principal.SecurityIdentifier 'S-1-5-32-544'))) {
      $dsec.AddAccessRule((New-Object System.Security.AccessControl.FileSystemAccessRule(
        $sid, 'FullControl', 'ContainerInherit,ObjectInherit', 'None', 'Allow')))
    }
    Set-Acl -Path $Phase2LogDir -AclObject $dsec
  }
  try { Start-Transcript -Path $Phase2LogPath -Append | Out-Null; $transcriptStarted = $true }
  catch { Write-Warning "Transcript unavailable: $($_.Exception.Message)" }
  Write-Step "Phase 2 (post-reboot continuation) -- transcript: $Phase2LogPath"
}

# --- Phase-2 staging helpers -------------------------------------------------
function Stage-Phase2([string]$Reason) {
  Write-Step "Staging phase 2 (reason: $Reason)"
  $arg = "-NoProfile -ExecutionPolicy Bypass -File `"$PSCommandPath`" -Phase2 -UserName '$UserName' -Port $Port"
  if ($CreateUser)    { $arg += ' -CreateUser' }
  if ($PwshVersion)   { $arg += " -PwshVersion '$PwshVersion'" }
  if ($PublicKeyFile) { $arg += " -PublicKeyFile '$PublicKeyFile'" }
  $action    = New-ScheduledTaskAction -Execute 'powershell.exe' -Argument $arg -WorkingDirectory (Split-Path $PSCommandPath)
  $trigger   = New-ScheduledTaskTrigger -AtStartup
  $principal = New-ScheduledTaskPrincipal -UserId 'SYSTEM' -LogonType ServiceAccount -RunLevel Highest
  Register-ScheduledTask -TaskName $Phase2TaskName -Action $action -Trigger $trigger -Principal $principal -Force | Out-Null
  Write-Step "Scheduled task '$Phase2TaskName' registered (ONSTART, SYSTEM, highest) -- it re-runs this script and removes itself on success"
}

function Exit-Staged([string]$Reason) {
  Stage-Phase2 $Reason
  if ($AutoReboot) {
    Write-Step 'Rebooting now (-AutoReboot)'
    Restart-Computer -Force
    exit 3010
  }
  Write-Warning "Provisioning is INCOMPLETE (exit 3010): phase 2 is staged for the next startup ($Reason). Reboot when convenient (Restart-Computer) or re-run with -AutoReboot. Phase 2 log: $Phase2LogPath. Keep this script at '$PSCommandPath' -- phase 2 re-executes it from there."
  exit 3010
}

function Collect-SshdFailureDiagnostics {
  # Best-effort evidence for a failed sshd start: config test output (if the
  # build supports -t), anything already listening on the target port, and
  # whether host keys exist. Never throws -- diagnostics must not mask the
  # real failure.
  $parts = @()
  try {
    $sshdT = & (Join-Path $env:windir 'System32\OpenSSH\sshd.exe') -t 2>&1 | Out-String
    $parts += ('sshd -t: ' + ($sshdT.Trim() -replace '\s+', ' '))
  } catch { $parts += 'sshd -t: unavailable' }
  try {
    $listeners = @(Get-NetTCPConnection -LocalPort $Port -State Listen -ErrorAction SilentlyContinue)
    if ($listeners.Count) {
      $desc = $listeners | ForEach-Object {
        $p = Get-Process -Id $_.OwningProcess -ErrorAction SilentlyContinue
        "$($_.LocalAddress):$($_.LocalPort) pid=$($_.OwningProcess)($($p.ProcessName))"
      }
      $parts += ('port ' + $Port + ' already in use: ' + ($desc -join ', '))
    }
  } catch { }
  try {
    $hk = @(Get-ChildItem -Path (Join-Path $sshdDir 'ssh_host_*') -ErrorAction SilentlyContinue)
    if ($hk.Count) { $parts += ('host keys: ' + (($hk | ForEach-Object Name) -join ', ')) }
    else { $parts += 'host keys: NONE' }
  } catch { }
  return ($parts -join ' | ')
}

# --- 0. Preconditions -----------------------------------------------------
$identity = [Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()
if (-not $identity.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
  throw 'Run this script from an elevated (Administrator) PowerShell session.'
}

$sshdDir    = Join-Path $env:ProgramData 'ssh'
$sshdConfig = Join-Path $sshdDir 'sshd_config'
$adminKeys  = Join-Path $sshdDir 'administrators_authorized_keys'
$sshdExe    = Join-Path $env:windir 'System32\OpenSSH\sshd.exe'

# --- 1. Resolve the public key (file wins over the embedded project key) ---
if ($PublicKeyFile) {
  if (-not (Test-Path $PublicKeyFile)) { throw "PublicKeyFile not found: $PublicKeyFile" }
  $keyText = (Get-Content -Path $PublicKeyFile -Raw).Trim()
} else {
  $keyText = $PublicKey.Trim()
}
if ($keyText -notmatch '^(ssh-(rsa|dss|ed25519)|ecdsa-sha2-nistp(256|384|521))\s+[A-Za-z0-9+/=]+') {
  throw 'The resolved key does not look like a valid SSH public key (<type> <base64> [comment]).'
}
$keyType = ($keyText -split '\s+')[0]

# --- 2. Install the OpenSSH Server feature (system level) ------------------
$feature = Get-WindowsCapability -Online -Name 'OpenSSH.Server*' |
  Where-Object { $_.Name -eq 'OpenSSH.Server~~~~0.0.1.0' }
if ($null -eq $feature) { throw 'OpenSSH Server capability not found (requires Windows 10 1809+ / Server 2019+).' }
if ($feature.State -ne 'Installed') {
  Write-Step 'Installing OpenSSH Server capability'
  $r = Add-WindowsCapability -Online -Name 'OpenSSH.Server~~~~0.0.1.0'
  if ($r.RestartNeeded) { Exit-Staged 'the OpenSSH capability install flagged a pending reboot' }
  Write-Step 'Installed (no reboot required)'
} else {
  Write-Step 'OpenSSH Server already installed'
}

if (-not (Test-Path $sshdConfig)) {
  if (-not (Test-Path $sshdExe)) {
    # Binaries themselves have not landed yet -- a reboot is the only fix.
    Exit-Staged "the OpenSSH payload has not materialized (sshd.exe missing at $sshdExe)"
  }
  # Some builds simply never place a default sshd_config. That is not a reboot
  # case: write a minimal placeholder; step 6 appends the RMM CI directives and
  # the mandatory administrators Match block.
  Write-Step "sshd_config was not placed by the feature -- writing the RMM CI default to $sshdConfig"
  if (-not (Test-Path $sshdDir)) { New-Item -ItemType Directory -Path $sshdDir -Force | Out-Null }
  Set-Content -Path $sshdConfig -Value @(
    '# Written by enable-rmm-ssh.ps1: the OpenSSH Server capability did not place',
    '# a default sshd_config on this build. The RMM CI directives and the',
    '# administrators Match block are appended by step 6 of this script.'
  )
}

# --- 3. PowerShell 7 (pwsh) -------------------------------------------------
$pwshDir = Join-Path $env:ProgramFiles 'PowerShell\7'
$pwshExe = $null
$pwshCmd = Get-Command pwsh.exe -ErrorAction SilentlyContinue
if ($pwshCmd) {
  $pwshExe = $pwshCmd.Source
  Write-Step "pwsh already available: $pwshExe"
} elseif (Test-Path (Join-Path $pwshDir 'pwsh.exe')) {
  $pwshExe = Join-Path $pwshDir 'pwsh.exe'
  Write-Step "pwsh already installed at the standard path: $pwshExe"
} else {
  Write-Step 'PowerShell 7 not found -- installing from the official GitHub releases'
  try {
    [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12

    switch ($env:PROCESSOR_ARCHITECTURE) {
      'AMD64' { $zipArch = 'win-x64' }
      'ARM64' { $zipArch = 'win-arm64' }
      default { throw "unsupported architecture '$($env:PROCESSOR_ARCHITECTURE)' for the ZIP install" }
    }

    $ver = $PwshVersion
    $sha = $null
    if (-not $ver) {
      try {
        $rel = Invoke-RestMethod -Uri 'https://api.github.com/repos/PowerShell/PowerShell/releases/latest' -Headers @{ 'User-Agent' = 'rmm-ci-provision' }
        $ver = $rel.tag_name -replace '^v', ''
      } catch {
        Write-Warning "GitHub API unavailable ($($_.Exception.Message)) -- falling back to pinned v$PinnedPwshVersion"
        $ver = $PinnedPwshVersion
      }
    }
    if ($ver -eq $PinnedPwshVersion) { $sha = $PinnedPwshSha256 }

    $zipName = "PowerShell-$ver-$zipArch.zip"
    $zipPath = Join-Path $env:TEMP $zipName
    Write-Step "Downloading $zipName ($ver)"
    Invoke-WebRequest -Uri "https://github.com/PowerShell/PowerShell/releases/download/v$ver/$zipName" -OutFile $zipPath -UseBasicParsing

    if (-not $sha) {
      try {
        $hashPath = Join-Path $env:TEMP 'rmm-pwsh-hashes.sha256'
        Invoke-WebRequest -Uri "https://github.com/PowerShell/PowerShell/releases/download/v$ver/hashes.sha256" -OutFile $hashPath -UseBasicParsing
        $hashLines = Get-Content -Path $hashPath
        Remove-Item -Path $hashPath -Force
        for ($i = 0; $i -lt $hashLines.Count - 1; $i++) {
          if ($hashLines[$i] -match ('^\s*-\s+' + [regex]::Escape($zipName) + '\s*$')) {
            if ($hashLines[$i + 1] -match '^\s*-\s+([A-Fa-f0-9]{64})\s*$') { $sha = $Matches[1] }
            break
          }
        }
      } catch {
        Write-Warning "Could not fetch hashes.sha256 for v$ver -- will install without hash verification"
      }
    }
    if ($sha) {
      $actual = (Get-FileHash -Path $zipPath -Algorithm SHA256).Hash
      if ($actual -ne $sha) { throw "SHA256 mismatch for $zipName (expected $sha, got $actual) -- aborting" }
      Write-Step 'SHA256 verified'
    } else {
      Write-Warning "No expected SHA256 available for $zipName -- installing unverified"
    }

    New-Item -ItemType Directory -Path $pwshDir -Force | Out-Null
    Write-Step "Extracting to $pwshDir"
    Expand-Archive -Path $zipPath -DestinationPath $pwshDir -Force
    Remove-Item -Path $zipPath -Force
    $pwshExe = Join-Path $pwshDir 'pwsh.exe'
    if (-not (Test-Path $pwshExe)) { throw "pwsh.exe not found after extraction in $pwshDir" }
    Write-Step "PowerShell 7 installed: $pwshExe"
  } catch {
    $pwshExe = $null
    Write-Warning "PowerShell 7 installation failed: $($_.Exception.Message) -- falling back to Windows PowerShell 5.1 as the SSH default shell (re-run later to retry)"
  }
}

# Machine PATH, so plain 'pwsh' resolves for other tooling too
if ($pwshExe) {
  $envPathKey  = 'HKLM:\SYSTEM\CurrentControlSet\Control\Session Manager\Environment'
  $machinePath = (Get-ItemProperty -Path $envPathKey -Name Path).Path
  if (($machinePath -split ';') -notcontains $pwshDir) {
    Write-Step "Adding $pwshDir to the machine PATH"
    Set-ItemProperty -Path $envPathKey -Name Path -Value ($machinePath + ';' + $pwshDir)
  }
}

# --- 4. Account + group -------------------------------------------------------
$adminsGroup = (Get-LocalGroup | Where-Object { $_.SID -eq 'S-1-5-32-544' }).Name
if (-not $adminsGroup) { throw 'Could not resolve the Administrators group (S-1-5-32-544).' }

if (-not $CreateUser) {
  # DEFAULT: built-in Administrator -- detect by SID suffix (-500) so the
  # localized account name ('Administrador' / 'Administrator' / ...) does not
  # matter. Exempt from UAC remote token filtering, so no registry change is
  # needed. Then rename it to -UserName (default RMMCICD) so every machine
  # exposes the same stable ssh interface regardless of Windows language.
  $builtin = Get-LocalUser | Where-Object { $_.SID.Value.EndsWith('-500') } | Select-Object -First 1
  if (-not $builtin) { throw 'Built-in Administrator account (SID suffix -500) not found on this machine.' }
  if (-not $builtin.Enabled) {
    Write-Step 'Enabling the built-in Administrator account (its password resets to the random one-time value)'
    Enable-LocalUser -Name $builtin.Name
  }
  $sshName = $builtin.Name
  if ($builtin.Name -eq $UserName) {
    Write-Step "Built-in Administrator is already named '$UserName' (stable SSH interface)"
  } elseif (Get-LocalUser -Name $UserName -ErrorAction SilentlyContinue) {
    Write-Warning "Account '$UserName' already exists under a different SID -- built-in keeps its name '$($builtin.Name)'; ssh with that until the collision is resolved"
  } else {
    Write-Step "Renaming built-in Administrator '$($builtin.Name)' to '$UserName' (stable SSH interface)"
    Rename-LocalUser -Name $builtin.Name -NewName $UserName
    $sshName = $UserName
  }
  $UserName = $sshName
  Write-Step "SSH account resolved: '$UserName' (built-in Administrator, SID ...-500)"
} else {
  $existing = Get-LocalUser -Name $UserName -ErrorAction SilentlyContinue
  if (-not $existing) {
    Write-Step "Creating local user '$UserName'"
    New-LocalUser -Name $UserName -AccountNeverExpires:$true -Description 'RMM CI/CD provisioning account (SSH-only)' | Out-Null
  } else {
    Write-Step "User '$UserName' already exists"
  }

  Write-Step "Adding '$UserName' to '$adminsGroup'"
  Add-LocalGroupMember -Group $adminsGroup -Member $UserName -ErrorAction SilentlyContinue

  # SSH logons are NETWORK logons: UAC remote token filtering would hand a
  # plain Administrators member a NON-elevated token, and the CI smoke
  # harness requires elevation. The built-in Administrator (RID 500) is
  # exempt from filtering; other local admins need this policy value.
  Write-Step 'Setting LocalAccountTokenFilterPolicy=1 so SSH sessions of this account are elevated'
  $uacPath = 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Policies\System'
  if (-not (Test-Path $uacPath)) { New-Item -Path $uacPath -Force | Out-Null }
  Set-ItemProperty -Path $uacPath -Name 'LocalAccountTokenFilterPolicy' -Value 1 -Type DWord
}

# The account is SSH-only: sshd rejects blank-password accounts even for key
# auth, so ALWAYS (re)set a strong random password, print it ONCE and store
# nothing -- the SSH key is the only login path the CI uses. Re-runs rotate
# it (harmless). In a staged phase 2 there is no console: the password lands
# in the transcript log instead.
if ($SetPassword) {
  Write-Step 'Setting / resetting the password from -SetPassword'
  Set-LocalUser -Name $UserName -Password $SetPassword -PasswordNeverExpires:$true
} else {
  Write-Step 'Generating a one-time random password (stored nowhere)'
  $plain  = -join ((48..57) + (65..90) + (97..122) | Get-Random -Count 20 | ForEach-Object { [char]$_ })
  $secure = ConvertTo-SecureString $plain -AsPlainText -Force
  Set-LocalUser -Name $UserName -Password $secure -PasswordNeverExpires:$true
  Write-Warning ("Password for {0} (shown once{1}): {2}" -f $UserName, $(if ($transcriptStarted) { ", recorded in $Phase2LogPath -- delete the log after use" } else { ', not stored' }), $plain)
}

# --- 5. Bind the public key ---------------------------------------------------
Write-Step "Binding public key ($keyType) into $adminKeys"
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

# --- 6. Configure sshd ----------------------------------------------------------
$shellExe = if ($pwshExe) { $pwshExe } else { 'C:\Windows\System32\WindowsPowerShell\v1.0\powershell.exe' }
Write-Step "Configuring sshd_config (auth, port; default shell via registry: $shellExe)"

# Managed directives must live in the GLOBAL context: a Match section runs to
# EOF (or the next Match), so blindly appending after the stock config would
# silently scope them to its 'Match Group administrators' block. Split the
# file at the first Match line, rewrite the global head, keep any OTHER Match
# sections, and always end with the canonical administrators block (that block
# is what makes administrators_authorized_keys effective for admin users).
$lines = @(Get-Content -Path $sshdConfig)
$firstMatch = -1
for ($i = 0; $i -lt $lines.Count; $i++) {
  if ($lines[$i] -match '^\s*Match\b') { $firstMatch = $i; break }
}
if ($firstMatch -lt 0)     { $head = $lines;                         $tail = @() }
elseif ($firstMatch -eq 0) { $head = @();                            $tail = $lines }
else                       { $head = $lines[0..($firstMatch - 1)];   $tail = $lines[$firstMatch..($lines.Count - 1)] }

$head = @($head | Where-Object { $_ -notmatch '^\s*(DefaultShell|Subsystem|PubkeyAuthentication|PasswordAuthentication|Port)\b' })

# Drop an existing 'Match Group administrators' section from the tail (the
# canonical one is re-added below); every other Match section is preserved.
$tailOut    = @()
$skipAdmins = $false
foreach ($ln in $tail) {
  if ($ln -match '^\s*Match\b') {
    $skipAdmins = ($ln -match '^\s*Match\s+Group\s+administrators\b')
    if (-not $skipAdmins) { $tailOut += $ln }
    continue
  }
  if ($skipAdmins -and ($ln -match '^\s' -or $ln -notmatch '\S')) { continue }
  $skipAdmins = $false
  $tailOut += $ln
}

# Back up the config this script is about to replace: if sshd rejects the
# rewrite, step 7 restores this and retries -- a bad rewrite can never lock
# SSH out.
Copy-Item -Path $sshdConfig -Destination "$sshdConfig.rmm-bak" -Force

$newCfg = @()
$newCfg += $head
$newCfg += ''
# NOTE: deliberately NO DefaultShell directive here -- Win32-OpenSSH reads the
# default shell from HKLM\SOFTWARE\OpenSSH\DefaultShell (set below); an
# unrecognized sshd_config keyword makes sshd refuse to start.
$newCfg += 'Subsystem sftp sftp-server.exe'
$newCfg += 'PubkeyAuthentication yes'
$newCfg += 'PasswordAuthentication no'
$newCfg += "Port $Port"
$newCfg += ''
$newCfg += 'Match Group administrators'
$newCfg += '    AuthorizedKeysFile __PROGRAMDATA__/ssh/administrators_authorized_keys'
$newCfg += $tailOut
Set-Content -Path $sshdConfig -Value $newCfg

$regPath = 'HKLM:\SOFTWARE\OpenSSH'
if (-not (Test-Path $regPath)) { New-Item -Path $regPath -Force | Out-Null }
Set-ItemProperty -Path $regPath -Name 'DefaultShell' -Value $shellExe

# --- 7. Service + firewall -------------------------------------------------------
if (-not (Get-Service -Name sshd -ErrorAction SilentlyContinue)) {
  Exit-Staged 'the sshd service is not registered yet (payload pending reboot?)'
}
Write-Step 'Ensuring sshd is set to Automatic'
Set-Service -Name sshd -StartupType Automatic

Write-Step "Ensuring firewall rule allows TCP/$Port inbound"
$fw = Get-NetFirewallRule -DisplayName 'OpenSSH Server (sshd)' -ErrorAction SilentlyContinue
if (-not $fw) {
  New-NetFirewallRule -DisplayName 'OpenSSH Server (sshd)' -Direction Inbound -Protocol TCP -LocalPort $Port -Action Allow | Out-Null
} elseif (($fw | Get-NetFirewallPortFilter).LocalPort -notcontains [string]$Port) {
  Set-NetFirewallRule -DisplayName 'OpenSSH Server (sshd)' -LocalPort $Port
}

Write-Step 'Restarting sshd so the new config applies (this session may drop -- reconnect and re-run if so)'
$prevRunning = (Get-Service -Name sshd).Status -eq 'Running'
try {
  if ($prevRunning) { Restart-Service -Name sshd -Force } else { Start-Service -Name sshd }
  # A config sshd rejects makes it exit right after start: confirm it STAYED up.
  Start-Sleep -Seconds 2
  if ((Get-Service -Name sshd).Status -ne 'Running') { throw 'sshd did not stay Running after start' }
} catch {
  $diag = Collect-SshdFailureDiagnostics
  $bakPath = "$sshdConfig.rmm-bak"
  if (Test-Path $bakPath) {
    Write-Warning "sshd failed with the new config -- restoring $bakPath and retrying. Diagnostics: $diag"
    Copy-Item -Path $bakPath -Destination $sshdConfig -Force
    try {
      if ($prevRunning) { Restart-Service -Name sshd -Force } else { Start-Service -Name sshd }
      Start-Sleep -Seconds 2
      if ((Get-Service -Name sshd).Status -eq 'Running') {
        Write-Warning 'sshd is UP again with the previous config. A reboot will not help -- fix the config and re-run. Exiting 1.'
        exit 1
      }
    } catch { }
  }
  throw "sshd failed to start and could not be recovered from the backup. Diagnostics: $diag"
}

# --- 8. Summary --------------------------------------------------------------------
$shellLine = 'Windows PowerShell 5.1 (fallback)'
if ($pwshExe) {
  $v = ''
  try { $v = (& $pwshExe -NoProfile -Command '$PSVersionTable.PSVersion.ToString()') } catch { }
  $shellLine = "$pwshExe $v"
}
Write-Host ''
Write-Host '=== RMM SSH provisioning summary ==='
Write-Host "  user           : $UserName ($adminsGroup)"
Write-Host "  sshd           : Automatic / running (port $Port)"
Write-Host "  default shell  : $shellLine"
Write-Host "  public key     : bound ($keyType)"
Write-Host '  controller key : ~/.ssh/rmm_ci_ed25519'
Write-Host "  connect with   : ssh -i ~/.ssh/rmm_ci_ed25519 $UserName@<host>"
Write-Host '===================================='

if ($Phase2) {
  if ($transcriptStarted) { Stop-Transcript | Out-Null }
  Unregister-ScheduledTask -TaskName $Phase2TaskName -Confirm:$false -ErrorAction SilentlyContinue
  Write-Host 'Phase 2 complete -- scheduled task removed.'
}