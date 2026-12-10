package hub

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"
	"github.com/ivan/rmm/internal/server/agentbin"
	"github.com/ivan/rmm/internal/server/catalog"
	"github.com/ivan/rmm/internal/server/db"
	"github.com/ivan/rmm/internal/server/storage"
	"github.com/ivan/rmm/internal/server/valkey"
	"github.com/ivan/rmm/pkg/pki"
	"github.com/ivan/rmm/pkg/protocol"
)

const (
	presenceTTL       = 90 * time.Second
	presignTTL        = 45 * time.Minute
	maxStoredLogBytes = 512 * 1024
)

type jobBuffers struct {
	stdout strings.Builder
	stderr strings.Builder
}

type agentConn struct {
	agentID string
	ws      *websocket.Conn
	writeMu sync.Mutex
}

func (ac *agentConn) send(ctx context.Context, msgType string, payload any) error {
	env, err := protocol.NewEnvelope(msgType, payload)
	if err != nil {
		return err
	}
	b, err := json.Marshal(env)
	if err != nil {
		return err
	}
	ac.writeMu.Lock()
	defer ac.writeMu.Unlock()
	wctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	return ac.ws.Write(wctx, websocket.MessageText, b)
}

type Hub struct {
	store  *db.Store
	vk     *valkey.Client
	s3     *storage.Store
	pki    *pki.Bundle
	logger *slog.Logger

	mu          sync.RWMutex
	conns       map[string]*agentConn
	buffers     map[string]*jobBuffers
	reconcileMu sync.Mutex

	liveMu           sync.RWMutex
	pendingBackstage map[string]*pendingBackstage
	termSessions     map[string]*TermSession

	// secretJobs holds job IDs whose stdout contains secrets (no live streaming).
	secretJobs sync.Map
}

func New(store *db.Store, vk *valkey.Client, s3 *storage.Store, pkiBundle *pki.Bundle, logger *slog.Logger) *Hub {
	return &Hub{
		store:            store,
		vk:               vk,
		s3:               s3,
		pki:              pkiBundle,
		logger:           logger,
		conns:            make(map[string]*agentConn),
		buffers:          make(map[string]*jobBuffers),
		pendingBackstage: make(map[string]*pendingBackstage),
		termSessions:     make(map[string]*TermSession),
	}
}

// StartReconciler recovers any stale in-flight deployments after a server restart and polls due retries for online hosts.
func (h *Hub) StartReconciler(ctx context.Context) {
	if err := h.store.HandleAgentDisconnectDeployments(ctx, ""); err != nil {
		h.logger.Warn("startup deployment recovery warning", "err", err)
	}
	if err := h.store.HandleAgentDisconnectWinUpdateDeployments(ctx, ""); err != nil {
		h.logger.Warn("startup windows update recovery warning", "err", err)
	}
	if err := h.store.HandleAgentDisconnectRegistryDeployments(ctx, ""); err != nil {
		h.logger.Warn("startup registry deployment recovery warning", "err", err)
	}
	if err := h.store.HandleAgentDisconnectAgentUpdates(ctx, ""); err != nil {
		h.logger.Warn("startup agent update recovery warning", "err", err)
	}
	go func() {
		ticker := time.NewTicker(3 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if agentIDs, err := h.store.ListAgentsWithDueDeployments(ctx); err == nil {
					for _, agentID := range agentIDs {
						if h.IsConnected(agentID) {
							_, _ = h.ReconcileAgentDeployments(ctx, agentID)
						}
					}
				}
				if wuAgents, err := h.store.ListAgentsWithDueWinUpdateDeployments(ctx); err == nil {
					for _, agentID := range wuAgents {
						if h.IsConnected(agentID) {
							_, _ = h.ReconcileAgentWinUpdates(ctx, agentID)
						}
					}
				}
				if regAgents, err := h.store.ListAgentsWithDueRegistryDeployments(ctx); err == nil {
					for _, agentID := range regAgents {
						if h.IsConnected(agentID) {
							_, _ = h.ReconcileAgentRegistryDeployments(ctx, agentID)
						}
					}
				}
				if updAgents, err := h.store.ListAgentsWithDueAgentUpdates(ctx); err == nil {
					for _, agentID := range updAgents {
						if h.IsConnected(agentID) {
							_, _ = h.ReconcileAgentUpdates(ctx, agentID)
						}
					}
				}
				h.ReconcileExpiredJITADSessions(ctx)
				h.ReconcileDueLocalLAPS(ctx)
			}
		}
	}()
}

// ServeAgentWS handles persistent mTLS-authenticated WebSocket sessions from endpoints.
func (h *Hub) ServeAgentWS(w http.ResponseWriter, r *http.Request) {
	if r.TLS == nil || len(r.TLS.VerifiedChains) == 0 || len(r.TLS.VerifiedChains[0]) == 0 {
		http.Error(w, "mTLS client certificate required", http.StatusUnauthorized)
		return
	}
	leaf := r.TLS.VerifiedChains[0][0]
	agentID := leaf.Subject.CommonName
	if _, err := h.store.GetAgent(r.Context(), agentID); err != nil {
		http.Error(w, "unknown agent identity", http.StatusForbidden)
		return
	}

	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		InsecureSkipVerify: true,
	})
	if err != nil {
		h.logger.Warn("websocket accept failed", "agent_id", agentID, "err", err)
		return
	}
	ws.SetReadLimit(16 * 1024 * 1024)

	ac := &agentConn{agentID: agentID, ws: ws}
	h.register(agentID, ac)
	defer func() {
		h.unregister(agentID, ac)
		_ = ws.Close(websocket.StatusNormalClosure, "closing")
	}()

	ctx := r.Context()
	_ = h.vk.MarkOnline(ctx, agentID, presenceTTL)
	_ = ac.send(ctx, protocol.MsgServerWelcome, map[string]string{"agent_id": agentID})
	h.logger.Info("agent connected via mTLS", "agent_id", agentID, "remote", r.RemoteAddr)

	// On fresh connection, clear any retry backoff timers and flush queued scripts, app deployments, Windows Updates, and Registry/ADMX policies.
	go func() {
		bg := context.Background()
		_ = h.store.ClearRetryWaitForAgent(bg, agentID)
		_ = h.store.ClearWinUpdateRetryWaitForAgent(bg, agentID)
		_ = h.store.ClearRegistryRetryWaitForAgent(bg, agentID)
		_ = h.store.ClearAgentUpdateRetryWaitForAgent(bg, agentID)
		h.flushQueuedJobs(bg, agentID)
		_, _ = h.ReconcileAgentDeployments(bg, agentID)
		_, _ = h.ReconcileAgentWinUpdates(bg, agentID)
		_, _ = h.ReconcileAgentRegistryDeployments(bg, agentID)
		_, _ = h.ReconcileAgentUpdates(bg, agentID)
	}()

	for {
		_, raw, err := ws.Read(ctx)
		if err != nil {
			h.logger.Info("agent disconnected", "agent_id", agentID, "reason", err)
			return
		}
		var env protocol.Envelope
		if err := json.Unmarshal(raw, &env); err != nil {
			continue
		}
		h.handleMessage(ctx, ac, env)
	}
}

func (h *Hub) register(agentID string, ac *agentConn) {
	h.mu.Lock()
	var superseded bool
	if prev, ok := h.conns[agentID]; ok {
		superseded = true
		_ = prev.ws.Close(websocket.StatusPolicyViolation, "superseded by new connection")
	}
	h.conns[agentID] = ac
	h.mu.Unlock()
	if superseded {
		bg := context.Background()
		_ = h.store.HandleAgentDisconnectDeployments(bg, agentID)
		_ = h.store.HandleAgentDisconnectWinUpdateDeployments(bg, agentID)
		_ = h.store.HandleAgentDisconnectRegistryDeployments(bg, agentID)
	}
}

func (h *Hub) unregister(agentID string, ac *agentConn) {
	var becameOffline bool
	h.mu.Lock()
	if cur, ok := h.conns[agentID]; ok && cur == ac {
		delete(h.conns, agentID)
		becameOffline = true
	}
	h.mu.Unlock()

	if becameOffline {
		h.cleanupLiveForAgent(agentID)
		bg := context.Background()
		_ = h.vk.MarkOffline(bg, agentID)
		if err := h.store.HandleAgentDisconnectDeployments(bg, agentID); err != nil {
			h.logger.Warn("handle disconnect deployments failed", "agent_id", agentID, "err", err)
		}
		if err := h.store.HandleAgentDisconnectWinUpdateDeployments(bg, agentID); err != nil {
			h.logger.Warn("handle disconnect winupdates failed", "agent_id", agentID, "err", err)
		}
		if err := h.store.HandleAgentDisconnectRegistryDeployments(bg, agentID); err != nil {
			h.logger.Warn("handle disconnect registry deployments failed", "agent_id", agentID, "err", err)
		}
		_ = h.store.HandleAgentDisconnectAgentUpdates(bg, agentID)
	}
}

func (h *Hub) IsConnected(agentID string) bool {
	h.mu.RLock()
	_, ok := h.conns[agentID]
	h.mu.RUnlock()
	return ok
}

// DispatchJob pushes a newly created job immediately if the agent is connected, otherwise leaves it queued for reconnect.
func (h *Hub) DispatchJob(ctx context.Context, j *db.Job) (dispatched bool, err error) {
	h.mu.RLock()
	ac, ok := h.conns[j.AgentID]
	h.mu.RUnlock()
	if !ok {
		return false, nil
	}
	disp, err := h.hydrateDispatch(ctx, j)
	if err != nil {
		return false, err
	}
	if err := ac.send(ctx, protocol.MsgJobDispatch, disp); err != nil {
		return false, err
	}
	return true, nil
}

// ReconcileAgentDeployments checks if an online endpoint has any pending desired-state application deployments
// (with attempts < max_attempts) and dispatches the next attempt sequentially.
func (h *Hub) ReconcileAgentDeployments(ctx context.Context, agentID string) (*db.Job, error) {
	if !h.IsConnected(agentID) {
		return nil, nil
	}

	h.reconcileMu.Lock()
	defer h.reconcileMu.Unlock()

	if !h.IsConnected(agentID) {
		return nil, nil
	}

	dep, err := h.store.NextEligibleDeploymentForAgent(ctx, agentID)
	if err != nil || dep == nil {
		return nil, err
	}

	ag, err := h.store.GetAgent(ctx, agentID)
	if err != nil {
		return nil, err
	}
	pkg, err := h.store.GetPackage(ctx, dep.PackageID)
	if err != nil {
		return nil, err
	}

	args, resolvedParams, err := catalog.ResolveArgs(pkg.SilentArgs, pkg.Parameters, dep.Params, catalog.DeviceContext{
		ID:        ag.ID,
		OrgID:     ag.OrgID,
		OrgName:   ag.OrgName,
		Hostname:  ag.Hostname,
		OS:        ag.OS,
		Arch:      ag.Arch,
		Groups:    ag.GroupSlugsCSV(),
		OrgGroups: ag.OrgGroupSlugsCSV(),
	})
	if err != nil {
		return nil, err
	}

	attemptNum := dep.Attempts + 1
	jobID := uuid.NewString()
	isPinned := pkg.VersionMode == "pinned"
	ap := protocol.AppDeployJobPayload{
		PackageID:        pkg.ID,
		Name:             pkg.Name,
		Version:          pkg.Version,
		VersionPinned:    isPinned,
		InstallerType:    pkg.InstallerType,
		SHA256:           pkg.SHA256,
		SizeBytes:        pkg.SizeBytes,
		Filename:         pkg.Filename,
		SilentArgs:       args,
		WingetID:         pkg.WingetID,
		SuccessExitCodes: pkg.SuccessExitCodes,
		ForceInstall:     dep.ForceInstall,
		DetectionRule:    pkg.DetectionRule,
		TimeoutSeconds:   pkg.TimeoutSeconds,
	}
	disp := protocol.JobDispatch{
		JobID:     jobID,
		Kind:      protocol.JobKindAppDeploy,
		IssuedAt:  time.Now().UTC(),
		AppDeploy: &ap,
	}
	rawPayload, _ := json.Marshal(disp)

	modeSuffix := ""
	if isPinned {
		modeSuffix = " [pinned]"
	}
	summary := fmt.Sprintf("Deploy: %s %s%s (attempt %d/%d)", pkg.Name, pkg.Version, modeSuffix, attemptNum, dep.MaxAttempts)
	if len(resolvedParams) > 0 {
		summary = fmt.Sprintf("Deploy: %s %s%s [%d params] (attempt %d/%d)", pkg.Name, pkg.Version, modeSuffix, len(resolvedParams), attemptNum, dep.MaxAttempts)
	}

	j := db.Job{
		ID:              jobID,
		OrgID:           ag.OrgID,
		AgentID:         ag.ID,
		DeploymentID:    dep.ID,
		Kind:            string(protocol.JobKindAppDeploy),
		Summary:         summary,
		Payload:         rawPayload,
		FailureLogS3Key: fmt.Sprintf("failure-logs/%s/msi_install.log", jobID),
	}

	started, err := h.store.StartDeploymentAttemptTx(ctx, dep.ID, dep.Attempts, &j)
	if err != nil || !started {
		return nil, err
	}

	dispatched, sendErr := h.DispatchJob(ctx, &j)
	if sendErr != nil || !dispatched {
		_ = h.store.RevertUnstartedAttempt(ctx, dep.ID, j.ID)
		return nil, sendErr
	}

	h.logger.Info("dispatched stateful deployment attempt",
		"deployment_id", dep.ID,
		"job_id", j.ID,
		"agent_id", ag.ID,
		"package", pkg.Name,
		"version", pkg.Version,
		"version_mode", pkg.VersionMode,
		"attempt", fmt.Sprintf("%d/%d", attemptNum, dep.MaxAttempts),
	)
	return &j, nil
}

// ReconcileAgentWinUpdates checks if an online Windows endpoint has any pending stateful Windows Update deployments
// and dispatches the next attempt sequentially.
func (h *Hub) ReconcileAgentWinUpdates(ctx context.Context, agentID string) (*db.Job, error) {
	if !h.IsConnected(agentID) {
		return nil, nil
	}

	h.reconcileMu.Lock()
	defer h.reconcileMu.Unlock()

	if !h.IsConnected(agentID) {
		return nil, nil
	}

	wuDep, err := h.store.NextEligibleWinUpdateDeploymentForAgent(ctx, agentID)
	if err != nil || wuDep == nil {
		return nil, err
	}

	ag, err := h.store.GetAgent(ctx, agentID)
	if err != nil {
		return nil, err
	}

	attemptNum := wuDep.Attempts + 1
	jobID := uuid.NewString()
	spec := wuDep.Spec
	spec.Action = "install"
	if spec.TimeoutSeconds <= 0 {
		spec.TimeoutSeconds = 2700
	}

	disp := protocol.JobDispatch{
		JobID:     jobID,
		Kind:      protocol.JobKindWinUpdate,
		IssuedAt:  time.Now().UTC(),
		WinUpdate: &spec,
	}
	rawPayload, _ := json.Marshal(disp)

	j := db.Job{
		ID:             jobID,
		OrgID:          ag.OrgID,
		AgentID:        ag.ID,
		WUDeploymentID: wuDep.ID,
		Kind:           string(protocol.JobKindWinUpdate),
		Summary:        fmt.Sprintf("Windows Update: %s (attempt %d/%d)", wuDep.Label, attemptNum, wuDep.MaxAttempts),
		Payload:        rawPayload,
	}

	started, err := h.store.StartWinUpdateAttemptTx(ctx, wuDep.ID, wuDep.Attempts, &j)
	if err != nil || !started {
		return nil, err
	}

	dispatched, sendErr := h.DispatchJob(ctx, &j)
	if sendErr != nil || !dispatched {
		_ = h.store.RevertUnstartedWinUpdateAttempt(ctx, wuDep.ID, j.ID)
		return nil, sendErr
	}

	h.logger.Info("dispatched stateful Windows Update deployment attempt",
		"wu_deployment_id", wuDep.ID,
		"job_id", j.ID,
		"agent_id", ag.ID,
		"label", wuDep.Label,
		"attempt", fmt.Sprintf("%d/%d", attemptNum, wuDep.MaxAttempts),
	)
	return &j, nil
}

// ReconcileAgentRegistryDeployments checks if an online Windows endpoint has any pending stateful ADMX/Registry deployments
// and dispatches the next attempt sequentially.
func (h *Hub) ReconcileAgentRegistryDeployments(ctx context.Context, agentID string) (*db.Job, error) {
	if !h.IsConnected(agentID) {
		return nil, nil
	}

	h.reconcileMu.Lock()
	defer h.reconcileMu.Unlock()

	if !h.IsConnected(agentID) {
		return nil, nil
	}

	regDep, err := h.store.NextEligibleRegistryDeploymentForAgent(ctx, agentID)
	if err != nil || regDep == nil {
		return nil, err
	}

	ag, err := h.store.GetAgent(ctx, agentID)
	if err != nil {
		return nil, err
	}

	attemptNum := regDep.Attempts + 1
	jobID := uuid.NewString()
	rp := protocol.RegistryJobPayload{
		PolicyName:     regDep.Label,
		Operations:     regDep.Operations,
		TimeoutSeconds: 120,
	}
	disp := protocol.JobDispatch{
		JobID:    jobID,
		Kind:     protocol.JobKindRegistry,
		IssuedAt: time.Now().UTC(),
		Registry: &rp,
	}
	rawPayload, _ := json.Marshal(disp)

	j := db.Job{
		ID:              jobID,
		OrgID:           ag.OrgID,
		AgentID:         ag.ID,
		RegDeploymentID: regDep.ID,
		Kind:            string(protocol.JobKindRegistry),
		Summary:         fmt.Sprintf("Registry/ADMX: %s [%d ops] (attempt %d/%d)", regDep.Label, len(regDep.Operations), attemptNum, regDep.MaxAttempts),
		Payload:         rawPayload,
	}

	started, err := h.store.StartRegistryAttemptTx(ctx, regDep.ID, regDep.Attempts, &j)
	if err != nil || !started {
		return nil, err
	}

	dispatched, sendErr := h.DispatchJob(ctx, &j)
	if sendErr != nil || !dispatched {
		_ = h.store.RevertUnstartedRegistryAttempt(ctx, regDep.ID, j.ID)
		return nil, sendErr
	}

	h.logger.Info("dispatched stateful Registry/ADMX deployment attempt",
		"reg_deployment_id", regDep.ID,
		"job_id", j.ID,
		"agent_id", ag.ID,
		"label", regDep.Label,
		"attempt", fmt.Sprintf("%d/%d", attemptNum, regDep.MaxAttempts),
	)
	return &j, nil
}

// CancelJob sends a cancel signal to kill an in-flight job's Windows Job Object / process group.
func (h *Hub) CancelJob(ctx context.Context, agentID, jobID string) error {
	h.mu.RLock()
	ac, ok := h.conns[agentID]
	h.mu.RUnlock()
	if !ok {
		return fmt.Errorf("agent %s is offline", agentID)
	}
	return ac.send(ctx, protocol.MsgJobCancel, protocol.JobCancelPayload{JobID: jobID})
}

func (h *Hub) flushQueuedJobs(ctx context.Context, agentID string) {
	jobs, err := h.store.ListQueuedJobsForAgent(ctx, agentID)
	if err != nil {
		h.logger.Error("list queued jobs failed", "agent_id", agentID, "err", err)
		return
	}
	for i := range jobs {
		if _, err := h.DispatchJob(ctx, &jobs[i]); err != nil {
			h.logger.Warn("flush queued job failed", "job_id", jobs[i].ID, "err", err)
			return
		}
	}
}

// hydrateDispatch attaches fresh presigned SeaweedFS S3 URLs at dispatch time so offline-queued jobs never get expired URLs.
func (h *Hub) hydrateDispatch(ctx context.Context, j *db.Job) (*protocol.JobDispatch, error) {
	var disp protocol.JobDispatch
	if err := json.Unmarshal(j.Payload, &disp); err != nil {
		return nil, err
	}
	disp.JobID = j.ID
	if disp.Kind == protocol.JobKindAppDeploy && disp.AppDeploy != nil {
		pkg, err := h.store.GetPackage(ctx, disp.AppDeploy.PackageID)
		if err != nil {
			return nil, fmt.Errorf("lookup package %s: %w", disp.AppDeploy.PackageID, err)
		}
		if pkg.S3Key != "" {
			getURL, err := h.s3.PresignGet(ctx, pkg.S3Key, presignTTL)
			if err != nil {
				return nil, err
			}
			disp.AppDeploy.DownloadURL = getURL
		}
		if j.FailureLogS3Key != "" {
			putURL, err := h.s3.PresignPut(ctx, j.FailureLogS3Key, presignTTL)
			if err == nil {
				disp.AppDeploy.FailureLogPutURL = putURL
			}
		}
	}
	return &disp, nil
}

func (h *Hub) handleMessage(ctx context.Context, ac *agentConn, env protocol.Envelope) {
	_ = h.vk.MarkOnline(ctx, ac.agentID, presenceTTL)

	switch env.Type {
	case protocol.MsgAgentHello:
		var hp protocol.HelloPayload
		if json.Unmarshal(env.Payload, &hp) == nil {
			_ = h.store.UpdateAgentHello(ctx, ac.agentID, hp)
			if ok, reason := agentbin.IsAgentVersionAllowed(hp.AgentVersion); !ok {
				h.logger.Warn("disconnecting agent with newer unsupported version",
					"agent_id", ac.agentID, "hostname", hp.Hostname, "agent_version", hp.AgentVersion, "server_version", agentbin.Version)
				_ = ac.ws.Close(websocket.StatusPolicyViolation, reason)
				return
			}
			_ = h.store.ConfirmAgentVersionOnHello(ctx, ac.agentID, hp.AgentVersion)
			h.logger.Info("agent hello", "agent_id", ac.agentID, "hostname", hp.Hostname, "version", hp.AgentVersion, "os", hp.OSVersion, "active_user", hp.ActiveUser)
		}

	case protocol.MsgAgentHeartbeat:
		var hb protocol.HeartbeatPayload
		if json.Unmarshal(env.Payload, &hb) == nil {
			_ = h.store.TouchAgentHeartbeat(ctx, ac.agentID, hb)
		}

	case protocol.MsgAgentWinUpdateReport:
		var rep protocol.WinUpdateReportPayload
		if json.Unmarshal(env.Payload, &rep) == nil {
			if err := h.store.UpsertAgentUpdateReport(ctx, ac.agentID, rep); err != nil {
				h.logger.Warn("failed to persist windows update report", "agent_id", ac.agentID, "err", err)
			} else {
				h.logger.Info("persisted Windows Update compliance report",
					"agent_id", ac.agentID,
					"pending", rep.PendingCount,
					"security", rep.SecurityCount,
					"critical", rep.CriticalCount,
					"reboot_pending", rep.RebootPending,
				)
			}
		}

	case protocol.MsgAgentTelemetry:
		var sample protocol.TelemetryPayload
		if json.Unmarshal(env.Payload, &sample) == nil {
			if sample.CollectedAt.IsZero() {
				sample.CollectedAt = time.Now().UTC()
			}
			_ = h.vk.SaveTelemetry(ctx, ac.agentID, sample)
			go h.EvaluateTelemetryMonitors(context.Background(), ac.agentID, sample)
		}

	case protocol.MsgBackstageResp:
		h.handleBackstageResponse(env.Payload)

	case protocol.MsgTermOutput:
		h.handleTermOutput(env.Payload)

	case protocol.MsgTermClosed:
		h.handleTermClosed(env.Payload)

	case protocol.MsgAgentInventoryReport:
		var rep protocol.InventoryReportPayload
		if json.Unmarshal(env.Payload, &rep) == nil {
			if err := h.store.UpsertAgentInventory(ctx, ac.agentID, rep); err != nil {
				h.logger.Warn("failed to persist asset inventory report", "agent_id", ac.agentID, "err", err)
			} else {
				h.logger.Info("persisted endpoint asset inventory",
					"agent_id", ac.agentID,
					"model", rep.Hardware.Model,
					"disks", len(rep.Disks),
					"software", len(rep.Software),
					"services", len(rep.Services),
				)
				go h.EvaluateInventoryMonitors(context.Background(), ac.agentID, rep)
			}
		}

	case protocol.MsgJobAck:
		var ack protocol.JobAckPayload
		if json.Unmarshal(env.Payload, &ack) == nil {
			_ = h.store.MarkJobRunning(ctx, ack.JobID)
		}

	case protocol.MsgJobOutput:
		var ch protocol.JobOutputChunk
		if json.Unmarshal(env.Payload, &ch) == nil {
			h.appendBuffer(ch)
			if !h.isSecretJob(ch.JobID) {
				_ = h.vk.PublishJobChunk(ctx, ch)
			}
		}

	case protocol.MsgJobResult:
		var res protocol.JobResultPayload
		if json.Unmarshal(env.Payload, &res) == nil {
			stdout, stderr := h.popBuffer(res.JobID)
			stdout = h.interceptADBitLockerSecret(ctx, res.JobID, stdout)
			failKey := ""
			j, _ := h.store.GetJob(ctx, res.JobID)
			if j != nil && res.FailureLogStored {
				failKey = j.FailureLogS3Key
			}
			_ = h.store.CompleteJob(ctx, res, stdout, stderr, failKey)
			updatedDep, depErr := h.store.RecordDeploymentAttemptResult(ctx, res.JobID, res)
			updatedWU, wuErr := h.store.RecordWinUpdateAttemptResult(ctx, res.JobID, res)
			updatedReg, regErr := h.store.RecordRegistryAttemptResult(ctx, res.JobID, res)
			_ = h.store.RecordAlertRemediationJobResult(ctx, res.JobID, res.Status == "succeeded")
			_ = h.store.RecordAgentUpdateJobOutcome(ctx, res.JobID, res.Status == "succeeded", res.AlreadyInstalled, res.ErrorMessage)
			h.handleJITADJobOutcome(ctx, res.JobID, res.Status == "succeeded", stdout, stderr, res.ErrorMessage)
			h.handleLocalUsersJobOutcome(ctx, res.JobID, res.Status == "succeeded", stdout, stderr, res.ErrorMessage)
			h.handleADMgmtJobOutcome(ctx, res.JobID, res.Status == "succeeded", stdout, stderr, res.ErrorMessage)
			_ = h.vk.PublishJobDone(ctx, res.JobID)

			h.logger.Info("job completed",
				"job_id", res.JobID,
				"agent_id", ac.agentID,
				"status", res.Status,
				"exit_code", res.ExitCode,
				"already_installed", res.AlreadyInstalled,
				"reboot_required", res.RebootRequired,
				"duration_ms", res.DurationMs,
			)

			if depErr == nil && updatedDep != nil {
				h.logger.Info("stateful deployment updated",
					"deployment_id", updatedDep.ID,
					"agent_id", updatedDep.AgentID,
					"package", updatedDep.PackageName,
					"status", updatedDep.Status,
					"installed_version", updatedDep.InstalledVersion,
					"attempts", fmt.Sprintf("%d/%d", updatedDep.Attempts, updatedDep.MaxAttempts),
				)
				h.store.WriteAudit(ctx, updatedDep.OrgID, "system", "deployment."+updatedDep.Status, "deployment", updatedDep.ID, map[string]any{
					"agent_id":          updatedDep.AgentID,
					"package_id":        updatedDep.PackageID,
					"package_name":      updatedDep.PackageName,
					"installed_version": updatedDep.InstalledVersion,
					"target_version":    updatedDep.TargetVersion,
					"status":            updatedDep.Status,
					"attempts":          updatedDep.Attempts,
					"max_attempts":      updatedDep.MaxAttempts,
					"last_error":        updatedDep.LastError,
				})
				go func(aid string) {
					_, _ = h.ReconcileAgentDeployments(context.Background(), aid)
				}(ac.agentID)
			}

			if wuErr == nil && updatedWU != nil {
				h.logger.Info("stateful Windows Update deployment updated",
					"wu_deployment_id", updatedWU.ID,
					"agent_id", updatedWU.AgentID,
					"label", updatedWU.Label,
					"status", updatedWU.Status,
					"attempts", fmt.Sprintf("%d/%d", updatedWU.Attempts, updatedWU.MaxAttempts),
					"installed_count", updatedWU.InstalledCount,
				)
				h.store.WriteAudit(ctx, updatedWU.OrgID, "system", "winupdate."+updatedWU.Status, "winupdate_deployment", updatedWU.ID, map[string]any{
					"agent_id":        updatedWU.AgentID,
					"label":           updatedWU.Label,
					"status":          updatedWU.Status,
					"attempts":        updatedWU.Attempts,
					"max_attempts":    updatedWU.MaxAttempts,
					"installed_count": updatedWU.InstalledCount,
					"reboot_required": updatedWU.RebootRequired,
					"last_error":      updatedWU.LastError,
				})
				go func(aid string) {
					_, _ = h.ReconcileAgentWinUpdates(context.Background(), aid)
				}(ac.agentID)
			}

			if regErr == nil && updatedReg != nil {
				h.logger.Info("stateful Registry/ADMX deployment updated",
					"reg_deployment_id", updatedReg.ID,
					"agent_id", updatedReg.AgentID,
					"label", updatedReg.Label,
					"status", updatedReg.Status,
					"attempts", fmt.Sprintf("%d/%d", updatedReg.Attempts, updatedReg.MaxAttempts),
					"applied_count", updatedReg.AppliedCount,
				)
				h.store.WriteAudit(ctx, updatedReg.OrgID, "system", "registry."+updatedReg.Status, "registry_deployment", updatedReg.ID, map[string]any{
					"agent_id":      updatedReg.AgentID,
					"label":         updatedReg.Label,
					"status":        updatedReg.Status,
					"attempts":      updatedReg.Attempts,
					"max_attempts":  updatedReg.MaxAttempts,
					"applied_count": updatedReg.AppliedCount,
					"last_error":    updatedReg.LastError,
				})
				go func(aid string) {
					_, _ = h.ReconcileAgentRegistryDeployments(context.Background(), aid)
				}(ac.agentID)
			}
		}
	}
}

func (h *Hub) appendBuffer(ch protocol.JobOutputChunk) {
	h.mu.Lock()
	defer h.mu.Unlock()
	buf, ok := h.buffers[ch.JobID]
	if !ok {
		buf = &jobBuffers{}
		h.buffers[ch.JobID] = buf
	}
	if ch.Stream == "stderr" {
		if buf.stderr.Len() < maxStoredLogBytes {
			buf.stderr.WriteString(ch.Data)
		}
	} else {
		if buf.stdout.Len() < maxStoredLogBytes {
			buf.stdout.WriteString(ch.Data)
		}
	}
}

func (h *Hub) popBuffer(jobID string) (string, string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	buf, ok := h.buffers[jobID]
	if !ok {
		return "", ""
	}
	delete(h.buffers, jobID)
	return buf.stdout.String(), buf.stderr.String()
}
