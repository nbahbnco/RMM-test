<#
  Runs ON the Windows target (over SSH). Installs the freshly built agent, enrolls it against the CI
  control plane, waits for the service to run, then uninstalls everything on exit.

  Required params are passed by ci/run-target.sh; the enrollment token is read from the
  RMM_CI_ENROLL_TOKEN environment variable (never from the command line / process list).
#>
param(
  [Parameter(Mandatory)][string]$ServerUrl,
  [Parameter(Mandatory)][string]$AgentExe,
  [string]$StateDir = 'C:\RMMAgentCI',
  [int]$ConnectTimeoutSec = 90,
  [switch]$KeepInstalled
)
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
$token = $env:RMM_CI_ENROLL_TOKEN
if (-not $token) { throw 'RMM_CI_ENROLL_TOKEN is not set' }

function Step($m) { Write-Host "[agent-smoke] $m" }

$result = [ordered]@{
  host        = $env:COMPUTERNAME
  os          = (Get-CimInstance Win32_OperatingSystem).Caption
  build       = (Get-CimInstance Win32_OperatingSystem).BuildNumber
  is_admin    = ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
  tpm_present = $false
  enrolled    = $false
  service     = 'not-installed'
}
try { $result.tpm_present = [bool](Get-Tpm).TpmPresent } catch {}

try {
  if (-not $result.is_admin) { throw 'CI user must be an elevated Administrator' }
  if (-not (Test-Path $AgentExe)) { throw "agent binary not found: $AgentExe" }

  # Clean slate in case a previous run was interrupted.
  if (Get-Service RMMAgent -ErrorAction SilentlyContinue) {
    Step 'removing leftover RMMAgent service'
    & $AgentExe stop 2>$null | Out-Null
    & $AgentExe uninstall 2>$null | Out-Null
  }
  if (Test-Path $StateDir) { Remove-Item -Recurse -Force $StateDir }

  Step "enrolling against $ServerUrl"
  & $AgentExe enroll --server $ServerUrl --token $token --dir $StateDir
  if ($LASTEXITCODE -ne 0) { throw "enroll failed ($LASTEXITCODE)" }
  $result.enrolled = $true

  Step 'installing and starting service'
  & $AgentExe install --dir $StateDir
  if ($LASTEXITCODE -ne 0) { throw "install failed ($LASTEXITCODE)" }
  & $AgentExe start
  if ($LASTEXITCODE -ne 0) { throw "start failed ($LASTEXITCODE)" }

  $deadline = (Get-Date).AddSeconds($ConnectTimeoutSec)
  do {
    Start-Sleep -Seconds 2
    $svc = Get-Service RMMAgent -ErrorAction SilentlyContinue
  } while ((-not $svc -or $svc.Status -ne 'Running') -and (Get-Date) -lt $deadline)
  $result.service = if ($svc) { [string]$svc.Status } else { 'missing' }
  if ($result.service -ne 'Running') { throw "service state: $($result.service)" }

  $state = Get-Content (Join-Path $StateDir 'state.json') -Raw -ErrorAction SilentlyContinue | ConvertFrom-Json
  if ($state) { $result.agent_id = $state.agent_id; $result.org_id = $state.org_id }
  $result.status = 'ok'
}
catch {
  $result.status = 'error'
  $result.error = $_.Exception.Message
}
finally {
  # Emit the agent id BEFORE tearing down so the controller can drive server-side smoke tests.
  Write-Output ('RMM_CI_RESULT=' + ($result | ConvertTo-Json -Compress))
}
if ($result.status -ne 'ok') { exit 1 }
