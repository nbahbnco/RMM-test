package hub

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/ivan/rmm/internal/server/db"
	"github.com/ivan/rmm/pkg/pki"
	"github.com/ivan/rmm/pkg/protocol"
)

var safeServiceNameRe = regexp.MustCompile(`^[A-Za-z0-9._\- ]{1,128}$`)

func ruleAppliesToAgent(rule db.MonitorRule, ag *db.Agent) bool {
	if ag == nil {
		return false
	}
	if rule.OrgID != "" && rule.OrgID != ag.OrgID {
		return false
	}
	if rule.GroupID != "" {
		found := false
		for _, g := range ag.Groups {
			if g.ID == rule.GroupID {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	if rule.OrgGroupID != "" {
		found := false
		for _, og := range ag.OrgGroups {
			if og.ID == rule.OrgGroupID {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func compareNumeric(val float64, op string, threshold float64) bool {
	switch op {
	case "gt":
		return val > threshold
	case "lt":
		return val < threshold
	case "eq":
		return val == threshold
	default:
		return val > threshold
	}
}

// EvaluateTelemetryMonitors checks all enabled telemetry rules against an incoming live sample,
// opening/updating alerts, auto-resolving recovered conditions, and firing auto-remediation jobs when due.
func (h *Hub) EvaluateTelemetryMonitors(ctx context.Context, agentID string, sample protocol.TelemetryPayload) {
	ag, err := h.store.GetAgent(ctx, agentID)
	if err != nil {
		return
	}
	rules, err := h.store.ListMonitorRules(ctx, true)
	if err != nil || len(rules) == 0 {
		return
	}

	for _, rule := range rules {
		if !ruleAppliesToAgent(rule, ag) {
			continue
		}

		switch rule.MetricType {
		case "cpu_pct":
			if compareNumeric(sample.CPUPercent, rule.Operator, rule.Threshold) {
				valStr := fmt.Sprintf("%.1f%%", sample.CPUPercent)
				msg := fmt.Sprintf("CPU usage %s breached threshold (%s %.1f%%)", valStr, rule.Operator, rule.Threshold)
				h.handleBreach(ctx, ag, rule, valStr, msg, "", map[string]any{"cpu_percent": sample.CPUPercent})
			} else {
				_, _ = h.store.AutoResolveAlertForRule(ctx, agentID, rule.ID)
			}

		case "memory_pct":
			if compareNumeric(sample.MemoryPercent, rule.Operator, rule.Threshold) {
				valStr := fmt.Sprintf("%.1f%% (%d/%d MB)", sample.MemoryPercent, sample.MemoryUsedMB, sample.MemoryTotalMB)
				msg := fmt.Sprintf("Memory usage %s breached threshold (%s %.1f%%)", valStr, rule.Operator, rule.Threshold)
				h.handleBreach(ctx, ag, rule, valStr, msg, "", map[string]any{
					"memory_percent": sample.MemoryPercent,
					"memory_used_mb": sample.MemoryUsedMB,
				})
			} else {
				_, _ = h.store.AutoResolveAlertForRule(ctx, agentID, rule.ID)
			}

		case "disk_free_pct":
			targetDrive := strings.ToUpper(strings.TrimSpace(rule.TargetMatch))
			var breachedDisk *protocol.DiskTelemetry
			for i := range sample.Disks {
				d := sample.Disks[i]
				if targetDrive != "" && strings.ToUpper(d.DeviceID) != targetDrive {
					continue
				}
				if compareNumeric(d.FreePercent, rule.Operator, rule.Threshold) {
					if breachedDisk == nil || d.FreePercent < breachedDisk.FreePercent {
						cp := d
						breachedDisk = &cp
					}
				}
			}
			if breachedDisk != nil {
				valStr := fmt.Sprintf("%s %.1f%% free (%.2f / %.2f GB)", breachedDisk.DeviceID, breachedDisk.FreePercent, breachedDisk.FreeGB, breachedDisk.TotalGB)
				msg := fmt.Sprintf("Low disk space on %s: %.1f%% free (threshold %s %.1f%%)", breachedDisk.DeviceID, breachedDisk.FreePercent, rule.Operator, rule.Threshold)
				h.handleBreach(ctx, ag, rule, valStr, msg, breachedDisk.DeviceID, breachedDisk)
			} else if len(sample.Disks) > 0 {
				_, _ = h.store.AutoResolveAlertForRule(ctx, agentID, rule.ID)
			}

		case "service_stopped":
			targetSvc := strings.TrimSpace(rule.TargetMatch)
			var matched string
			for _, svcName := range sample.StoppedAutoServices {
				if targetSvc == "" || strings.EqualFold(svcName, targetSvc) || strings.Contains(strings.ToLower(svcName), strings.ToLower(targetSvc)) {
					matched = svcName
					break
				}
			}
			if matched != "" {
				msg := fmt.Sprintf("Automatic Windows service %q is stopped", matched)
				h.handleBreach(ctx, ag, rule, matched, msg, matched, map[string]any{
					"service":               matched,
					"stopped_auto_services": sample.StoppedAutoServices,
				})
			} else {
				_, _ = h.store.AutoResolveAlertForRule(ctx, agentID, rule.ID)
			}

		case "event_log":
			if len(sample.NewEvents) == 0 {
				continue
			}
			target := strings.TrimSpace(rule.TargetMatch)
			for _, ev := range sample.NewEvents {
				if matchEventRule(ev, target, int(rule.Threshold)) {
					valStr := fmt.Sprintf("%s #%d (%s)", ev.LogName, ev.EventID, ev.Source)
					msg := fmt.Sprintf("Event %s #%d from %s: %s", ev.LogName, ev.EventID, ev.Source, ev.Message)
					h.handleBreach(ctx, ag, rule, valStr, msg, ev.Source, ev)
					break
				}
			}
		}
	}
}

func matchEventRule(ev protocol.EventLogEntry, target string, thresholdID int) bool {
	if target == "" && thresholdID == 0 {
		return true
	}
	if thresholdID > 0 && ev.EventID == thresholdID {
		return true
	}
	if target != "" {
		if id, err := strconv.Atoi(target); err == nil && ev.EventID == id {
			return true
		}
		tl := strings.ToLower(target)
		if strings.Contains(strings.ToLower(ev.Source), tl) ||
			strings.Contains(strings.ToLower(ev.Message), tl) ||
			strings.Contains(strings.ToLower(ev.LogName), tl) {
			return true
		}
	}
	return false
}

// EvaluateInventoryMonitors evaluates inventory-derived security posture rules (Defender, BitLocker, Disks).
func (h *Hub) EvaluateInventoryMonitors(ctx context.Context, agentID string, rep protocol.InventoryReportPayload) {
	ag, err := h.store.GetAgent(ctx, agentID)
	if err != nil {
		return
	}
	rules, err := h.store.ListMonitorRules(ctx, true)
	if err != nil || len(rules) == 0 {
		return
	}

	for _, rule := range rules {
		if !ruleAppliesToAgent(rule, ag) {
			continue
		}

		switch rule.MetricType {
		case "defender_disabled":
			if ag.OS != "windows" {
				continue
			}
			if !rep.Security.DefenderEnabled || !rep.Security.RealTimeProtection {
				valStr := fmt.Sprintf("AV=%v, RealTime=%v", rep.Security.DefenderEnabled, rep.Security.RealTimeProtection)
				msg := fmt.Sprintf("Microsoft Defender protection is disabled (%s)", valStr)
				h.handleBreach(ctx, ag, rule, valStr, msg, "", rep.Security)
			} else {
				_, _ = h.store.AutoResolveAlertForRule(ctx, agentID, rule.ID)
			}

		case "bitlocker_disabled":
			if ag.OS != "windows" {
				continue
			}
			blLower := strings.ToLower(rep.Security.BitLockerOSStatus)
			encrypted := strings.Contains(blLower, "fullyencrypted") ||
				strings.Contains(blLower, "encryptioninprogress") ||
				strings.Contains(blLower, "(on)")
			if !encrypted {
				status := rep.Security.BitLockerOSStatus
				if status == "" {
					status = "Not Encrypted / Unknown"
				}
				msg := fmt.Sprintf("OS volume BitLocker encryption is not active (%s)", status)
				h.handleBreach(ctx, ag, rule, status, msg, "", map[string]any{"bitlocker_os_status": status})
			} else {
				_, _ = h.store.AutoResolveAlertForRule(ctx, agentID, rule.ID)
			}
		}
	}
}

func (h *Hub) handleBreach(
	ctx context.Context,
	ag *db.Agent,
	rule db.MonitorRule,
	metricValue, message, matchedTarget string,
	details any,
) {
	alert, shouldRemediate, err := h.store.OpenOrUpdateAlert(ctx, ag.ID, ag.OrgID, rule, metricValue, message, details)
	if err != nil {
		h.logger.Warn("failed to record monitor alert", "agent_id", ag.ID, "rule", rule.Name, "err", err)
		return
	}
	if !shouldRemediate || alert == nil {
		return
	}
	jobID, remErr := h.ExecuteRemediation(ctx, ag, rule, alert, matchedTarget)
	if remErr != nil {
		h.logger.Warn("auto-remediation dispatch failed",
			"alert_id", alert.ID, "rule", rule.Name, "agent_id", ag.ID, "err", remErr)
		return
	}
	h.logger.Info("dispatched alert auto-remediation",
		"alert_id", alert.ID, "rule", rule.Name, "agent_id", ag.ID, "remediation_type", rule.RemediationType, "job_id", jobID)
}

// ExecuteRemediation triggers the configured auto-remediation action (Phase 1A script, service restart, or Phase 1B package)
// for a monitor alert and records the linked job ID and audit event.
func (h *Hub) ExecuteRemediation(
	ctx context.Context,
	ag *db.Agent,
	rule db.MonitorRule,
	alert *db.MonitorAlert,
	matchedTarget string,
) (string, error) {
	if ag == nil || alert == nil {
		return "", fmt.Errorf("agent and alert are required")
	}

	switch rule.RemediationType {
	case "restart_service":
		svcName := strings.TrimSpace(rule.RemediationTarget)
		if svcName == "" {
			svcName = strings.TrimSpace(matchedTarget)
		}
		if svcName == "" {
			svcName = strings.TrimSpace(rule.TargetMatch)
		}
		if svcName == "" || !safeServiceNameRe.MatchString(svcName) {
			return "", fmt.Errorf("invalid or missing service name %q for restart_service remediation", svcName)
		}
		body := fmt.Sprintf(
			"Write-Output '[auto-remediate] Restarting service %s...'; Restart-Service -Name '%s' -Force -ErrorAction Stop; $s = Get-Service -Name '%s'; Write-Output (\"[auto-remediate] Service {0} status is now: {1}\" -f $s.Name, $s.Status)",
			svcName, svcName, svcName,
		)
		return h.dispatchSignedRemediationScript(ctx, ag, alert, "Auto-Remediate: Restart "+svcName, "powershell", body)

	case "script":
		shell := rule.RemediationShell
		if shell == "" {
			shell = "powershell"
		}
		body := strings.TrimSpace(rule.RemediationScriptBody)
		name := "Auto-Remediate: " + rule.Name
		if rule.RemediationScriptID != "" {
			if sc, err := h.store.GetScript(ctx, rule.RemediationScriptID); err == nil && sc != nil {
				shell = sc.Shell
				body = sc.Body
				name = "Auto-Remediate: " + sc.Name
			}
		}
		if body == "" {
			return "", fmt.Errorf("no remediation script body or saved script configured")
		}
		return h.dispatchSignedRemediationScript(ctx, ag, alert, name, shell, body)

	case "package":
		if rule.RemediationPackageID == "" {
			return "", fmt.Errorf("no remediation_package_id configured")
		}
		dep, err := h.store.UpsertAgentDeployment(ctx, ag.OrgID, ag.ID, rule.RemediationPackageID, nil, false, 3)
		if err != nil {
			return "", err
		}
		job, err := h.ReconcileAgentDeployments(ctx, ag.ID)
		if err != nil {
			return "", err
		}
		jobID := ""
		if job != nil {
			jobID = job.ID
		}
		_ = h.store.MarkAlertRemediationDispatched(ctx, alert.ID, jobID)
		h.store.WriteAudit(ctx, ag.OrgID, "auto-remediation", "monitor.remediate_package", "agent", ag.ID, map[string]any{
			"alert_id":      alert.ID,
			"rule_id":       rule.ID,
			"package_id":    rule.RemediationPackageID,
			"deployment_id": dep.ID,
			"job_id":        jobID,
		})
		return jobID, nil

	default:
		return "", fmt.Errorf("remediation_type %q is not actionable", rule.RemediationType)
	}
}

func (h *Hub) dispatchSignedRemediationScript(
	ctx context.Context,
	ag *db.Agent,
	alert *db.MonitorAlert,
	name, shell, body string,
) (string, error) {
	if h.pki == nil {
		return "", fmt.Errorf("PKI signer unavailable in Hub")
	}
	sigHex := pki.SignScript(h.pki.ScriptPrivKey, shell, body)
	jobID := uuid.NewString()
	sp := protocol.ScriptJobPayload{
		Name:           name,
		Shell:          shell,
		RunAs:          "system",
		Body:           body,
		TimeoutSeconds: 180,
		SignatureHex:   sigHex,
	}
	disp := protocol.JobDispatch{
		JobID:    jobID,
		Kind:     protocol.JobKindScript,
		IssuedAt: time.Now().UTC(),
		Script:   &sp,
	}
	raw, _ := json.Marshal(disp)
	j := db.Job{
		ID:      jobID,
		OrgID:   ag.OrgID,
		AgentID: ag.ID,
		Kind:    string(protocol.JobKindScript),
		Summary: name,
		Payload: raw,
	}
	if err := h.store.CreateJob(ctx, &j); err != nil {
		return "", err
	}
	_, _ = h.DispatchJob(ctx, &j)
	_ = h.store.MarkAlertRemediationDispatched(ctx, alert.ID, j.ID)
	h.store.WriteAudit(ctx, ag.OrgID, "auto-remediation", "monitor.remediate_script", "agent", ag.ID, map[string]any{
		"alert_id": alert.ID,
		"job_id":   j.ID,
		"name":     name,
		"shell":    shell,
	})
	return j.ID, nil
}
