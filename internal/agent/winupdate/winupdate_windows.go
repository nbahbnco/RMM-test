//go:build windows

package winupdate

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/ivan/rmm/internal/agent/executor"
	"github.com/ivan/rmm/pkg/protocol"
)

func IsSupported() bool {
	return true
}

func runPlatformWinUpdate(
	ctx context.Context,
	jobID string,
	req *protocol.WinUpdateJobPayload,
	onChunk executor.OutputCallback,
) (*Outcome, error) {
	progData := os.Getenv("ProgramData")
	if progData == "" {
		progData = `C:\ProgramData`
	}
	stageRoot := filepath.Join(progData, "RMMAgent", "staging")
	_ = os.MkdirAll(stageRoot, 0o755)

	workDir, err := os.MkdirTemp(stageRoot, "rmm-wua-*")
	if err != nil {
		return &Outcome{ExitCode: -1}, fmt.Errorf("create WUA staging dir: %w", err)
	}
	defer func() { _ = os.RemoveAll(workDir) }()

	cfgPath := filepath.Join(workDir, "config.json")
	repPath := filepath.Join(workDir, "report.json")
	scriptPath := filepath.Join(workDir, "wua_runner.ps1")

	cfgBytes, err := json.Marshal(req)
	if err != nil {
		return &Outcome{ExitCode: -1}, fmt.Errorf("marshal WUA config: %w", err)
	}
	if err := os.WriteFile(cfgPath, cfgBytes, 0o600); err != nil {
		return &Outcome{ExitCode: -1}, fmt.Errorf("write WUA config: %w", err)
	}

	bom := []byte{0xEF, 0xBB, 0xBF}
	if err := os.WriteFile(scriptPath, append(bom, []byte(wuaPowerShellScript)...), 0o700); err != nil {
		return &Outcome{ExitCode: -1}, fmt.Errorf("write WUA script: %w", err)
	}

	sysRoot := os.Getenv("SystemRoot")
	if sysRoot == "" {
		sysRoot = `C:\Windows`
	}
	psExe := filepath.Join(sysRoot, `System32\WindowsPowerShell\v1.0\powershell.exe`)

	code, runErr := executor.RunIsolatedCommand(ctx, executor.CommandSpec{
		ExePath: psExe,
		Args: []string{
			"-NoLogo", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass",
			"-File", scriptPath,
			"-ConfigPath", cfgPath,
			"-ReportPath", repPath,
		},
		WorkDir: workDir,
		RunAs:   "system",
	}, onChunk)

	out := &Outcome{ExitCode: code}

	if repBytes, readErr := os.ReadFile(repPath); readErr == nil && len(repBytes) > 0 {
		// Strip UTF-8 BOM if Windows PowerShell 5.1 wrote one.
		if len(repBytes) >= 3 && repBytes[0] == 0xEF && repBytes[1] == 0xBB && repBytes[2] == 0xBF {
			repBytes = repBytes[3:]
		}
		var rep protocol.WinUpdateReportPayload
		if uErr := json.Unmarshal(repBytes, &rep); uErr == nil {
			if rep.ScannedAt.IsZero() {
				rep.ScannedAt = time.Now().UTC()
			}
			rep.TriggerJobID = jobID
			if rep.PendingUpdates == nil {
				rep.PendingUpdates = []protocol.WinUpdateItem{}
			}
			if rep.RecentHistory == nil {
				rep.RecentHistory = []protocol.WinUpdateHistoryItem{}
			}
			if rep.PendingReasons == nil {
				rep.PendingReasons = []string{}
			}
			out.Report = &rep
			out.RebootRequired = rep.RebootPending
			out.InstalledCount = rep.InstalledCount
			out.FailedCount = rep.FailedCount
			if req.Action == "install" && rep.InstalledCount == 0 && rep.FailedCount == 0 && code == 0 {
				out.AlreadyUpToDate = true
			}
		}
	}

	if runErr != nil {
		return out, runErr
	}
	if code != 0 {
		return out, fmt.Errorf("windows update %s exited with code %d (installed=%d, failed=%d)", req.Action, code, out.InstalledCount, out.FailedCount)
	}
	return out, nil
}

const wuaPowerShellScript = `param(
    [Parameter(Mandatory=$true)][string]$ConfigPath,
    [Parameter(Mandatory=$true)][string]$ReportPath
)

$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [System.Text.Encoding]::UTF8

function Normalize-KB([string]$kb) {
    $s = ($kb -as [string]).Trim().ToUpper()
    if (-not $s) { return "" }
    if ($s.StartsWith("KB")) { return $s }
    return "KB$s"
}

function Map-ResultCode([int]$code) {
    switch ($code) {
        0 { return "NotStarted" }
        1 { return "InProgress" }
        2 { return "Succeeded" }
        3 { return "SucceededWithErrors" }
        4 { return "Failed" }
        5 { return "Aborted" }
        default { return "Unknown($code)" }
    }
}

function Map-RebootBehavior([int]$rb) {
    switch ($rb) {
        0 { return "NeverReboots" }
        1 { return "AlwaysRequiresReboot" }
        2 { return "CanRequestReboot" }
        default { return "CanRequestReboot" }
    }
}

# Language-independent Microsoft WUA CategoryID GUIDs -> canonical English classification names.
function Resolve-CategoryName($cat) {
    $cid = ""
    try { $cid = ([string]$cat.CategoryID).Trim().ToLower() } catch {}
    switch ($cid) {
        "0fa1201d-4330-4fa8-8ae9-b877473b6441" { return "Security Updates" }
        "e6cf1350-c01b-414d-a61f-263d14d133b4" { return "Critical Updates" }
        "e0789628-ce08-4437-be74-2495b842f43b" { return "Definition Updates" }
        "28bc880e-0592-4cbf-8f95-c79b17911d5f" { return "Update Rollups" }
        "cd5ffd1e-e932-4e3a-bf74-18bf0b1bbd83" { return "Updates" }
        "b54e7d24-7add-428f-8b75-90a396fa584f" { return "Feature Packs" }
        "3689bdc8-b205-4af4-8d4a-a63924c5e9d5" { return "Upgrades" }
        "ebfc1fc5-71a4-4f7b-9aca-3b9a503104a0" { return "Drivers" }
    }
    return ([string]$cat.Name).Trim()
}

function Get-RebootState {
    $reasons = New-Object System.Collections.Generic.List[string]
    try {
        $sysInfo = New-Object -ComObject Microsoft.Update.SystemInfo
        if ($sysInfo.RebootRequired) {
            $reasons.Add("WindowsUpdate.RebootRequired")
        }
    } catch {}
    if (Test-Path "HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Component Based Servicing\RebootPending") {
        $reasons.Add("CBS.RebootPending")
    }
    if (Test-Path "HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\WindowsUpdate\Auto Update\RebootRequired") {
        $reasons.Add("AutoUpdate.RebootRequired")
    }
    return [pscustomobject]@{
        Pending = ($reasons.Count -gt 0)
        Reasons = @($reasons.ToArray())
    }
}

function Convert-UpdateItem($u) {
    $kbs = New-Object System.Collections.Generic.List[string]
    foreach ($k in $u.KBArticleIDs) {
        $nk = Normalize-KB ([string]$k)
        if ($nk -and -not $kbs.Contains($nk)) { $kbs.Add($nk) }
    }
    if ($kbs.Count -eq 0 -and $u.Title) {
        foreach ($m in [regex]::Matches([string]$u.Title, 'KB\d{5,8}', [System.Text.RegularExpressions.RegexOptions]::IgnoreCase)) {
            $nk = $m.Value.ToUpper()
            if (-not $kbs.Contains($nk)) { $kbs.Add($nk) }
        }
    }

    $cats = New-Object System.Collections.Generic.List[string]
    foreach ($c in $u.Categories) {
        $cname = Resolve-CategoryName $c
        if ($cname -and -not $cats.Contains($cname)) { $cats.Add($cname) }
    }

    $isDriver = ($u.Type -eq 2)
    foreach ($cn in $cats) {
        if ($cn -match 'Driver|Controlador') { $isDriver = $true }
    }

    $sev = [string]$u.MsrcSeverity
    if ([string]::IsNullOrWhiteSpace($sev)) { $sev = "Unspecified" }

    $desc = [string]$u.Description
    if ($desc.Length -gt 500) { $desc = $desc.Substring(0, 500) + "..." }

    $pubIso = $null
    try {
        if ($u.LastDeploymentChangeTime) {
            $dt = [datetime]$u.LastDeploymentChangeTime
            if ($dt.Year -gt 2000) {
                $pubIso = $dt.ToUniversalTime().ToString("o")
            }
        }
    } catch {}

    $rb = "CanRequestReboot"
    try { $rb = Map-RebootBehavior ([int]$u.InstallationBehavior.RebootBehavior) } catch {}

    $maxBytes = [int64]0
    try { $maxBytes = [int64]$u.MaxDownloadSize } catch {}

    return [pscustomobject]@{
        update_id               = [string]$u.Identity.UpdateID
        revision_number         = [int]$u.Identity.RevisionNumber
        title                   = [string]$u.Title
        description             = $desc
        kb_ids                  = @($kbs.ToArray())
        categories              = @($cats.ToArray())
        msrc_severity           = $sev
        is_downloaded           = [bool]$u.IsDownloaded
        is_mandatory            = [bool]$u.IsMandatory
        is_driver               = [bool]$isDriver
        reboot_behavior         = $rb
        max_download_size_bytes = $maxBytes
        support_url             = [string]$u.SupportUrl
        published_at            = $pubIso
    }
}

function Match-CategoryToken($item, [string[]]$wantedCats) {
    if (-not $wantedCats -or $wantedCats.Count -eq 0) { return $true }
    $catText = (($item.categories -join " ") + " " + $item.msrc_severity + " " + $item.title).ToLower()
    foreach ($tok in $wantedCats) {
        $t = ($tok -as [string]).Trim().ToLower()
        switch ($t) {
            "all"        { return $true }
            "security"   { if (($item.categories -join " ") -match "(?i)Security|Seguridad") { return $true } }
            "critical"   { if (($item.categories -join " ") -match "(?i)Critical|Cr.tic" -or $item.msrc_severity -eq "Critical") { return $true } }
            "definition" { if ($catText -match "definition|definici|defender|security intelligence|inteligencia de seguridad") { return $true } }
            "rollup"     { if ($catText -match "rollup|cumulative|acumulativ") { return $true } }
            "drivers"    { if ($item.is_driver) { return $true } }
            "updates"    { if (-not $item.is_driver) { return $true } }
            default      { if ($catText.Contains($t)) { return $true } }
        }
    }
    return $false
}

$cfg = Get-Content -LiteralPath $ConfigPath -Raw -Encoding UTF8 | ConvertFrom-Json
$action = ([string]$cfg.action).ToLower()

$wuaSvc = Get-Service -Name wuauserv -ErrorAction SilentlyContinue
$svcSummary = "missing"
if ($wuaSvc) {
    $svcSummary = "$($wuaSvc.Status) ($($wuaSvc.StartType))"
    if ($wuaSvc.StartType -eq 'Disabled') {
        throw "Windows Update service (wuauserv) is Disabled by policy on this endpoint"
    }
}

$includeDrivers = [bool]$cfg.include_drivers -or [bool]$cfg.include_optional
if ($cfg.categories) {
    foreach ($c in $cfg.categories) {
        if (([string]$c).ToLower() -match "driver") { $includeDrivers = $true }
    }
}

$criteria = if ($includeDrivers) { "IsInstalled=0 and IsHidden=0" } else { "IsInstalled=0 and IsHidden=0 and Type='Software'" }
Write-Output "[wua] connecting to Microsoft.Update.Session (service: $svcSummary)..."
$session = New-Object -ComObject Microsoft.Update.Session
$session.ClientApplicationID = "RMM-Agent-WinUpdate"
$searcher = $session.CreateUpdateSearcher()

Write-Output "[wua] scanning Windows Update catalog ($criteria)..."
$sw = [System.Diagnostics.Stopwatch]::StartNew()
$searchRes = $searcher.Search($criteria)
$sw.Stop()
Write-Output ("[wua] catalog scan completed in {0:N1}s: {1} pending update(s) discovered." -f $sw.Elapsed.TotalSeconds, $searchRes.Updates.Count)

$installedOutcomes = New-Object System.Collections.Generic.List[psobject]
$installedCount = 0
$failedCount = 0
$installExitCode = 0

if ($action -eq "install") {
    $wantIDs = @{}
    if ($cfg.update_ids) {
        foreach ($id in $cfg.update_ids) {
            $s = ([string]$id).Trim().ToLower()
            if ($s) { $wantIDs[$s] = $true }
        }
    }
    $wantKBs = @{}
    if ($cfg.kb_ids) {
        foreach ($kb in $cfg.kb_ids) {
            $nk = Normalize-KB ([string]$kb)
            if ($nk) { $wantKBs[$nk] = $true }
        }
    }
    $excludeKBs = @{}
    if ($cfg.exclude_kb_ids) {
        foreach ($kb in $cfg.exclude_kb_ids) {
            $nk = Normalize-KB ([string]$kb)
            if ($nk) { $excludeKBs[$nk] = $true }
        }
    }
    $wantSev = @()
    if ($cfg.severities) {
        $wantSev = @($cfg.severities | ForEach-Object { ([string]$_).Trim().ToLower() } | Where-Object { $_ })
    }
    $wantCats = @()
    if ($cfg.categories) {
        $wantCats = @($cfg.categories | ForEach-Object { ([string]$_).Trim() } | Where-Object { $_ })
    }

    $toProcess = New-Object -ComObject Microsoft.Update.UpdateColl
    for ($i = 0; $i -lt $searchRes.Updates.Count; $i++) {
        $u = $searchRes.Updates.Item($i)
        $meta = Convert-UpdateItem $u

        $excluded = $false
        foreach ($kb in $meta.kb_ids) {
            if ($excludeKBs.ContainsKey($kb)) { $excluded = $true; break }
        }
        if ($excluded) {
            Write-Output "[wua] skipping excluded update: $($meta.title)"
            continue
        }

        $explicitMode = ($wantIDs.Count -gt 0) -or ($wantKBs.Count -gt 0)
        if ($explicitMode) {
            $matched = $wantIDs.ContainsKey($meta.update_id.ToLower())
            if (-not $matched) {
                foreach ($kb in $meta.kb_ids) {
                    if ($wantKBs.ContainsKey($kb)) { $matched = $true; break }
                }
            }
            if (-not $matched) { continue }
        } else {
            if (-not [bool]$cfg.include_optional) {
                try {
                    if ($u.BrowseOnly) { continue }
                } catch {}
            }
            if (-not (Match-CategoryToken $meta $wantCats)) { continue }
            if ($wantSev.Count -gt 0 -and -not ($wantSev -contains $meta.msrc_severity.ToLower())) { continue }
        }

        $interactive = $false
        try { $interactive = [bool]$u.InstallationBehavior.CanRequestUserInput } catch {}
        if ($interactive) {
            Write-Output "[wua] skipping interactive-only update (requires UI): $($meta.title)"
            continue
        }

        if (-not $u.EulaAccepted) {
            $u.AcceptEula()
        }
        [void]$toProcess.Add($u)
    }

    if ($toProcess.Count -eq 0) {
        Write-Output "[wua] 0 matching updates pending installation — endpoint is already compliant."
    } else {
        $toDownload = New-Object -ComObject Microsoft.Update.UpdateColl
        for ($i = 0; $i -lt $toProcess.Count; $i++) {
            $u = $toProcess.Item($i)
            if (-not $u.IsDownloaded) {
                [void]$toDownload.Add($u)
            }
        }

        if ($toDownload.Count -gt 0) {
            Write-Output "[wua] downloading $($toDownload.Count) update(s) via Windows Update Agent..."
            $downloader = $session.CreateUpdateDownloader()
            $downloader.Updates = $toDownload
            $dlRes = $downloader.Download()
            Write-Output "[wua] download finished with ResultCode=$(Map-ResultCode ([int]$dlRes.ResultCode)) (HResult=0x$('{0:X8}' -f ($dlRes.HResult -band 0xFFFFFFFF)))"
        }

        $readyToInstall = New-Object -ComObject Microsoft.Update.UpdateColl
        for ($i = 0; $i -lt $toProcess.Count; $i++) {
            $u = $toProcess.Item($i)
            if ($u.IsDownloaded) {
                [void]$readyToInstall.Add($u)
            } else {
                $m = Convert-UpdateItem $u
                $failedCount++
                $installedOutcomes.Add([pscustomobject]@{
                    update_id       = $m.update_id
                    title           = $m.title
                    kb_ids          = @($m.kb_ids)
                    result_code     = "DownloadFailed"
                    hresult         = [int64]-1
                    reboot_required = $false
                })
                Write-Output "[wua] ERROR: update failed to download: $($m.title)"
            }
        }

        if ($readyToInstall.Count -gt 0) {
            for ($i = 0; $i -lt $readyToInstall.Count; $i++) {
                Write-Output "[wua] queued for installation ($($i+1)/$($readyToInstall.Count)): $($readyToInstall.Item($i).Title)"
            }
            $installer = $session.CreateUpdateInstaller()
            $installer.Updates = $readyToInstall
            Write-Output "[wua] invoking WUA UpdateInstaller.Install()..."
            $instRes = $installer.Install()
            for ($i = 0; $i -lt $readyToInstall.Count; $i++) {
                $u = $readyToInstall.Item($i)
                $m = Convert-UpdateItem $u
                $ur = $instRes.GetUpdateResult($i)
                $rcStr = Map-ResultCode ([int]$ur.ResultCode)
                $reb = [bool]$ur.RebootRequired
                if ($ur.ResultCode -eq 2 -or $ur.ResultCode -eq 3) {
                    $installedCount++
                } else {
                    $failedCount++
                }
                $installedOutcomes.Add([pscustomobject]@{
                    update_id       = $m.update_id
                    title           = $m.title
                    kb_ids          = @($m.kb_ids)
                    result_code     = $rcStr
                    hresult         = [int64]$ur.HResult
                    reboot_required = $reb
                })
                Write-Output "[wua] result [$rcStr] RebootRequired=$reb : $($m.title)"
            }
        }

        if ($failedCount -gt 0 -and $installedCount -eq 0) {
            $installExitCode = 2
        }

        Write-Output "[wua] refreshing post-install Windows Update compliance snapshot..."
        $searchRes = $searcher.Search($criteria)
    }
}

$pendingList = New-Object System.Collections.Generic.List[psobject]
$secCount = 0
$critCount = 0
$drvCount = 0

for ($i = 0; $i -lt $searchRes.Updates.Count; $i++) {
    $u = $searchRes.Updates.Item($i)
    $item = Convert-UpdateItem $u
    $pendingList.Add($item)
    $catJoined = ($item.categories -join " ")
    if ($catJoined -match "(?i)Security|Seguridad") { $secCount++ }
    if ($catJoined -match "(?i)Critical|Cr.tic" -or $item.msrc_severity -eq "Critical") { $critCount++ }
    if ($item.is_driver) { $drvCount++ }
    if ($action -eq "scan") {
        $kbLabel = if ($item.kb_ids.Count -gt 0) { $item.kb_ids -join "," } else { "no-KB" }
        $mb = [math]::Round($item.max_download_size_bytes / 1MB, 1)
        Write-Output "[wua] PENDING [$($item.msrc_severity)] ($kbLabel, ${mb}MB): $($item.title)"
    }
}
if ($action -eq "scan" -and $pendingList.Count -eq 0) {
    Write-Output "[wua] endpoint has 0 pending updates."
}

$historyList = New-Object System.Collections.Generic.List[psobject]
$lastInstallIso = $null
try {
    $totalHist = [int]$searcher.GetTotalHistoryCount()
    if ($totalHist -gt 0) {
        $take = [int][math]::Min($totalHist, 40)
        $rawHist = $searcher.QueryHistory([int]0, $take)
        foreach ($h in $rawHist) {
            if ([string]::IsNullOrWhiteSpace($h.Title)) { continue }
            $kb = ""
            $m = [regex]::Match([string]$h.Title, 'KB\d{5,8}', [System.Text.RegularExpressions.RegexOptions]::IgnoreCase)
            if ($m.Success) { $kb = $m.Value.ToUpper() }
            $op = if ($h.Operation -eq 2) { "Uninstallation" } else { "Installation" }
            $rc = Map-ResultCode ([int]$h.ResultCode)
            $dtIso = $null
            try {
                $dt = ([datetime]$h.Date).ToUniversalTime()
                if ($dt.Year -gt 2000) {
                    $dtIso = $dt.ToString("o")
                    if (-not $lastInstallIso -and $op -eq "Installation" -and ($h.ResultCode -eq 2 -or $h.ResultCode -eq 3)) {
                        $lastInstallIso = $dtIso
                    }
                }
            } catch {}
            $historyList.Add([pscustomobject]@{
                update_id    = [string]$h.UpdateIdentity.UpdateID
                title        = [string]$h.Title
                kb_id        = $kb
                operation    = $op
                result_code  = $rc
                hresult      = [int64]$h.HResult
                installed_at = $dtIso
            })
            if ($historyList.Count -ge 25) { break }
        }
    }
} catch {}

$auSummary = "Windows Default"
try {
    $auPol = Get-ItemProperty "HKLM:\SOFTWARE\Policies\Microsoft\Windows\WindowsUpdate\AU" -ErrorAction SilentlyContinue
    if ($auPol -and $null -ne $auPol.NoAutoUpdate -and $auPol.NoAutoUpdate -eq 1) {
        $auSummary = "GPO: Automatic Updates Disabled (RMM Managed)"
    } elseif ($auPol -and $null -ne $auPol.AUOptions) {
        $auSummary = "GPO AUOptions=$($auPol.AUOptions)"
    }
} catch {}

$rebState = Get-RebootState
$wuaSvcAfter = Get-Service -Name wuauserv -ErrorAction SilentlyContinue
if ($wuaSvcAfter) {
    $svcSummary = "$($wuaSvcAfter.Status) ($($wuaSvcAfter.StartType))"
}

$report = [pscustomobject]@{
    scanned_at        = [datetime]::UtcNow.ToString("o")
    reboot_pending    = [bool]$rebState.Pending
    pending_reasons   = @($rebState.Reasons)
    wu_service_status = $svcSummary
    au_options        = $auSummary
    last_install_at   = $lastInstallIso
    pending_count     = $pendingList.Count
    security_count    = $secCount
    critical_count    = $critCount
    driver_count      = $drvCount
    installed_count   = $installedCount
    failed_count      = $failedCount
    pending_updates   = @($pendingList.ToArray())
    recent_history    = @($historyList.ToArray())
    installed_results = @($installedOutcomes.ToArray())
}

$jsonOut = ConvertTo-Json -InputObject $report -Depth 8
[System.IO.File]::WriteAllText($ReportPath, $jsonOut, [System.Text.UTF8Encoding]::new($false))

Write-Output "[wua] summary: pending=$($pendingList.Count) (security=$secCount, critical=$critCount, drivers=$drvCount) reboot_pending=$($rebState.Pending)"

if ($action -eq "install" -and [bool]$cfg.auto_reboot -and [bool]$rebState.Pending -and $installExitCode -eq 0) {
    $delay = [int]$cfg.reboot_delay_seconds
    if ($delay -le 0) { $delay = 60 }
    Write-Output "[wua] auto_reboot enabled and reboot is pending — scheduling system restart in ${delay}s..."
    & "$env:SystemRoot\System32\shutdown.exe" /r /t $delay /c "RMM Windows Update Maintenance Reboot" | Out-Null
}

exit $installExitCode
`
