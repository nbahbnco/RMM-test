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
    is retried at the next startup).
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
       C:\ProgramData\ssh\administrators_authorized_keys as BOM-less UTF-8 with
       the strict ACLs Windows OpenSSH requires (owner = Administrators; DACL =
       SYSTEM + Administrators ONLY, no inheritance, no individual user ACEs).
    5. Configures sshd: pubkey auth on, password auth off, port, firewall,
       service restart. The default shell (pwsh, 5.1 fallback) is set through
       HKLM\SOFTWARE\OpenSSH\DefaultShell -- NOT through sshd_config. The
       previous sshd_config is backed up (*.rmm-bak) before the rewrite; when
       host keys exist, the candidate config is pre-validated with sshd -t -f.
       If sshd fails to start with the new config, diagnostics are collected,
       the backup is restored and sshd is retried. Managed directives are always
       written in the GLOBAL context, and the administrators Match block uses
       the SID-resolved localized Administrators group name.
  Idempotent: safe to re-run. Requires an elevated PowerShell session.
  Exit codes: 0 = provisioned; 3010 = staged for phase 2, reboot pending.
#>
[CmdletBinding()]
param(
  [string]$UserName      = 'RMMCICD',
  [string]$PublicKey     = 'ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIJXTDIgxk0TMf5smbzs8nYsvK9YJfeztHvKku6PQBYMh rmm-ci-controller',
  [string]$PublicKeyFile = '',
  [SecureString]$SetPassword,
  [int]$Port             = 22,
  [string]$PwshVersion   = '',
  [switch]$Phase2,
  [switch]$AutoReboot,
  [switch]$CreateUser
)

$ErrorActionPreference = 'Stop'
$ProgressPreference    = 'SilentlyContinue'

$PinnedPwshVersion = '7.7.1'
$PinnedPwshSha256  = '8F4C3878C8DA9A5A599C23294FD585AB3C4269A4EC140CF18B7904CDCA132A48'

$Phase2TaskName    = 'RMMProvisionPhase2'
$Phase2LogDir      = Join-Path $env:ProgramData 'RMM'
$Phase2LogPath     = Join-Path $Phase2LogDir 'enable-rmm-ssh-phase2.log'
$transcriptStarted = $false
$utf8NoBom         = New-Object System.Text.UTF8Encoding $false

function Write-Step($m) { Write-Host ("[rmm-ssh] " + $m) }

function Write-Utf8NoBomLines([string]$Path, [string[]]$Lines) {
  [System.IO.File]::WriteAllLines($Path, [string[]]$Lines, $utf8NoBom)
}

function New-RandomPassword([int]$Length = 20) {
  # Guarantee upper, lower, digit, and symbol so Windows complexity policies always pass.
  $upper  = [char[]](65..90)
  $lower  = [char[]](97..122)
  $digits = [char[]](48..57)
  $syms   = [char[]]'!@#%^&*_-+='
  $all    = $upper + $lower + $digits + $syms
  $chars  = @(
    ($upper  | Get-Random),
    ($lower  | Get-Random),
    ($digits | Get-Random),
    ($syms   | Get-Random)
  ) + (1..($Length - 4) | ForEach-Object { $all | Get-Random })
  return -join ($chars | Get-Random -Count $chars.Count)
}

if ($PSVersionTable.PSVersion.Major -lt 5) { throw 'PowerShell 5.1 or later required.' }

# --- Phase 2 mode: transcript everything into an ACL-protected directory -----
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
  # Use double quotes (NOT single quotes): powershell.exe -File passes single quotes literally.
  $arg = "-NoProfile -ExecutionPolicy Bypass -File `"$PSCommandPath`" -Phase2 -UserName `"$UserName`" -Port $Port"
  if ($CreateUser)    { $arg += ' -CreateUser' }
  if ($PwshVersion)   { $arg += " -PwshVersion `"$PwshVersion`"" }
  if ($PublicKeyFile) { $arg += " -PublicKeyFile `"$PublicKeyFile`"" }
  elseif ($PSBoundParameters.ContainsKey('PublicKey')) { $arg += " -PublicKey `"$PublicKey`"" }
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

function Invoke-SshdConfigTest([string]$ConfigPath = '') {
  # Temporarily relax ErrorActionPreference so PS 5.1 does not throw on sshd.exe stderr.
  $exe = Join-Path $env:windir 'System32\OpenSSH\sshd.exe'
  $prevEap = $ErrorActionPreference
  $ErrorActionPreference = 'Continue'
  try {
    $output = if ($ConfigPath) { & $exe -t -f $ConfigPath 2>&1 } else { & $exe -t 2>&1 }
    $rc = $LASTEXITCODE
    return [pscustomobject]@{
      ExitCode = $rc
      Output   = (($output | Out-String).Trim() -replace '\s+', ' ')
    }
  } finally {
    $ErrorActionPreference = $prevEap
  }
}

function Collect-SshdFailureDiagnostics {
  $parts = @()
  try {
    $res = Invoke-SshdConfigTest
    $parts += ("sshd -t (rc=$($res.ExitCode)): " + $(if ($res.Output) { $res.Output } else { 'ok' }))
  } catch { $parts += "sshd -t: unavailable ($($_.Exception.Message))" }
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

# --- 0. Preconditions --------------------------------------------------------
$identity = [Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()
if (-not $identity.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
  throw 'Run this script from an elevated (Administrator) PowerShell session.'
}

$sshdDir           = Join-Path $env:ProgramData 'ssh'
$sshdConfig        = Join-Path $sshdDir 'sshd_config'
$adminKeys         = Join-Path $sshdDir 'administrators_authorized_keys'
$sshdExe           = Join-Path $env:windir 'System32\OpenSSH\sshd.exe'
$sshdDefaultConfig = Join-Path $env:windir 'System32\OpenSSH\sshd_config_default'

# --- 1. Resolve the public key (file wins over the embedded project key) -----
if ($PublicKeyFile) {
  if (-not (Test-Path $PublicKeyFile)) { throw "PublicKeyFile not found: $PublicKeyFile" }
  $keyText = (Get-Content -Path $PublicKeyFile -Raw).Trim()
} else {
  $keyText = $PublicKey.Trim()
}
if ($keyText -notmatch '^(ssh-(rsa|dss|ed25519)|ecdsa-sha2-nistp(256|384|521)|sk-(ssh-ed25519|ecdsa-sha2-nistp256)@openssh\.com)\s+[A-Za-z0-9+/=]+') {
  throw 'The resolved key does not look like a valid SSH public key (<type> <base64> [comment]).'
}
$keyType = ($keyText -split '\s+')[0]

# --- 2. Install the OpenSSH Server feature (system level) --------------------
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

if (-not (Test-Path $sshdExe)) {
  Exit-Staged "the OpenSSH payload has not materialized (sshd.exe missing at $sshdExe)"
}
if (-not (Get-Service -Name sshd -ErrorAction SilentlyContinue)) {
  Exit-Staged 'the sshd service is not registered yet (payload pending reboot?)'
}

if (-not (Test-Path $sshdConfig)) {
  if (-not (Test-Path $sshdDir)) { New-Item -ItemType Directory -Path $sshdDir -Force | Out-Null }
  if (Test-Path $sshdDefaultConfig) {
    Write-Step "Seeding $sshdConfig from $sshdDefaultConfig"
    Copy-Item -Path $sshdDefaultConfig -Destination $sshdConfig -Force
  } else {
    Write-Step "sshd_config_default not found -- writing minimal RMM CI base config to $sshdConfig"
    Write-Utf8NoBomLines -Path $sshdConfig -Lines @(
      '# Written by enable-rmm-ssh.ps1',
      'AuthorizedKeysFile .ssh/authorized_keys'
    )
  }
}

# --- 3. PowerShell 7 (pwsh) --------------------------------------------------
$pwshDir = Join-Path $env:ProgramFiles 'PowerShell\7'
$pwshExe = $null
$pwshCmd = Get-Command pwsh.exe -ErrorAction SilentlyContinue
if ($pwshCmd) {
  $pwshExe = $pwshCmd.Source
  $pwshDir = Split-Path -Parent $pwshExe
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
    if ($ver -eq $PinnedPwshVersion -and $zipArch -eq 'win-x64') { $sha = $PinnedPwshSha256 }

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

# Machine PATH (preserve unexpanded REG_EXPAND_SZ entries such as %SystemRoot%)
if ($pwshExe) {
  $envSubKey = 'SYSTEM\CurrentControlSet\Control\Session Manager\Environment'
  $regKey    = [Microsoft.Win32.Registry]::LocalMachine.OpenSubKey($envSubKey, $true)
  try {
    $rawPath = [string]$regKey.GetValue('Path', '', [Microsoft.Win32.RegistryValueOptions]::DoNotExpandEnvironmentNames)
    $entries = @($rawPath -split ';' | Where-Object { $_ })
    if ($entries -notcontains $pwshDir) {
      Write-Step "Adding $pwshDir to the machine PATH"
      $newPath = ($entries + $pwshDir) -join ';'
      $regKey.SetValue('Path', $newPath, [Microsoft.Win32.RegistryValueKind]::ExpandString)
    }
  } finally {
    $regKey.Close()
  }
}

# --- 4. Account + group ------------------------------------------------------
$adminsGroup = (Get-LocalGroup | Where-Object { $_.SID.Value -eq 'S-1-5-32-544' } | Select-Object -First 1).Name
if (-not $adminsGroup) { throw 'Could not resolve the Administrators group (S-1-5-32-544).' }

# Prepare password upfront so New-LocalUser never prompts interactively.
$generatedPlain = $null
if ($SetPassword) {
  $securePassword = $SetPassword
} else {
  $generatedPlain = New-RandomPassword -Length 20
  $securePassword = ConvertTo-SecureString $generatedPlain -AsPlainText -Force
}

$passwordAlreadyApplied = $false
if (-not $CreateUser) {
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
    New-LocalUser -Name $UserName -Password $securePassword -AccountNeverExpires:$true -PasswordNeverExpires:$true -Description 'RMM CI/CD provisioning account (SSH-only)' | Out-Null
    $passwordAlreadyApplied = $true
  } else {
    Write-Step "User '$UserName' already exists"
    if (-not $existing.Enabled) { Enable-LocalUser -Name $UserName }
  }

  Write-Step "Adding '$UserName' to '$adminsGroup'"
  Add-LocalGroupMember -Group $adminsGroup -Member $UserName -ErrorAction SilentlyContinue

  Write-Step 'Setting LocalAccountTokenFilterPolicy=1 so SSH sessions of this account are elevated'
  $uacPath = 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Policies\System'
  if (-not (Test-Path $uacPath)) { New-Item -Path $uacPath -Force | Out-Null }
  Set-ItemProperty -Path $uacPath -Name 'LocalAccountTokenFilterPolicy' -Value 1 -Type DWord
}

if (-not $passwordAlreadyApplied) {
  if ($SetPassword) {
    Write-Step 'Setting / resetting the password from -SetPassword'
  } else {
    Write-Step 'Applying generated one-time random password (stored nowhere)'
  }
  Set-LocalUser -Name $UserName -Password $securePassword -PasswordNeverExpires:$true
}
if ($generatedPlain) {
  Write-Warning ("Password for {0} (shown once{1}): {2}" -f $UserName, $(if ($transcriptStarted) { ", recorded in $Phase2LogPath -- delete the log after use" } else { ', not stored' }), $generatedPlain)
}

# --- 5. Bind the public key --------------------------------------------------
Write-Step "Binding public key ($keyType) into $adminKeys"
if (-not (Test-Path $sshdDir)) { New-Item -ItemType Directory -Path $sshdDir -Force | Out-Null }

$currentKeys = @()
if (Test-Path $adminKeys) {
  $currentKeys = @(Get-Content -Path $adminKeys | ForEach-Object { $_.Trim() } | Where-Object { $_ })
}
if ($currentKeys -notcontains $keyText) {
  $currentKeys += $keyText
  Write-Utf8NoBomLines -Path $adminKeys -Lines $currentKeys
} else {
  # Re-write cleanly as UTF-8 without BOM in case an older file had a BOM.
  Write-Utf8NoBomLines -Path $adminKeys -Lines $currentKeys
  Write-Step 'Key already present -- normalized encoding'
}

# Win32-OpenSSH requires administrators_authorized_keys to be owned by
# Administrators or SYSTEM, with inheritance disabled and ONLY SYSTEM +
# Administrators in the DACL (NEVER an individual user ACE).
$acl = New-Object System.Security.AccessControl.FileSecurity
$sidSystem         = New-Object System.Security.Principal.SecurityIdentifier 'S-1-5-18'
$sidAdministrators = New-Object System.Security.Principal.SecurityIdentifier 'S-1-5-32-544'
$acl.SetOwner($sidAdministrators)
$acl.SetAccessRuleProtection($true, $false)
foreach ($sid in @($sidSystem, $sidAdministrators)) {
  $acl.AddAccessRule((New-Object System.Security.AccessControl.FileSystemAccessRule($sid, 'FullControl', 'Allow')))
}
Set-Acl -LiteralPath $adminKeys -AclObject $acl

# --- 6. Configure sshd -------------------------------------------------------
$shellExe = if ($pwshExe) { $pwshExe } else { 'C:\Windows\System32\WindowsPowerShell\v1.0\powershell.exe' }
Write-Step "Configuring sshd_config (auth, port; default shell via registry: $shellExe)"

$lines = @(Get-Content -Path $sshdConfig)
$firstMatch = -1
for ($i = 0; $i -lt $lines.Count; $i++) {
  if ($lines[$i] -match '^\s*Match\b') { $firstMatch = $i; break }
}
if ($firstMatch -lt 0)     { $head = $lines;                       $tail = @() }
elseif ($firstMatch -eq 0) { $head = @();                          $tail = $lines }
else                       { $head = $lines[0..($firstMatch - 1)]; $tail = $lines[$firstMatch..($lines.Count - 1)] }

# Only strip managed directives (narrow Subsystem to sftp so other subsystems like powershell stay intact).
$head = @($head | Where-Object {
  $_ -notmatch '^\s*(DefaultShell|PubkeyAuthentication|PasswordAuthentication|Port)\b' -and
  $_ -notmatch '^\s*Subsystem\s+sftp\b'
})

# Trim trailing blank lines on $head so re-runs do not accumulate whitespace.
while ($head.Count -gt 0 -and $head[$head.Count - 1] -notmatch '\S') {
  $head = if ($head.Count -eq 1) { @() } else { $head[0..($head.Count - 2)] }
}

# Drop any existing Match Group block for administrators (English or localized).
# In sshd_config, every line after Match belongs to that block until the next Match or EOF.
$adminMatchPattern = '^\s*Match\s+Group\s+"?(administrators|' + [regex]::Escape($adminsGroup) + ')"?(\s|$)'
$tailOut    = @()
$skipAdmins = $false
foreach ($ln in $tail) {
  if ($ln -match '^\s*Match\b') {
    $skipAdmins = ($ln -match $adminMatchPattern)
    if (-not $skipAdmins) { $tailOut += $ln }
    continue
  }
  if ($skipAdmins) { continue }
  $tailOut += $ln
}

# Use the SID-resolved localized group name (lowercase 'administrators' on English builds).
$matchGroupName = if ($adminsGroup -ieq 'Administrators') {
  'administrators'
} elseif ($adminsGroup -match '\s') {
  '"' + $adminsGroup + '"'
} else {
  $adminsGroup
}

$newCfg = @()
$newCfg += $head
if ($newCfg.Count -gt 0) { $newCfg += '' }
$newCfg += 'Subsystem sftp sftp-server.exe'
$newCfg += 'PubkeyAuthentication yes'
$newCfg += 'PasswordAuthentication no'
$newCfg += "Port $Port"
$newCfg += ''
$newCfg += "Match Group $matchGroupName"
$newCfg += '    AuthorizedKeysFile __PROGRAMDATA__/ssh/administrators_authorized_keys'
if ($tailOut.Count -gt 0) {
  $newCfg += ''
  $newCfg += $tailOut
}

# Pre-validate candidate config before replacing sshd_config (only when host keys already exist;
# otherwise sshd -t fails with "no hostkeys available" before first service start).
$existingHostKeys = @(Get-ChildItem -Path (Join-Path $sshdDir 'ssh_host_*_key') -ErrorAction SilentlyContinue)
$tmpCfg = "$sshdConfig.rmm-tmp"
Write-Utf8NoBomLines -Path $tmpCfg -Lines $newCfg
if ($existingHostKeys.Count -gt 0) {
  $testRes = Invoke-SshdConfigTest -ConfigPath $tmpCfg
  if ($testRes.ExitCode -ne 0) {
    Remove-Item -Path $tmpCfg -Force -ErrorAction SilentlyContinue
    throw "Generated sshd_config failed validation (sshd -t rc=$($testRes.ExitCode)): $($testRes.Output)"
  }
  Write-Step 'Candidate sshd_config passed sshd -t validation'
}

Copy-Item -Path $sshdConfig -Destination "$sshdConfig.rmm-bak" -Force
Move-Item -Path $tmpCfg -Destination $sshdConfig -Force

$regPath = 'HKLM:\SOFTWARE\OpenSSH'
if (-not (Test-Path $regPath)) { New-Item -Path $regPath -Force | Out-Null }
New-ItemProperty -Path $regPath -Name 'DefaultShell' -Value $shellExe -PropertyType String -Force | Out-Null

# --- 7. Service + firewall ---------------------------------------------------
Write-Step 'Ensuring sshd is set to Automatic'
Set-Service -Name sshd -StartupType Automatic

Write-Step "Ensuring firewall rule allows TCP/$Port inbound"
$fw = Get-NetFirewallRule -Name 'OpenSSH-Server-In-TCP' -ErrorAction SilentlyContinue
if (-not $fw) {
  $fw = Get-NetFirewallRule -DisplayName 'OpenSSH Server (sshd)' -ErrorAction SilentlyContinue | Select-Object -First 1
}
if (-not $fw) {
  New-NetFirewallRule -Name 'OpenSSH-Server-In-TCP' -DisplayName 'OpenSSH Server (sshd)' -Enabled True -Direction Inbound -Protocol TCP -LocalPort $Port -Action Allow -Profile Any | Out-Null
} else {
  Set-NetFirewallRule -Name $fw.Name -Enabled True -Direction Inbound -Protocol TCP -LocalPort $Port -Action Allow -Profile Any
}

Write-Step 'Starting / restarting sshd so the new config applies (this session may drop -- reconnect and re-run if so)'
$prevRunning = (Get-Service -Name sshd).Status -eq 'Running'
try {
  if ($prevRunning) { Restart-Service -Name sshd -Force } else { Start-Service -Name sshd }
  # On first start, sshd also generates host keys; wait up to 15s for stability and host keys.
  $deadline = (Get-Date).AddSeconds(15)
  Start-Sleep -Seconds 2
  while ((Get-Date) -lt $deadline) {
    $svc = Get-Service -Name sshd
    if ($svc.Status -ne 'Running') { throw "sshd did not stay Running after start (status: $($svc.Status))" }
    $hk = @(Get-ChildItem -Path (Join-Path $sshdDir 'ssh_host_*_key') -ErrorAction SilentlyContinue)
    if ($hk.Count -gt 0) { break }
    Start-Sleep -Seconds 1
  }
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

# --- 8. Summary --------------------------------------------------------------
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
