package client

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/ivan/rmm/internal/agent/backstage"
	"github.com/ivan/rmm/internal/agent/config"
	"github.com/ivan/rmm/internal/agent/executor"
	"github.com/ivan/rmm/internal/agent/installer"
	"github.com/ivan/rmm/internal/agent/inventory"
	"github.com/ivan/rmm/internal/agent/rustdesk"
	"github.com/ivan/rmm/internal/agent/sysinfo"
	"github.com/ivan/rmm/internal/agent/terminal"
	"github.com/ivan/rmm/internal/agent/updater"
	"github.com/ivan/rmm/internal/agent/winreg"
	"github.com/ivan/rmm/internal/agent/winupdate"
	"github.com/ivan/rmm/pkg/pki"
	"github.com/ivan/rmm/pkg/protocol"
)

// Enroll performs one-time bootstrap enrollment: fetches CA (if not pre-pinned), generates a local
// ECDSA P-256 keypair + CSR, exchanges the bootstrap token for a signed mTLS certificate, and saves state.
func Enroll(ctx context.Context, serverURL, token, caPath string, paths config.Paths) (*config.State, error) {
	serverURL = strings.TrimRight(strings.TrimSpace(serverURL), "/")
	if !strings.HasPrefix(serverURL, "https://") {
		serverURL = "https://" + serverURL
	}

	var caPEM []byte
	var err error
	if caPath != "" {
		caPEM, err = os.ReadFile(caPath)
		if err != nil {
			return nil, fmt.Errorf("read CA file: %w", err)
		}
	} else {
		// Bootstrap fetch CA certificate from enrollment gateway.
		bootClient := &http.Client{
			Timeout: 15 * time.Second,
			Transport: &http.Transport{
				TLSClientConfig: &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS13},
			},
		}
		resp, err := bootClient.Get(serverURL + "/api/v1/ca.pem")
		if err != nil {
			return nil, fmt.Errorf("fetch server CA from %s: %w", serverURL, err)
		}
		caPEM, err = io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if err != nil || resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("fetch server CA returned HTTP %d", resp.StatusCode)
		}
	}

	caPool := x509.NewCertPool()
	if !caPool.AppendCertsFromPEM(caPEM) {
		return nil, errors.New("invalid server CA PEM")
	}

	hello := sysinfo.CollectHello()
	keyPEM, csrPEM, err := pki.GenerateAgentKeyAndCSR(hello.Hostname)
	if err != nil {
		return nil, fmt.Errorf("generate agent keypair/CSR: %w", err)
	}

	reqBody, _ := json.Marshal(protocol.EnrollRequest{
		Token:      strings.TrimSpace(token),
		CSRPEM:     string(csrPEM),
		Hostname:   hello.Hostname,
		OS:         hello.OS,
		Arch:       hello.Arch,
		OSVersion:  hello.OSVersion,
		AgentVer:   hello.AgentVersion,
		RustDeskID: hello.RustDeskID,
	})

	tlsClient := &http.Client{
		Timeout: 20 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{
				RootCAs:    caPool,
				MinVersion: tls.VersionTLS13,
			},
		},
	}

	resp, err := tlsClient.Post(serverURL+"/api/v1/enroll", "application/json", bytes.NewReader(reqBody))
	if err != nil {
		return nil, fmt.Errorf("enroll POST failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	respBytes, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("enrollment rejected (HTTP %d): %s", resp.StatusCode, string(respBytes))
	}

	var er protocol.EnrollResponse
	if err := json.Unmarshal(respBytes, &er); err != nil {
		return nil, fmt.Errorf("decode enroll response: %w", err)
	}

	st := &config.State{
		AgentID:              er.AgentID,
		OrgID:                er.OrgID,
		ServerURL:            serverURL,
		AgentWSURL:           er.AgentWSURL,
		ScriptSignPubKeyHex:  er.ScriptSignPubKeyHex,
		RustDeskHost:         er.RustDeskHost,
		RustDeskRelay:        er.RustDeskRelay,
		RustDeskKey:          er.RustDeskKey,
		RustDeskConfig:       er.RustDeskConfig,
		RustDeskInstallerURL: er.RustDeskInstallerURL,
	}
	if err := config.SaveState(paths, st, []byte(er.ClientCertPEM), keyPEM, []byte(er.CACertPEM)); err != nil {
		return nil, fmt.Errorf("save enrolled credentials: %w", err)
	}
	return st, nil
}

type Agent struct {
	paths     config.Paths
	state     *config.State
	tlsCfg    *tls.Config
	runner    *executor.Runner
	sampler   *inventory.Sampler
	logger    *slog.Logger
	startedAt time.Time

	cancelMu sync.Mutex
	inFlight map[string]context.CancelFunc

	wuaMu        sync.Mutex
	lastWUAScan  time.Time
	lastWUAState sync.Mutex

	invMu        sync.Mutex
	lastInvScan  time.Time
	lastInvState sync.Mutex

	regMu sync.Mutex

	rdEnsureOnce sync.Once
}

func NewAgent(paths config.Paths, logger *slog.Logger) (*Agent, error) {
	st, err := config.LoadState(paths)
	if err != nil {
		return nil, fmt.Errorf("load enrolled state (%s): %w (run 'enroll' first)", paths.StateFile, err)
	}
	clientCert, err := tls.LoadX509KeyPair(paths.CertFile, paths.KeyFile)
	if err != nil {
		return nil, fmt.Errorf("load mTLS keypair: %w", err)
	}
	caPEM, err := os.ReadFile(paths.CAFile)
	if err != nil {
		return nil, fmt.Errorf("read CA cert: %w", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caPEM) {
		return nil, errors.New("parse CA cert failed")
	}

	tlsCfg := &tls.Config{
		MinVersion:   tls.VersionTLS13,
		Certificates: []tls.Certificate{clientCert},
		RootCAs:      pool,
	}

	return &Agent{
		paths:     paths,
		state:     st,
		tlsCfg:    tlsCfg,
		runner:    executor.NewRunner(st.ScriptSignPubKeyHex),
		sampler:   inventory.NewSampler(),
		logger:    logger,
		startedAt: time.Now(),
		inFlight:  make(map[string]context.CancelFunc),
	}, nil
}

// Run maintains the persistent mTLS WebSocket connection with automatic exponential backoff reconnect.
func (a *Agent) Run(ctx context.Context) error {
	backoff := time.Second
	for {
		if ctx.Err() != nil {
			return nil
		}
		connStart := time.Now()
		err := a.connectAndServe(ctx)
		if ctx.Err() != nil {
			return nil
		}
		if time.Since(connStart) > 30*time.Second {
			backoff = time.Second
		}
		a.logger.Warn("mTLS session disconnected; reconnecting", "err", err, "retry_in", backoff)
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(backoff):
		}
		if backoff < 15*time.Second {
			backoff *= 2
			if backoff > 15*time.Second {
				backoff = 15 * time.Second
			}
		}
	}
}

func (a *Agent) connectAndServe(ctx context.Context) error {
	httpClient := &http.Client{
		Transport: &http.Transport{
			TLSClientConfig: a.tlsCfg,
		},
	}
	dialCtx, cancelDial := context.WithTimeout(ctx, 15*time.Second)
	ws, _, err := websocket.Dial(dialCtx, a.state.AgentWSURL, &websocket.DialOptions{
		HTTPClient: httpClient,
	})
	cancelDial()
	if err != nil {
		return err
	}
	ws.SetReadLimit(16 * 1024 * 1024)
	defer func() { _ = ws.Close(websocket.StatusNormalClosure, "shutdown") }()

	var writeMu sync.Mutex
	sendMsg := func(msgType string, payload any) error {
		env, err := protocol.NewEnvelope(msgType, payload)
		if err != nil {
			return err
		}
		b, err := json.Marshal(env)
		if err != nil {
			return err
		}
		writeMu.Lock()
		defer writeMu.Unlock()
		wctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		return ws.Write(wctx, websocket.MessageText, b)
	}

	// Send initial Hello inventory frame
	if err := sendMsg(protocol.MsgAgentHello, sysinfo.CollectHello()); err != nil {
		return err
	}
	_ = updater.RecordHealthy(a.paths.Dir, config.AgentVersion)
	go func() { _ = updater.EnsureWatchdog("", a.paths.Dir) }()
	a.logger.Info("connected to RMM control plane over mTLS", "agent_id", a.state.AgentID, "url", a.state.AgentWSURL)

	// Ensure bundled RustDesk is installed and configured (handles post-MSI startup cleanly
	// after Windows Installer releases its _MSIExecute mutex).
	a.rdEnsureOnce.Do(func() {
		if a.state.RustDeskDisabled || (a.state.RustDeskInstallerURL == "" && a.state.RustDeskConfig == "") {
			return
		}
		go func() {
			rdCtx, cancel := context.WithTimeout(ctx, 6*time.Minute)
			defer cancel()
			res, err := rustdesk.EnsureInstalledAndConfigured(rdCtx, a.state, a.paths, func(format string, args ...any) {
				a.logger.Info(fmt.Sprintf("[rustdesk] "+format, args...))
			})
			if err != nil {
				a.logger.Warn("background bundled RustDesk setup failed", "err", err)
				return
			}
			if res != nil && res.PeerID != "" {
				a.logger.Info("bundled RustDesk ready", "exe", res.ExePath, "service", res.ServiceName, "sidecar", res.Sidecar, "peer_id", res.PeerID)
				uptime := uint64(time.Since(a.startedAt).Seconds())
				_ = sendMsg(protocol.MsgAgentHeartbeat, sysinfo.CollectHeartbeat(uptime))
			}
		}()
	})

	sessCtx, cancelSess := context.WithCancel(ctx)
	defer cancelSess()

	termMgr := terminal.NewManager(
		func(sessionID string, data []byte) {
			_ = sendMsg(protocol.MsgTermOutput, protocol.TermOutputPayload{
				SessionID:  sessionID,
				DataBase64: base64.StdEncoding.EncodeToString(data),
			})
		},
		func(sessionID string, exitCode int, errMsg string) {
			_ = sendMsg(protocol.MsgTermClosed, protocol.TermClosedPayload{
				SessionID: sessionID,
				ExitCode:  exitCode,
				Error:     errMsg,
			})
		},
	)
	defer termMgr.CloseAll()

	// Heartbeat loop
	go func() {
		ticker := time.NewTicker(25 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-sessCtx.Done():
				return
			case <-ticker.C:
				uptime := uint64(time.Since(a.startedAt).Seconds())
				if err := sendMsg(protocol.MsgAgentHeartbeat, sysinfo.CollectHeartbeat(uptime)); err == nil {
					_ = updater.RecordHealthy(a.paths.Dir, config.AgentVersion)
				}
			}
		}
	}()

	// Periodic resource telemetry & critical Event Log loop (initial tick after 4s, then every 30s).
	go a.periodicTelemetryLoop(sessCtx, sendMsg)

	// Periodic full hardware/software/security asset inventory loop (initial scan after 8s if stale, then every 6h).
	go a.periodicInventoryLoop(sessCtx, sendMsg)

	// Periodic Windows Update compliance monitor (runs shortly after startup if stale, then every 6h).
	if winupdate.IsSupported() {
		go a.periodicWinUpdateLoop(sessCtx, sendMsg)
	}

	for {
		_, raw, err := ws.Read(sessCtx)
		if err != nil {
			return err
		}
		var env protocol.Envelope
		if json.Unmarshal(raw, &env) != nil {
			continue
		}
		switch env.Type {
		case protocol.MsgJobDispatch:
			var disp protocol.JobDispatch
			if json.Unmarshal(env.Payload, &disp) == nil {
				go a.executeJob(ctx, disp, sendMsg)
			}
		case protocol.MsgJobCancel:
			var cp protocol.JobCancelPayload
			if json.Unmarshal(env.Payload, &cp) == nil {
				a.cancelJob(cp.JobID)
			}
		case protocol.MsgBackstageReq:
			var req protocol.BackstageRequest
			if json.Unmarshal(env.Payload, &req) == nil {
				go func(r protocol.BackstageRequest) {
					reqCtx, cancel := context.WithTimeout(sessCtx, 30*time.Second)
					defer cancel()
					resp := backstage.HandleRequest(reqCtx, r)
					_ = sendMsg(protocol.MsgBackstageResp, resp)
				}(req)
			}
		case protocol.MsgTermOpen:
			var req protocol.TermOpenPayload
			if json.Unmarshal(env.Payload, &req) == nil {
				go func(r protocol.TermOpenPayload) {
					if err := termMgr.Open(sessCtx, r.SessionID, r.Shell, r.Cols, r.Rows); err != nil {
						_ = sendMsg(protocol.MsgTermClosed, protocol.TermClosedPayload{
							SessionID: r.SessionID,
							ExitCode:  -1,
							Error:     err.Error(),
						})
					}
				}(req)
			}
		case protocol.MsgTermInput:
			var req protocol.TermInputPayload
			if json.Unmarshal(env.Payload, &req) == nil {
				_ = termMgr.WriteBase64(req.SessionID, req.DataBase64)
			}
		case protocol.MsgTermResize:
			var req protocol.TermResizePayload
			if json.Unmarshal(env.Payload, &req) == nil {
				_ = termMgr.Resize(req.SessionID, req.Cols, req.Rows)
			}
		case protocol.MsgTermClose:
			var req protocol.TermClosePayload
			if json.Unmarshal(env.Payload, &req) == nil {
				termMgr.Close(req.SessionID)
			}
		}
	}
}

func (a *Agent) periodicTelemetryLoop(sessCtx context.Context, sendMsg func(string, any) error) {
	pushTick := func() {
		sample, err := a.sampler.CollectTelemetry(sessCtx)
		if err != nil || sample == nil {
			return
		}
		_ = sendMsg(protocol.MsgAgentTelemetry, sample)
	}

	select {
	case <-sessCtx.Done():
		return
	case <-time.After(4 * time.Second):
		pushTick()
	}

	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-sessCtx.Done():
			return
		case <-ticker.C:
			pushTick()
		}
	}
}

func (a *Agent) periodicInventoryLoop(sessCtx context.Context, sendMsg func(string, any) error) {
	runScan := func() {
		a.lastInvState.Lock()
		recent := !a.lastInvScan.IsZero() && time.Since(a.lastInvScan) < 4*time.Hour
		a.lastInvState.Unlock()
		if recent {
			return
		}
		if !a.invMu.TryLock() {
			return
		}
		defer a.invMu.Unlock()

		rep, err := inventory.BackgroundInventory(sessCtx)
		if err != nil {
			if sessCtx.Err() == nil {
				a.logger.Warn("periodic asset inventory scan failed", "err", err)
			}
			return
		}
		a.lastInvState.Lock()
		a.lastInvScan = time.Now()
		a.lastInvState.Unlock()
		_ = sendMsg(protocol.MsgAgentInventoryReport, rep)
		a.logger.Info("reported periodic asset inventory",
			"model", rep.Hardware.Model,
			"disks", len(rep.Disks),
			"software", len(rep.Software),
			"services", len(rep.Services),
		)
	}

	select {
	case <-sessCtx.Done():
		return
	case <-time.After(8 * time.Second):
		runScan()
	}

	ticker := time.NewTicker(6 * time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-sessCtx.Done():
			return
		case <-ticker.C:
			runScan()
		}
	}
}

func (a *Agent) periodicWinUpdateLoop(sessCtx context.Context, sendMsg func(string, any) error) {
	runCheck := func() {
		a.lastWUAState.Lock()
		recent := !a.lastWUAScan.IsZero() && time.Since(a.lastWUAScan) < 4*time.Hour
		a.lastWUAState.Unlock()
		if recent {
			return
		}
		if !a.wuaMu.TryLock() {
			return
		}
		defer a.wuaMu.Unlock()

		rep, err := winupdate.BackgroundScan(sessCtx)
		if err != nil {
			if sessCtx.Err() == nil {
				a.logger.Warn("periodic Windows Update scan failed", "err", err)
			}
			return
		}
		a.lastWUAState.Lock()
		a.lastWUAScan = time.Now()
		a.lastWUAState.Unlock()
		_ = sendMsg(protocol.MsgAgentWinUpdateReport, rep)
		a.logger.Info("reported periodic Windows Update compliance",
			"pending", rep.PendingCount, "security", rep.SecurityCount, "reboot_pending", rep.RebootPending)
	}

	select {
	case <-sessCtx.Done():
		return
	case <-time.After(12 * time.Second):
		runCheck()
	}

	ticker := time.NewTicker(6 * time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-sessCtx.Done():
			return
		case <-ticker.C:
			runCheck()
		}
	}
}

func (a *Agent) executeJob(
	parentCtx context.Context,
	disp protocol.JobDispatch,
	sendMsg func(string, any) error,
) {
	if disp.ExpiresAt != nil && time.Now().After(*disp.ExpiresAt) {
		_ = sendMsg(protocol.MsgJobResult, protocol.JobResultPayload{
			JobID:        disp.JobID,
			Status:       "failed",
			ExitCode:     -1,
			ErrorMessage: "job TTL expired prior to execution",
		})
		return
	}

	jobCtx, cancel := context.WithCancel(parentCtx)
	a.cancelMu.Lock()
	a.inFlight[disp.JobID] = cancel
	a.cancelMu.Unlock()
	defer func() {
		cancel()
		a.cancelMu.Lock()
		delete(a.inFlight, disp.JobID)
		a.cancelMu.Unlock()
	}()

	_ = sendMsg(protocol.MsgJobAck, protocol.JobAckPayload{JobID: disp.JobID})
	start := time.Now()
	var seq atomic.Uint64

	onChunk := func(stream, data string) {
		_ = sendMsg(protocol.MsgJobOutput, protocol.JobOutputChunk{
			JobID:  disp.JobID,
			Stream: stream,
			Data:   data,
			Seq:    seq.Add(1),
		})
	}

	res := protocol.JobResultPayload{
		JobID: disp.JobID,
	}

	switch disp.Kind {
	case protocol.JobKindScript:
		a.logger.Info("executing signed script job", "job_id", disp.JobID, "shell", disp.Script.Shell, "run_as", disp.Script.RunAs)
		code, timedOut, err := a.runner.ExecuteScript(jobCtx, disp.Script, onChunk)
		res.ExitCode = code
		res.DurationMs = time.Since(start).Milliseconds()
		if timedOut {
			res.Status = "timed_out"
			res.ErrorMessage = err.Error()
		} else if err != nil {
			res.Status = "failed"
			res.ErrorMessage = err.Error()
		} else if code != 0 {
			res.Status = "failed"
			res.ErrorMessage = fmt.Sprintf("script exited with code %d", code)
		} else {
			res.Status = "succeeded"
		}

	case protocol.JobKindAppDeploy:
		a.logger.Info("executing app deployment job", "job_id", disp.JobID, "pkg", disp.AppDeploy.Name, "type", disp.AppDeploy.InstallerType)
		outcome, err := installer.Deploy(jobCtx, disp.AppDeploy, onChunk)
		res.DurationMs = time.Since(start).Milliseconds()
		if outcome != nil {
			res.ExitCode = outcome.ExitCode
			res.RebootRequired = outcome.RebootRequired
			res.AlreadyInstalled = outcome.AlreadyInstalled
			res.FailureLogStored = outcome.FailureLogStored
		}
		if outcome != nil && outcome.TimedOut {
			res.Status = "timed_out"
			if err != nil {
				res.ErrorMessage = err.Error()
			}
		} else if err != nil {
			res.Status = "failed"
			res.ErrorMessage = err.Error()
		} else {
			res.Status = "succeeded"
		}

	case protocol.JobKindWinUpdate:
		action := ""
		if disp.WinUpdate != nil {
			action = disp.WinUpdate.Action
		}
		a.logger.Info("executing Windows Update job", "job_id", disp.JobID, "action", action)
		a.wuaMu.Lock()
		outcome, err := winupdate.Execute(jobCtx, disp.JobID, disp.WinUpdate, onChunk)
		a.wuaMu.Unlock()

		res.DurationMs = time.Since(start).Milliseconds()
		if outcome != nil {
			res.ExitCode = outcome.ExitCode
			res.RebootRequired = outcome.RebootRequired
			res.AlreadyInstalled = outcome.AlreadyUpToDate
			res.InstalledCount = outcome.InstalledCount
			res.FailedCount = outcome.FailedCount
			if outcome.Report != nil {
				a.lastWUAState.Lock()
				a.lastWUAScan = time.Now()
				a.lastWUAState.Unlock()
				_ = sendMsg(protocol.MsgAgentWinUpdateReport, outcome.Report)
			}
		}
		if outcome != nil && outcome.TimedOut {
			res.Status = "timed_out"
			if err != nil {
				res.ErrorMessage = err.Error()
			}
		} else if err != nil {
			res.Status = "failed"
			res.ErrorMessage = err.Error()
		} else {
			res.Status = "succeeded"
		}

	case protocol.JobKindRegistry:
		policyName := ""
		if disp.Registry != nil {
			policyName = disp.Registry.PolicyName
		}
		a.logger.Info("executing Windows Registry / ADMX policy job", "job_id", disp.JobID, "policy", policyName)
		a.regMu.Lock()
		outcome, err := winreg.Execute(jobCtx, disp.Registry, onChunk)
		a.regMu.Unlock()

		res.DurationMs = time.Since(start).Milliseconds()
		if outcome != nil {
			res.ExitCode = outcome.ExitCode
			res.InstalledCount = outcome.AppliedCount
			res.FailedCount = outcome.FailedCount
		}
		if err != nil {
			res.Status = "failed"
			res.ErrorMessage = err.Error()
		} else {
			res.Status = "succeeded"
		}

	case protocol.JobKindInventory:
		a.logger.Info("executing asset inventory scan job", "job_id", disp.JobID)
		a.invMu.Lock()
		outcome, err := inventory.ExecuteScanJob(jobCtx, disp.JobID, disp.Inventory, onChunk)
		a.invMu.Unlock()

		res.DurationMs = time.Since(start).Milliseconds()
		if outcome != nil {
			res.ExitCode = outcome.ExitCode
			if outcome.Report != nil {
				a.lastInvState.Lock()
				a.lastInvScan = time.Now()
				a.lastInvState.Unlock()
				_ = sendMsg(protocol.MsgAgentInventoryReport, outcome.Report)
			}
		}
		if outcome != nil && outcome.TimedOut {
			res.Status = "timed_out"
			if err != nil {
				res.ErrorMessage = err.Error()
			}
		} else if err != nil {
			res.Status = "failed"
			res.ErrorMessage = err.Error()
		} else {
			res.Status = "succeeded"
		}

	case protocol.JobKindAgentUpdate:
		a.logger.Info("executing signed A/B agent self-update job", "job_id", disp.JobID)
		already, err := updater.StageAndTriggerUpdate(jobCtx, a.state.ScriptSignPubKeyHex, a.paths.Dir, disp.AgentUpdate, func(line string) {
			onChunk("stdout", line+"\n")
		})
		res.DurationMs = time.Since(start).Milliseconds()
		res.AlreadyInstalled = already
		if err != nil {
			res.Status = "failed"
			res.ExitCode = 1
			res.ErrorMessage = err.Error()
		} else {
			res.Status = "succeeded"
			res.ExitCode = 0
		}

	default:
		res.Status = "failed"
		res.ExitCode = -1
		res.ErrorMessage = fmt.Sprintf("unknown job kind %q", disp.Kind)
	}

	_ = sendMsg(protocol.MsgJobResult, res)
}

func (a *Agent) cancelJob(jobID string) {
	a.cancelMu.Lock()
	cancel, ok := a.inFlight[jobID]
	a.cancelMu.Unlock()
	if ok {
		a.logger.Info("cancelling in-flight job", "job_id", jobID)
		cancel()
	}
}
