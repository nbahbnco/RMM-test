package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/ivan/rmm/internal/server/agentbin"
	"github.com/ivan/rmm/internal/server/auth"
	"github.com/ivan/rmm/internal/server/catalog"
	"github.com/ivan/rmm/internal/server/db"
	"github.com/ivan/rmm/internal/server/hub"
	"github.com/ivan/rmm/internal/server/rustdesk"
	"github.com/ivan/rmm/internal/server/storage"
	"github.com/ivan/rmm/internal/server/valkey"
	"github.com/ivan/rmm/pkg/pki"
	"github.com/ivan/rmm/pkg/protocol"
)

type Server struct {
	store      *db.Store
	vk         *valkey.Client
	s3         *storage.Store
	hub        *hub.Hub
	pki        *pki.Bundle
	oidc       *auth.OIDCClient
	defaultOrg string
	agentWSURL string
	rustdesk   *rustdesk.Manager
	rdScrub    *rustdesk.ScrubScheduler
	logger     *slog.Logger
}

// SetRustDesk attaches the self-hosted RustDesk relay & bundled installer manager.
func (s *Server) SetRustDesk(m *rustdesk.Manager) {
	s.rustdesk = m
}

// StopBackgroundTimers cancels any pending in-process timers (e.g. RustDesk OTP auto-scrub)
// during graceful server shutdown.
func (s *Server) StopBackgroundTimers() {
	if s.rdScrub != nil {
		s.rdScrub.StopAll()
	}
}

func New(
	store *db.Store,
	vk *valkey.Client,
	s3 *storage.Store,
	h *hub.Hub,
	pkiBundle *pki.Bundle,
	defaultOrgID string,
	agentWSURL string,
	logger *slog.Logger,
) *Server {
	return &Server{
		store:      store,
		vk:         vk,
		s3:         s3,
		hub:        h,
		pki:        pkiBundle,
		oidc:       auth.NewOIDCClient(nil),
		defaultOrg: defaultOrgID,
		agentWSURL: agentWSURL,
		rdScrub:    rustdesk.NewScrubScheduler(),
		logger:     logger,
	}
}

// AgentMux returns the router mounted on the mTLS listener (:8443).
func (s *Server) AgentMux() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/ca.pem", s.handleGetCA)
	mux.HandleFunc("GET /api/v1/agent-binary/{os}/{arch}", s.handleDownloadBuiltinAgentBinary)
	mux.HandleFunc("GET /api/v1/agent-installer/windows/amd64", s.handleDownloadAgentMSI)
	mux.HandleFunc("GET /api/v1/rustdesk/installer/windows/amd64", s.handleDownloadRustDeskInstaller)
	mux.HandleFunc("POST /api/v1/enroll", s.handleEnroll)
	mux.HandleFunc("GET /agent/ws", s.hub.ServeAgentWS)
	return mux
}

// AdminMux returns the router mounted on the Technician API / Console listener (:8090).
func (s *Server) AdminMux() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.serveWebIndex)
	mux.HandleFunc("GET /favicon.svg", s.serveWebAsset)
	mux.HandleFunc("GET /assets/", s.serveWebAsset)
	// Self-hosted webfonts (mono font picker) live under webdist/fonts.
	mux.HandleFunc("GET /fonts/", s.serveWebAsset)
	mux.HandleFunc("GET /api/v1/health", s.handleHealth)
	mux.HandleFunc("GET /api/v1/ca.pem", s.handleGetCA)
	mux.HandleFunc("GET /api/v1/ui/prefs", s.handleGetUIPrefs)
	mux.HandleFunc("POST /api/v1/ui/prefs", s.handleUpdateUIPrefs)
	mux.HandleFunc("GET /api/v1/ui/branding", s.handleGetUIBranding)
	mux.HandleFunc("POST /api/v1/ui/branding", s.handleUpdateUIBranding)
	mux.HandleFunc("GET /api/v1/ui/branding/icon", s.handleGetUIBrandingIcon)
	mux.HandleFunc("POST /api/v1/ui/branding/icon", s.handleUploadUIBrandingIcon)
	mux.HandleFunc("DELETE /api/v1/ui/branding/icon", s.handleDeleteUIBrandingIcon)
	mux.HandleFunc("GET /api/v1/ui/branding/favicon", s.handleGetUIBrandingFavicon)
	mux.HandleFunc("POST /api/v1/ui/branding/favicon", s.handleUploadUIBrandingFavicon)
	mux.HandleFunc("DELETE /api/v1/ui/branding/favicon", s.handleDeleteUIBrandingFavicon)

	mux.HandleFunc("GET /api/v1/organizations", s.handleListOrganizations)
	mux.HandleFunc("POST /api/v1/organizations", s.handleCreateOrganization)
	mux.HandleFunc("GET /api/v1/organizations/{id}", s.handleGetOrganization)
	mux.HandleFunc("PUT /api/v1/organizations/{id}", s.handleUpdateOrganization)
	mux.HandleFunc("DELETE /api/v1/organizations/{id}", s.handleDeleteOrganization)
	mux.HandleFunc("GET /api/v1/organizations/{id}/groups", s.handleListOrganizationGroups)

	mux.HandleFunc("GET /api/v1/groups", s.handleListComputerGroups)
	mux.HandleFunc("POST /api/v1/groups", s.handleCreateComputerGroup)
	mux.HandleFunc("PUT /api/v1/groups/{id}", s.handleUpdateComputerGroup)
	mux.HandleFunc("DELETE /api/v1/groups/{id}", s.handleDeleteComputerGroup)

	mux.HandleFunc("GET /api/v1/org-groups", s.handleListOrgGroups)
	mux.HandleFunc("POST /api/v1/org-groups", s.handleCreateOrgGroup)
	mux.HandleFunc("PUT /api/v1/org-groups/{id}", s.handleUpdateOrgGroup)
	mux.HandleFunc("DELETE /api/v1/org-groups/{id}", s.handleDeleteOrgGroup)

	mux.HandleFunc("GET /api/v1/tokens", s.handleListTokens)
	mux.HandleFunc("POST /api/v1/tokens", s.handleCreateToken)
	mux.HandleFunc("DELETE /api/v1/tokens/{id}", s.handleRevokeToken)

	mux.HandleFunc("GET /api/v1/agents", s.handleListAgents)
	mux.HandleFunc("GET /api/v1/agents/{id}", s.handleGetAgent)
	mux.HandleFunc("PATCH /api/v1/agents/{id}", s.handleUpdateAgentClassification)
	mux.HandleFunc("GET /api/v1/agents/{id}/windows-updates", s.handleAgentWindowsUpdates)
	mux.HandleFunc("GET /api/v1/agents/{id}/inventory", s.handleAgentInventory)
	mux.HandleFunc("POST /api/v1/agents/{id}/rustdesk-jit", s.handleRustDeskJIT)
	mux.HandleFunc("POST /api/v1/agents/{id}/rustdesk-jit/scrub", s.handleRustDeskJITScrub)
	mux.HandleFunc("GET /api/v1/agents/{id}/terminal/ws", s.handleAgentTerminalWS)
	mux.HandleFunc("GET /api/v1/agents/{id}/backstage/processes", s.handleBackstageProcesses)
	mux.HandleFunc("POST /api/v1/agents/{id}/backstage/processes/{pid}/kill", s.handleBackstageKillProcess)
	mux.HandleFunc("GET /api/v1/agents/{id}/backstage/services", s.handleBackstageServices)
	mux.HandleFunc("POST /api/v1/agents/{id}/backstage/services/{name}/{action}", s.handleBackstageServiceAction)
	mux.HandleFunc("GET /api/v1/agents/{id}/backstage/files", s.handleBackstageFilesList)
	mux.HandleFunc("GET /api/v1/agents/{id}/backstage/files/download", s.handleBackstageFileDownload)
	mux.HandleFunc("POST /api/v1/agents/{id}/backstage/files/upload", s.handleBackstageFileUpload)
	mux.HandleFunc("POST /api/v1/agents/{id}/backstage/files/mkdir", s.handleBackstageFileMkdir)
	mux.HandleFunc("DELETE /api/v1/agents/{id}/backstage/files", s.handleBackstageFileDelete)
	mux.HandleFunc("GET /api/v1/agents/{id}/backstage/registry", s.handleBackstageRegistryList)
	mux.HandleFunc("POST /api/v1/agents/{id}/backstage/registry", s.handleBackstageRegistryOp)

	mux.HandleFunc("GET /api/v1/agent-releases/builtin", s.handleGetBuiltinAgentReleases)
	mux.HandleFunc("GET /api/v1/agent-binary/{os}/{arch}", s.handleDownloadBuiltinAgentBinary)
	mux.HandleFunc("GET /api/v1/agent-installer/windows/amd64", s.handleDownloadAgentMSI)
	mux.HandleFunc("GET /api/v1/rustdesk/config", s.handleGetRustDeskConfig)
	mux.HandleFunc("GET /api/v1/rustdesk/installer/windows/amd64", s.handleDownloadRustDeskInstaller)

	// RustDesk client API subset: Tier 1 (audit + instant disconnect OTP scrub) & Tier 2 (read-only RBAC address book)
	mux.HandleFunc("POST /api/audit/conn", s.handleRustDeskAuditConn)
	mux.HandleFunc("POST /api/audit/file", s.handleRustDeskAuditFile)
	mux.HandleFunc("GET /api/login-options", s.handleRustDeskLoginOptions)
	mux.HandleFunc("POST /api/login", s.handleRustDeskLogin)
	mux.HandleFunc("POST /api/logout", s.handleRustDeskLogout)
	mux.HandleFunc("POST /api/oidc/auth", s.handleRustDeskOIDCAuth)
	mux.HandleFunc("GET /api/oidc/auth-query", s.handleRustDeskOIDCAuthQuery)
	mux.HandleFunc("GET /api/currentUser", s.handleRustDeskCurrentUser)
	mux.HandleFunc("POST /api/currentUser", s.handleRustDeskCurrentUser)
	mux.HandleFunc("GET /api/ab", s.handleRustDeskABLegacyGet)
	mux.HandleFunc("POST /api/ab", s.handleRustDeskABReadOnly)
	mux.HandleFunc("POST /api/ab/get", s.handleRustDeskABLegacyGet)
	mux.HandleFunc("GET /api/ab/personal", s.handleRustDeskABPersonal)
	mux.HandleFunc("POST /api/ab/settings", s.handleRustDeskABSettings)
	mux.HandleFunc("GET /api/ab/shared/profiles", s.handleRustDeskABSharedProfiles)
	mux.HandleFunc("POST /api/ab/shared/profiles", s.handleRustDeskABSharedProfiles)
	mux.HandleFunc("GET /api/ab/peers", s.handleRustDeskABPeers)
	mux.HandleFunc("GET /api/ab/tags", s.handleRustDeskABTags)
	mux.HandleFunc("POST /api/ab/tags/{guid}", s.handleRustDeskABTags)
	mux.HandleFunc("POST /api/ab/peer/add/{guid}", s.handleRustDeskABReadOnly)
	mux.HandleFunc("PUT /api/ab/peer/update/{guid}", s.handleRustDeskABReadOnly)
	mux.HandleFunc("DELETE /api/ab/peer/{guid}", s.handleRustDeskABReadOnly)
	mux.HandleFunc("POST /api/ab/tag/add/{guid}", s.handleRustDeskABReadOnly)
	mux.HandleFunc("PUT /api/ab/tag/rename/{guid}", s.handleRustDeskABReadOnly)
	mux.HandleFunc("DELETE /api/ab/tag/{guid}", s.handleRustDeskABReadOnly)
	mux.HandleFunc("GET /api/v1/agent-updates/deployments", s.handleListAgentUpdateDeployments)
	mux.HandleFunc("POST /api/v1/agent-updates/deploy", s.handleDeployAgentUpdate)
	mux.HandleFunc("POST /api/v1/agent-updates/deployments/{id}/retry", s.handleRetryAgentUpdateDeployment)
	mux.HandleFunc("DELETE /api/v1/agent-updates/deployments/{id}", s.handleDeleteAgentUpdateDeployment)

	mux.HandleFunc("GET /api/v1/scripts", s.handleListScripts)
	mux.HandleFunc("POST /api/v1/scripts", s.handleCreateScript)

	mux.HandleFunc("GET /api/v1/templates", s.handleListTemplates)
	mux.HandleFunc("POST /api/v1/templates", s.handleSaveTemplate)
	mux.HandleFunc("POST /api/v1/templates/preview", s.handlePreviewTemplate)
	mux.HandleFunc("GET /api/v1/templates/{slug}", s.handleGetTemplate)
	mux.HandleFunc("PUT /api/v1/templates/{slug}", s.handleUpdateTemplate)
	mux.HandleFunc("DELETE /api/v1/templates/{slug}", s.handleDeleteTemplate)
	mux.HandleFunc("GET /api/v1/templates/{slug}/upstream", s.handleCheckTemplateUpstream)
	mux.HandleFunc("POST /api/v1/templates/{slug}/instantiate", s.handleInstantiateTemplate)

	mux.HandleFunc("GET /api/v1/packages", s.handleListPackages)
	mux.HandleFunc("POST /api/v1/packages", s.handleCreatePackage)
	mux.HandleFunc("POST /api/v1/packages/check-updates", s.handleCheckAllPackageUpdates)
	mux.HandleFunc("GET /api/v1/packages/{id}/upstream", s.handleCheckPackageUpstream)
	mux.HandleFunc("POST /api/v1/packages/{id}/upgrade", s.handleUpgradePackage)
	mux.HandleFunc("PATCH /api/v1/packages/{id}/params", s.handleUpdatePackageParams)

	mux.HandleFunc("GET /api/v1/deployments", s.handleListDeployments)
	mux.HandleFunc("POST /api/v1/deployments", s.handleAssignDeployment)
	mux.HandleFunc("GET /api/v1/deployments/{id}", s.handleGetDeployment)
	mux.HandleFunc("POST /api/v1/deployments/{id}/retry", s.handleRetryDeployment)
	mux.HandleFunc("DELETE /api/v1/deployments/{id}", s.handleDeleteDeployment)

	mux.HandleFunc("GET /api/v1/windows-updates/overview", s.handleWindowsUpdatesOverview)
	mux.HandleFunc("POST /api/v1/windows-updates/scan", s.handleScanWindowsUpdates)
	mux.HandleFunc("GET /api/v1/windows-updates/deployments", s.handleListWinUpdateDeployments)
	mux.HandleFunc("POST /api/v1/windows-updates/deploy", s.handleDeployWindowsUpdates)
	mux.HandleFunc("POST /api/v1/windows-updates/deployments/{id}/retry", s.handleRetryWinUpdateDeployment)
	mux.HandleFunc("DELETE /api/v1/windows-updates/deployments/{id}", s.handleDeleteWinUpdateDeployment)

	mux.HandleFunc("GET /api/v1/admx/presets", s.handleListADMXPresets)
	mux.HandleFunc("GET /api/v1/baselines/catalog", s.handleGetBaselineCatalog)
	mux.HandleFunc("POST /api/v1/baselines/compile", s.handleCompileBaseline)
	mux.HandleFunc("GET /api/v1/admx/templates", s.handleListADMXTemplates)
	mux.HandleFunc("POST /api/v1/admx/templates", s.handleSaveADMXTemplate)
	mux.HandleFunc("GET /api/v1/admx/templates/{slug}", s.handleGetADMXTemplate)
	mux.HandleFunc("DELETE /api/v1/admx/templates/{slug}", s.handleDeleteADMXTemplate)

	mux.HandleFunc("POST /api/v1/registry/preview", s.handlePreviewRegistry)
	mux.HandleFunc("POST /api/v1/registry/import-reg", s.handleImportRegFile)
	mux.HandleFunc("GET /api/v1/registry/policies", s.handleListRegistryPolicies)
	mux.HandleFunc("POST /api/v1/registry/policies", s.handleSaveRegistryPolicy)
	mux.HandleFunc("GET /api/v1/registry/policies/{id}", s.handleGetRegistryPolicy)
	mux.HandleFunc("DELETE /api/v1/registry/policies/{id}", s.handleDeleteRegistryPolicy)
	mux.HandleFunc("GET /api/v1/registry/deployments", s.handleListRegistryDeployments)
	mux.HandleFunc("POST /api/v1/registry/deploy", s.handleDeployRegistry)
	mux.HandleFunc("POST /api/v1/registry/deployments/{id}/retry", s.handleRetryRegistryDeployment)
	mux.HandleFunc("DELETE /api/v1/registry/deployments/{id}", s.handleDeleteRegistryDeployment)

	mux.HandleFunc("GET /api/v1/inventory/overview", s.handleInventoryOverview)
	mux.HandleFunc("POST /api/v1/inventory/scan", s.handleScanInventory)

	mux.HandleFunc("GET /api/v1/monitors/rules", s.handleListMonitorRules)
	mux.HandleFunc("POST /api/v1/monitors/rules", s.handleCreateMonitorRule)
	mux.HandleFunc("PUT /api/v1/monitors/rules/{id}", s.handleUpdateMonitorRule)
	mux.HandleFunc("DELETE /api/v1/monitors/rules/{id}", s.handleDeleteMonitorRule)

	mux.HandleFunc("GET /api/v1/monitors/alerts", s.handleListMonitorAlerts)
	mux.HandleFunc("POST /api/v1/monitors/alerts/{id}/acknowledge", s.handleAcknowledgeAlert)
	mux.HandleFunc("POST /api/v1/monitors/alerts/{id}/resolve", s.handleResolveAlert)
	mux.HandleFunc("POST /api/v1/monitors/alerts/{id}/remediate", s.handleRemediateAlert)

	mux.HandleFunc("GET /api/v1/jobs", s.handleListJobs)
	mux.HandleFunc("GET /api/v1/jobs/{id}", s.handleGetJob)
	mux.HandleFunc("GET /api/v1/jobs/{id}/stream", s.handleStreamJob)
	mux.HandleFunc("GET /api/v1/jobs/{id}/failure-log", s.handleGetFailureLog)
	mux.HandleFunc("POST /api/v1/jobs/{id}/cancel", s.handleCancelJob)
	mux.HandleFunc("POST /api/v1/jobs/script", s.handleDispatchScript)
	mux.HandleFunc("POST /api/v1/jobs/deploy", s.handleDispatchDeploy)

	// Phase 5: OIDC / SSO, Local Break-Glass Auth, RBAC, Two-Person Approvals & Audit Logs
	mux.HandleFunc("GET /api/v1/auth/status", s.handleAuthStatus)
	mux.HandleFunc("POST /api/v1/auth/login", s.handleLocalLogin)
	mux.HandleFunc("POST /api/v1/auth/logout", s.handleLogout)
	mux.HandleFunc("GET /api/v1/auth/oidc/{id}/login", s.handleOIDCLogin)
	mux.HandleFunc("GET /api/v1/auth/oidc/callback", s.handleOIDCCallback)
	mux.HandleFunc("GET /api/v1/auth/providers", s.handleListOIDCProviders)
	mux.HandleFunc("POST /api/v1/auth/providers", s.handleCreateOIDCProvider)
	mux.HandleFunc("PUT /api/v1/auth/providers/{id}", s.handleUpdateOIDCProvider)
	mux.HandleFunc("DELETE /api/v1/auth/providers/{id}", s.handleDeleteOIDCProvider)
	mux.HandleFunc("POST /api/v1/auth/providers/test-discovery", s.handleTestOIDCDiscovery)
	mux.HandleFunc("GET /api/v1/auth/users", s.handleListUsers)
	mux.HandleFunc("POST /api/v1/auth/users", s.handleCreateUser)
	mux.HandleFunc("PUT /api/v1/auth/users/{id}", s.handleUpdateUser)
	mux.HandleFunc("DELETE /api/v1/auth/users/{id}", s.handleDeleteUser)
	mux.HandleFunc("GET /api/v1/auth/settings", s.handleGetAuthSettings)
	mux.HandleFunc("PUT /api/v1/auth/settings", s.handleUpdateAuthSettings)
	mux.HandleFunc("GET /api/v1/approvals", s.handleListScriptApprovals)
	mux.HandleFunc("POST /api/v1/approvals/{id}/approve", s.handleApproveScriptRequest)
	mux.HandleFunc("POST /api/v1/approvals/{id}/reject", s.handleRejectScriptRequest)
	mux.HandleFunc("GET /api/v1/audit-logs", s.handleListAuditLogs)
	mux.HandleFunc("GET /api/v1/audit-logs/export", s.handleExportAuditLogs)

	// Phase 5B: Tenant Active Directory Integration & JIT AD User Provisioning (RDP/RPC)
	mux.HandleFunc("GET /api/v1/jit-ad/presets", s.handleListJITADPresets)
	mux.HandleFunc("GET /api/v1/jit-ad/configs", s.handleListTenantADConfigs)
	mux.HandleFunc("GET /api/v1/organizations/{id}/ad-config", s.handleGetTenantADConfig)
	mux.HandleFunc("PUT /api/v1/organizations/{id}/ad-config", s.handleUpdateTenantADConfig)
	mux.HandleFunc("POST /api/v1/organizations/{id}/ad-config/discover", s.handleDiscoverTenantAD)
	mux.HandleFunc("GET /api/v1/jit-ad/sessions", s.handleListJITADSessions)
	mux.HandleFunc("POST /api/v1/jit-ad/sessions", s.handleCreateJITADSession)
	mux.HandleFunc("POST /api/v1/jit-ad/sessions/{id}/approve", s.handleApproveJITADSession)
	mux.HandleFunc("POST /api/v1/jit-ad/sessions/{id}/reject", s.handleRejectJITADSession)
	mux.HandleFunc("POST /api/v1/jit-ad/sessions/{id}/reveal", s.handleRevealJITADPassword)
	mux.HandleFunc("POST /api/v1/jit-ad/sessions/{id}/burn", s.handleBurnJITADPassword)
	mux.HandleFunc("POST /api/v1/jit-ad/sessions/{id}/extend", s.handleExtendJITADSession)
	mux.HandleFunc("POST /api/v1/jit-ad/sessions/{id}/revoke", s.handleRevokeJITADSession)

	// Phase 5C: Local Endpoint User & LAPS Management (Separate from Active Directory)
	mux.HandleFunc("GET /api/v1/local-users/overview", s.handleLocalUsersOverview)
	mux.HandleFunc("GET /api/v1/agents/{id}/local-users", s.handleGetAgentLocalUsers)
	mux.HandleFunc("POST /api/v1/agents/{id}/local-users/scan", s.handleScanAgentLocalUsers)
	mux.HandleFunc("POST /api/v1/agents/{id}/local-users", s.handleCreateAgentLocalUser)
	mux.HandleFunc("POST /api/v1/agents/{id}/local-users/action", s.handleAgentLocalUserAction)
	mux.HandleFunc("GET /api/v1/local-laps/policies", s.handleListLocalLAPSPolicies)
	mux.HandleFunc("PUT /api/v1/organizations/{id}/local-laps-policy", s.handleUpdateLocalLAPSPolicy)
	mux.HandleFunc("GET /api/v1/agents/{id}/local-laps", s.handleGetAgentLocalLAPS)
	mux.HandleFunc("POST /api/v1/agents/{id}/local-laps/rotate", s.handleRotateAgentLocalLAPS)
	mux.HandleFunc("POST /api/v1/agents/{id}/local-laps/reveal", s.handleRevealAgentLocalLAPS)

	// Phase 6: BitLocker + AD management
	mux.HandleFunc("GET /api/v1/bitlocker/overview", s.handleBitLockerOverview)
	mux.HandleFunc("GET /api/v1/agents/{id}/bitlocker", s.handleGetAgentBitLocker)
	mux.HandleFunc("POST /api/v1/agents/{id}/bitlocker/scan", s.handleScanAgentBitLocker)
	mux.HandleFunc("POST /api/v1/agents/{id}/bitlocker/setup", s.handleSetupAgentBitLocker)
	mux.HandleFunc("POST /api/v1/agents/{id}/bitlocker/backup-ad", s.handleBackupAgentBitLockerToAD)
	mux.HandleFunc("POST /api/v1/agents/{id}/bitlocker/rotate", s.handleRotateAgentBitLockerKey)
	mux.HandleFunc("GET /api/v1/ad/directory", s.handleGetADDirectory)
	mux.HandleFunc("POST /api/v1/ad/directory/sync", s.handleSyncADDirectory)
	mux.HandleFunc("PUT /api/v1/ad/directory/privileged-baseline", s.handleSaveADPrivilegedBaseline)
	mux.HandleFunc("POST /api/v1/ad/users", s.handleCreateADUser)
	mux.HandleFunc("POST /api/v1/ad/users/action", s.handleADUserAction)
	mux.HandleFunc("POST /api/v1/ad/groups/member", s.handleADGroupMember)
	mux.HandleFunc("POST /api/v1/ad/computers/action", s.handleADComputerAction)
	mux.HandleFunc("POST /api/v1/ad/recycle-bin/restore", s.handleADRestoreObject)
	mux.HandleFunc("GET /api/v1/ad/gpo-backups", s.handleListADGPOBackups)
	mux.HandleFunc("POST /api/v1/ad/gpo-backups", s.handleCreateADGPOBackup)
	mux.HandleFunc("GET /api/v1/ad/gpo-backups/{id}/download", s.handleDownloadADGPOBackup)
	mux.HandleFunc("GET /api/v1/ad/bitlocker/escrow", s.handleListADBitLockerEscrow)
	mux.HandleFunc("POST /api/v1/ad/bitlocker/sync", s.handleSyncADBitLocker)
	mux.HandleFunc("POST /api/v1/ad/bitlocker/escrow/{id}/reveal", s.handleRevealADBitLockerKey)
	mux.HandleFunc("POST /api/v1/ad/bitlocker/reveal/{job_id}", s.handleADBitLockerRevealResult)

	return s.withAuthAndRBAC(mux)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":              "ok",
		"script_sign_pub_key": s.pki.ScriptPubKeyHex,
		"agent_ws_url":        s.agentWSURL,
	})
}

func (s *Server) handleGetCA(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/x-pem-file")
	_, _ = w.Write(s.pki.CACertPEM)
}

func (s *Server) handleEnroll(w http.ResponseWriter, r *http.Request) {
	var req protocol.EnrollRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	if req.Token == "" || req.CSRPEM == "" || req.Hostname == "" {
		writeErr(w, http.StatusBadRequest, "token, csr_pem, and hostname are required")
		return
	}
	if ok, reason := agentbin.IsAgentVersionAllowed(req.AgentVer); !ok {
		s.logger.Warn("rejected enrollment from newer unsupported agent version",
			"hostname", req.Hostname, "agent_version", req.AgentVer, "server_version", agentbin.Version)
		writeErr(w, http.StatusUpgradeRequired, reason)
		return
	}

	agentID := uuid.NewString()
	certPEM, fp, err := s.pki.SignAgentCSR([]byte(req.CSRPEM), agentID, s.defaultOrg)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	orgID, err := s.store.ConsumeEnrollmentTokenAndRegisterAgent(r.Context(), req.Token, agentID, req, fp)
	if err != nil {
		writeErr(w, http.StatusUnauthorized, err.Error())
		return
	}
	if orgID != s.defaultOrg {
		certPEM, _, err = s.pki.SignAgentCSR([]byte(req.CSRPEM), agentID, orgID)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
	}

	s.store.WriteAudit(r.Context(), orgID, "agent:"+req.Hostname, "agent.enroll", "agent", agentID, map[string]any{
		"hostname": req.Hostname,
		"os":       req.OS,
		"arch":     req.Arch,
	})
	s.logger.Info("enrolled new endpoint", "agent_id", agentID, "org_id", orgID, "hostname", req.Hostname, "os", req.OSVersion)

	resp := protocol.EnrollResponse{
		AgentID:             agentID,
		OrgID:               orgID,
		ClientCertPEM:       string(certPEM),
		CACertPEM:           string(s.pki.CACertPEM),
		ScriptSignPubKeyHex: s.pki.ScriptPubKeyHex,
		AgentWSURL:          s.agentWSURL,
	}
	if s.rustdesk != nil {
		rdCfg := s.rustdesk.Config()
		if rdCfg.Enabled {
			resp.RustDeskHost = rdCfg.Host
			resp.RustDeskRelay = rdCfg.Relay
			resp.RustDeskKey = rdCfg.Key
			resp.RustDeskConfig = rdCfg.ConfigString
		}
		if rdCfg.InstallerAvailable {
			resp.RustDeskInstallerURL = rdCfg.InstallerURL
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleListTokens(w http.ResponseWriter, r *http.Request) {
	toks, err := s.store.ListEnrollmentTokens(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if toks == nil {
		toks = []db.EnrollmentToken{}
	}
	writeJSON(w, http.StatusOK, toks)
}

func (s *Server) handleCreateToken(w http.ResponseWriter, r *http.Request) {
	var body struct {
		OrgID              string   `json:"org_id"`
		Label              string   `json:"label"`
		MaxUses            int      `json:"max_uses"`
		TTLMinutes         int      `json:"ttl_minutes"`
		DefaultGroupIDs    []string `json:"default_group_ids"`
		DefaultOrgGroupIDs []string `json:"default_org_group_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	orgID := strings.TrimSpace(body.OrgID)
	if orgID == "" {
		orgID = s.defaultOrg
	}
	if strings.TrimSpace(body.Label) == "" {
		body.Label = "Enrollment Token"
	}
	var exp *time.Time
	if body.TTLMinutes > 0 {
		t := time.Now().UTC().Add(time.Duration(body.TTLMinutes) * time.Minute)
		exp = &t
	}
	tok, err := s.store.CreateEnrollmentTokenWithGroups(
		r.Context(),
		orgID,
		strings.TrimSpace(body.Label),
		body.MaxUses,
		exp,
		body.DefaultGroupIDs,
		body.DefaultOrgGroupIDs,
	)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.WriteAudit(r.Context(), tok.OrgID, "admin", "token.create", "enrollment_token", tok.ID, map[string]any{
		"label":                 tok.Label,
		"org_name":              tok.OrgName,
		"default_group_ids":     tok.DefaultGroupIDs,
		"default_org_group_ids": tok.DefaultOrgGroupIDs,
	})
	writeJSON(w, http.StatusCreated, tok)
}

func (s *Server) handleListAgents(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	agents, err := s.store.ListAgentsFiltered(r.Context(), db.AgentFilter{
		OrgID:      q.Get("org_id"),
		GroupID:    q.Get("group_id"),
		OrgGroupID: q.Get("org_group_id"),
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	scoped := make([]db.Agent, 0, len(agents))
	for _, a := range agents {
		if reqCanAccessOrg(r, a.OrgID) {
			scoped = append(scoped, a)
		}
	}
	agents = scoped
	ids := make([]string, len(agents))
	for i := range agents {
		ids[i] = agents[i].ID
	}
	onlineMap, _ := s.vk.OnlineSet(r.Context(), ids)
	for i := range agents {
		agents[i].Online = onlineMap[agents[i].ID] || s.hub.IsConnected(agents[i].ID)
	}
	writeJSON(w, http.StatusOK, agents)
}

func (s *Server) handleGetAgent(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	a, err := s.store.GetAgent(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "agent not found")
		return
	}
	if !reqCanAccessOrg(r, a.OrgID) {
		writeErr(w, http.StatusForbidden, "organization access denied")
		return
	}
	onlineMap, _ := s.vk.OnlineSet(r.Context(), []string{a.ID})
	a.Online = onlineMap[a.ID] || s.hub.IsConnected(a.ID)
	writeJSON(w, http.StatusOK, a)
}

// Scripts (stored in PostgreSQL TEXT and signed with Ed25519)

func (s *Server) handleListScripts(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListScripts(r.Context(), r.URL.Query().Get("q"))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	scoped := make([]db.Script, 0, len(list))
	for _, sc := range list {
		if sc.OrgID == "" || reqCanAccessOrg(r, sc.OrgID) {
			scoped = append(scoped, sc)
		}
	}
	writeJSON(w, http.StatusOK, scoped)
}

func (s *Server) handleCreateScript(w http.ResponseWriter, r *http.Request) {
	var sc db.Script
	if err := json.NewDecoder(r.Body).Decode(&sc); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if sc.Name == "" || sc.Shell == "" || sc.Body == "" {
		writeErr(w, http.StatusBadRequest, "name, shell, and body are required")
		return
	}
	if sc.RunAs == "" {
		sc.RunAs = "system"
	}
	if sc.TimeoutSeconds <= 0 {
		sc.TimeoutSeconds = 300
	}
	sc.OrgID = s.defaultOrg
	sc.SignatureHex = pki.SignScript(s.pki.ScriptPrivKey, sc.Shell, sc.Body)

	if err := s.store.CreateScript(r.Context(), &sc); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.store.WriteAudit(r.Context(), sc.OrgID, "admin", "script.create", "script", sc.ID, map[string]any{
		"name":  sc.Name,
		"shell": sc.Shell,
	})
	writeJSON(w, http.StatusCreated, sc)
}

// YAML Deployment Templates (Built-In Read-Only + PostgreSQL Custom Templates with Inheritance)

func (s *Server) loadCustomTemplateSources(ctx context.Context) ([]catalog.CustomSource, error) {
	rows, err := s.store.ListCustomTemplates(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]catalog.CustomSource, len(rows))
	for i, row := range rows {
		out[i] = catalog.CustomSource{
			Slug:      row.Slug,
			YAML:      row.YAML,
			UpdatedAt: row.UpdatedAt,
		}
	}
	return out, nil
}

func (s *Server) handleListTemplates(w http.ResponseWriter, r *http.Request) {
	custom, err := s.loadCustomTemplateSources(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	all, err := catalog.ResolveAll(custom)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if kindFilter := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("kind"))); kindFilter != "" {
		filtered := make([]catalog.Template, 0, len(all))
		for _, t := range all {
			if t.Kind == kindFilter {
				filtered = append(filtered, t)
			}
		}
		writeJSON(w, http.StatusOK, filtered)
		return
	}
	writeJSON(w, http.StatusOK, all)
}

func (s *Server) handleGetTemplate(w http.ResponseWriter, r *http.Request) {
	custom, err := s.loadCustomTemplateSources(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	tmpl, ok := catalog.ResolveOne(r.PathValue("slug"), custom)
	if !ok {
		writeErr(w, http.StatusNotFound, "template not found")
		return
	}
	writeJSON(w, http.StatusOK, tmpl)
}

func (s *Server) handlePreviewTemplate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		YAML string `json:"yaml"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	custom, err := s.loadCustomTemplateSources(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	resolved, err := catalog.PreviewAndValidate(body.YAML, custom, false)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, resolved)
}

func (s *Server) handleSaveTemplate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		YAML string `json:"yaml"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	custom, err := s.loadCustomTemplateSources(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	resolved, err := catalog.PreviewAndValidate(body.YAML, custom, true)
	if err != nil {
		status := http.StatusBadRequest
		if strings.Contains(err.Error(), "read-only built-in") {
			status = http.StatusForbidden
		}
		writeErr(w, status, err.Error())
		return
	}
	saved, err := s.store.UpsertCustomTemplate(r.Context(), s.defaultOrg, resolved.Slug, resolved.YAML)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	resolved.UpdatedAt = &saved.UpdatedAt
	s.store.WriteAudit(r.Context(), s.defaultOrg, "admin", "template.save", "template", resolved.Slug, map[string]any{
		"name":    resolved.Name,
		"extends": resolved.Extends,
		"kind":    resolved.Kind,
	})
	writeJSON(w, http.StatusCreated, resolved)
}

func (s *Server) handleUpdateTemplate(w http.ResponseWriter, r *http.Request) {
	slug := strings.ToLower(strings.TrimSpace(r.PathValue("slug")))
	if catalog.IsBuiltinSlug(slug) {
		writeErr(w, http.StatusForbidden, fmt.Sprintf("built-in template %q is read-only; clone it under a new slug to customize", slug))
		return
	}
	var body struct {
		YAML string `json:"yaml"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	custom, err := s.loadCustomTemplateSources(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	resolved, err := catalog.PreviewAndValidate(body.YAML, custom, true)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if resolved.Slug != slug {
		writeErr(w, http.StatusBadRequest, fmt.Sprintf("YAML slug %q must match URL slug %q (or use POST /api/v1/templates to create a new template)", resolved.Slug, slug))
		return
	}
	saved, err := s.store.UpsertCustomTemplate(r.Context(), s.defaultOrg, resolved.Slug, resolved.YAML)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	resolved.UpdatedAt = &saved.UpdatedAt
	s.store.WriteAudit(r.Context(), s.defaultOrg, "admin", "template.update", "template", resolved.Slug, map[string]any{
		"name":    resolved.Name,
		"extends": resolved.Extends,
	})
	writeJSON(w, http.StatusOK, resolved)
}

func (s *Server) handleDeleteTemplate(w http.ResponseWriter, r *http.Request) {
	slug := strings.ToLower(strings.TrimSpace(r.PathValue("slug")))
	if catalog.IsBuiltinSlug(slug) {
		writeErr(w, http.StatusForbidden, fmt.Sprintf("built-in template %q is read-only and cannot be deleted", slug))
		return
	}
	custom, err := s.loadCustomTemplateSources(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	all, _ := catalog.ResolveAll(custom)
	for _, t := range all {
		if t.Slug != slug && t.Extends == slug {
			writeErr(w, http.StatusConflict, fmt.Sprintf("cannot delete template %q because template %q extends it", slug, t.Slug))
			return
		}
	}
	deleted, err := s.store.DeleteCustomTemplate(r.Context(), slug)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !deleted {
		writeErr(w, http.StatusNotFound, "custom template not found")
		return
	}
	s.store.WriteAudit(r.Context(), s.defaultOrg, "admin", "template.delete", "template", slug, nil)
	writeJSON(w, http.StatusOK, map[string]string{"deleted": slug})
}

func (s *Server) fetchRemoteArtifactToS3(ctx context.Context, rawURL, s3Key string) (*storage.UploadStats, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "RMM-ControlPlane/0.1 (+SeaweedFS-Catalog)")

	client := &http.Client{Timeout: 5 * time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("upstream returned HTTP %d", resp.StatusCode)
	}
	return s.s3.UploadArtifact(ctx, s3Key, resp.Header.Get("Content-Type"), resp.Body)
}

func (s *Server) handleUpdatePackageParams(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Defaults map[string]string `json:"defaults"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	pkg, err := s.store.UpdatePackageDefaults(r.Context(), id, body.Defaults)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	s.store.WriteAudit(r.Context(), pkg.OrgID, "admin", "package.update_params", "package", pkg.ID, map[string]any{
		"updated_keys": len(body.Defaults),
	})
	writeJSON(w, http.StatusOK, pkg)
}

func (s *Server) handleListPackages(w http.ResponseWriter, r *http.Request) {
	pkgs, err := s.store.ListPackages(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if pkgs == nil {
		pkgs = []db.Package{}
	}
	writeJSON(w, http.StatusOK, pkgs)
}

func (s *Server) handleCreatePackage(w http.ResponseWriter, r *http.Request) {
	ct := r.Header.Get("Content-Type")
	pkg := db.Package{
		ID:             uuid.NewString(),
		OrgID:          s.defaultOrg,
		VersionMode:    "latest",
		TimeoutSeconds: 900,
	}

	if strings.HasPrefix(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(64 << 20); err != nil {
			writeErr(w, http.StatusBadRequest, fmt.Sprintf("parse multipart: %v", err))
			return
		}
		pkg.Name = strings.TrimSpace(r.FormValue("name"))
		pkg.Version = strings.TrimSpace(r.FormValue("version"))
		pkg.VersionMode = strings.ToLower(strings.TrimSpace(r.FormValue("version_mode")))
		pkg.PinnedVersion = strings.TrimSpace(r.FormValue("pinned_version"))
		pkg.SourceURL = strings.TrimSpace(r.FormValue("source_url"))
		pkg.InstallerType = strings.ToLower(strings.TrimSpace(r.FormValue("installer_type")))
		pkg.TemplateSlug = strings.ToLower(strings.TrimSpace(r.FormValue("template_slug")))
		pkg.WingetID = strings.TrimSpace(r.FormValue("winget_id"))
		if rawTimeout := strings.TrimSpace(r.FormValue("timeout_seconds")); rawTimeout != "" {
			if n, err := strconv.Atoi(rawTimeout); err == nil && n > 0 {
				pkg.TimeoutSeconds = n
			}
		}

		if rawArgs := r.FormValue("silent_args"); rawArgs != "" {
			_ = json.Unmarshal([]byte(rawArgs), &pkg.SilentArgs)
		}
		if rawParams := r.FormValue("parameters"); rawParams != "" {
			_ = json.Unmarshal([]byte(rawParams), &pkg.Parameters)
		}
		if rawCodes := r.FormValue("success_exit_codes"); rawCodes != "" {
			_ = json.Unmarshal([]byte(rawCodes), &pkg.SuccessExitCodes)
		}
		if rawDet := r.FormValue("detection_rule"); rawDet != "" {
			var dr protocol.DetectionRule
			if err := json.Unmarshal([]byte(rawDet), &dr); err == nil {
				pkg.DetectionRule = &dr
			}
		}

		needsBinaryFile := pkg.InstallerType != "winget" && (pkg.InstallerType != "clickonce" || pkg.SourceURL == "")
		if needsBinaryFile {
			file, hdr, err := r.FormFile("file")
			if err != nil {
				writeErr(w, http.StatusBadRequest, "installer binary 'file' is required for non-winget packages")
				return
			}
			defer func() { _ = file.Close() }()
			pkg.Filename = filepath.Base(hdr.Filename)
			s3Key := fmt.Sprintf("packages/%s/%s", pkg.ID, pkg.Filename)
			stats, err := s.s3.UploadArtifact(r.Context(), s3Key, hdr.Header.Get("Content-Type"), file)
			if err != nil {
				writeErr(w, http.StatusBadGateway, err.Error())
				return
			}
			pkg.S3Key = stats.S3Key
			pkg.SHA256 = stats.SHA256
			pkg.SizeBytes = stats.SizeBytes
		}
	} else {
		if err := json.NewDecoder(r.Body).Decode(&pkg); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		pkg.ID = uuid.NewString()
		pkg.OrgID = s.defaultOrg
	}

	if pkg.Name == "" || pkg.InstallerType == "" {
		writeErr(w, http.StatusBadRequest, "name and installer_type are required")
		return
	}
	if pkg.VersionMode == "pinned" && pkg.PinnedVersion == "" {
		pkg.PinnedVersion = pkg.Version
	}
	if pkg.Version == "" {
		if pkg.PinnedVersion != "" {
			pkg.Version = pkg.PinnedVersion
		} else {
			pkg.Version = "latest"
		}
	}
	if pkg.TimeoutSeconds <= 0 {
		pkg.TimeoutSeconds = 900
	}

	if err := s.store.CreatePackage(r.Context(), &pkg); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.store.WriteAudit(r.Context(), pkg.OrgID, "admin", "package.create", "package", pkg.ID, map[string]any{
		"name":           pkg.Name,
		"version":        pkg.Version,
		"version_mode":   pkg.VersionMode,
		"installer_type": pkg.InstallerType,
		"sha256":         pkg.SHA256,
		"s3_key":         pkg.S3Key,
	})
	writeJSON(w, http.StatusCreated, pkg)
}

// Job Dispatching (Scripts & Stateful Parameterized App Deployments)

type dispatchScriptReq struct {
	AgentIDs        []string          `json:"agent_ids"`
	OrgIDs          []string          `json:"org_ids,omitempty"`
	GroupIDs        []string          `json:"group_ids,omitempty"`
	OrgGroupIDs     []string          `json:"org_group_ids,omitempty"`
	ScriptID        string            `json:"script_id,omitempty"`
	Name            string            `json:"name,omitempty"`
	Shell           string            `json:"shell,omitempty"`
	RunAs           string            `json:"run_as,omitempty"`
	Body            string            `json:"body,omitempty"`
	Args            []string          `json:"args,omitempty"`
	Env             map[string]string `json:"env,omitempty"`
	TimeoutSeconds  int               `json:"timeout_seconds,omitempty"`
	TTLMinutes      int               `json:"ttl_minutes,omitempty"`
	RequireApproval bool              `json:"require_approval,omitempty"`
}

func (s *Server) handleDispatchScript(w http.ResponseWriter, r *http.Request) {
	var req dispatchScriptReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	agents, statusCode, err := s.resolveTargetAgents(r.Context(), db.TargetSelector{
		AgentIDs:    req.AgentIDs,
		OrgIDs:      req.OrgIDs,
		GroupIDs:    req.GroupIDs,
		OrgGroupIDs: req.OrgGroupIDs,
	}, false)
	if err != nil {
		writeErr(w, statusCode, err.Error())
		return
	}

	var sp protocol.ScriptJobPayload
	if req.ScriptID != "" {
		sc, err := s.store.GetScript(r.Context(), req.ScriptID)
		if err != nil {
			writeErr(w, http.StatusNotFound, "script_id not found")
			return
		}
		sp = protocol.ScriptJobPayload{
			ScriptID:       sc.ID,
			Name:           sc.Name,
			Shell:          sc.Shell,
			RunAs:          sc.RunAs,
			Body:           sc.Body,
			Args:           req.Args,
			Env:            req.Env,
			TimeoutSeconds: sc.TimeoutSeconds,
			SignatureHex:   sc.SignatureHex,
		}
		if req.RunAs != "" {
			sp.RunAs = req.RunAs
		}
		if req.TimeoutSeconds > 0 {
			sp.TimeoutSeconds = req.TimeoutSeconds
		}
	} else {
		if req.Shell == "" || req.Body == "" {
			writeErr(w, http.StatusBadRequest, "either script_id or (shell + body) is required")
			return
		}
		runAs := req.RunAs
		if runAs == "" {
			runAs = "system"
		}
		timeout := req.TimeoutSeconds
		if timeout <= 0 {
			timeout = 300
		}
		name := req.Name
		if name == "" {
			name = "Ad-hoc " + req.Shell + " script"
		}
		sp = protocol.ScriptJobPayload{
			Name:           name,
			Shell:          req.Shell,
			RunAs:          runAs,
			Body:           req.Body,
			Args:           req.Args,
			Env:            req.Env,
			TimeoutSeconds: timeout,
			SignatureHex:   pki.SignScript(s.pki.ScriptPrivKey, req.Shell, req.Body),
		}
	}

	// Phase 5: Two-Person / Four-Eyes Script Approval Gate for multi-endpoint or global scripts
	authSettings, _ := s.store.GetAuthSettings(r.Context())
	isBulkSelector := len(req.OrgIDs) > 0 || len(req.GroupIDs) > 0 || len(req.OrgGroupIDs) > 0
	needsApproval := req.RequireApproval || (authSettings != nil && authSettings.RequireScriptApproval && (len(agents) >= authSettings.ScriptApprovalMinTargets || isBulkSelector))
	if needsApproval {
		sess := sessionFromCtx(r.Context())
		requesterID := ""
		if sess != nil {
			requesterID = sess.UserID
		}
		requesterActor := s.actorFromReq(r)
		sum := sha256.Sum256([]byte(sp.Body))
		targetIDs := make([]string, 0, len(agents))
		hostPreview := make([]string, 0, 4)
		for i, ag := range agents {
			targetIDs = append(targetIDs, ag.ID)
			if i < 3 {
				hostPreview = append(hostPreview, ag.Hostname)
			}
		}
		summary := fmt.Sprintf("%d endpoint(s): %s", len(agents), strings.Join(hostPreview, ", "))
		if len(agents) > 3 {
			summary += fmt.Sprintf(" +%d more", len(agents)-3)
		}
		orgID := s.defaultOrg
		if len(agents) > 0 && agents[0].OrgID != "" {
			orgID = agents[0].OrgID
		}
		appr, err := s.store.CreateScriptApproval(r.Context(), &db.ScriptApprovalRequest{
			OrgID:          orgID,
			RequesterID:    requesterID,
			RequesterActor: requesterActor,
			ScriptName:     sp.Name,
			Shell:          sp.Shell,
			RunAs:          sp.RunAs,
			ScriptBody:     sp.Body,
			ScriptSHA256:   hex.EncodeToString(sum[:]),
			Args:           sp.Args,
			Env:            sp.Env,
			TimeoutSeconds: sp.TimeoutSeconds,
			TTLMinutes:     req.TTLMinutes,
			TargetSelector: db.TargetSelector{
				AgentIDs:    req.AgentIDs,
				OrgIDs:      req.OrgIDs,
				GroupIDs:    req.GroupIDs,
				OrgGroupIDs: req.OrgGroupIDs,
			},
			TargetAgentIDs: targetIDs,
			TargetSummary:  summary,
		})
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.store.WriteAudit(r.Context(), orgID, requesterActor, "script_approval.requested", "script_approval", appr.ID, map[string]any{
			"script":       sp.Name,
			"target_count": len(agents),
			"sha256":       appr.ScriptSHA256,
		})
		writeJSON(w, http.StatusAccepted, map[string]any{
			"approval_required": true,
			"approval":          appr,
			"jobs":              []db.Job{},
		})
		return
	}

	var exp *time.Time
	if req.TTLMinutes > 0 {
		t := time.Now().UTC().Add(time.Duration(req.TTLMinutes) * time.Minute)
		exp = &t
	}

	createdJobs := make([]db.Job, 0, len(agents))
	for _, ag := range agents {
		jobID := uuid.NewString()
		disp := protocol.JobDispatch{
			JobID:     jobID,
			Kind:      protocol.JobKindScript,
			IssuedAt:  time.Now().UTC(),
			ExpiresAt: exp,
			Script:    &sp,
		}
		rawPayload, _ := json.Marshal(disp)
		j := db.Job{
			ID:        jobID,
			OrgID:     ag.OrgID,
			AgentID:   ag.ID,
			Kind:      string(protocol.JobKindScript),
			Summary:   fmt.Sprintf("Script: %s (%s as %s)", sp.Name, sp.Shell, sp.RunAs),
			Payload:   rawPayload,
			ExpiresAt: exp,
		}
		if err := s.store.CreateJob(r.Context(), &j); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		_, _ = s.hub.DispatchJob(r.Context(), &j)
		s.store.WriteAudit(r.Context(), ag.OrgID, s.actorFromReq(r), "job.dispatch_script", "job", j.ID, map[string]any{
			"agent_id": ag.ID,
			"shell":    sp.Shell,
			"run_as":   sp.RunAs,
		})
		createdJobs = append(createdJobs, j)
	}

	writeJSON(w, http.StatusCreated, map[string]any{"jobs": createdJobs})
}

// handleDispatchDeploy delegates /api/v1/jobs/deploy to stateful deployment assignment
// so every application deployment is tracked with desired-state persistence and 3-attempt retries.
func (s *Server) handleDispatchDeploy(w http.ResponseWriter, r *http.Request) {
	s.handleAssignDeployment(w, r)
}

func redactSensitiveParams(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		uk := strings.ToUpper(k)
		if v != "" && (strings.Contains(uk, "PSKVALUE") || strings.Contains(uk, "SECRET") || strings.Contains(uk, "PASSWORD") || strings.Contains(uk, "TOKEN")) {
			out[k] = "***REDACTED***"
		} else {
			out[k] = v
		}
	}
	return out
}

func (s *Server) handleListJobs(w http.ResponseWriter, r *http.Request) {
	jobs, err := s.store.ListJobs(r.Context(), r.URL.Query().Get("agent_id"), 50)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	scoped := make([]db.Job, 0, len(jobs))
	for _, j := range jobs {
		if reqCanAccessOrg(r, j.OrgID) {
			scoped = append(scoped, j)
		}
	}
	writeJSON(w, http.StatusOK, scoped)
}

func (s *Server) handleGetJob(w http.ResponseWriter, r *http.Request) {
	j, err := s.store.GetJob(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, "job not found")
		return
	}
	if !reqCanAccessOrg(r, j.OrgID) {
		writeErr(w, http.StatusForbidden, "organization access denied")
		return
	}
	writeJSON(w, http.StatusOK, j)
}

func (s *Server) handleGetFailureLog(w http.ResponseWriter, r *http.Request) {
	j, err := s.store.GetJob(r.Context(), r.PathValue("id"))
	if err != nil || j.FailureLogS3Key == "" {
		writeErr(w, http.StatusNotFound, "no failure log stored for this job")
		return
	}
	if !reqCanAccessOrg(r, j.OrgID) {
		writeErr(w, http.StatusForbidden, "organization access denied")
		return
	}
	data, err := s.s3.GetObjectBytes(r.Context(), j.FailureLogS3Key, 4<<20)
	if err != nil {
		writeErr(w, http.StatusNotFound, "failure log object not found in SeaweedFS")
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write(data)
}

func (s *Server) handleCancelJob(w http.ResponseWriter, r *http.Request) {
	j, err := s.store.GetJob(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, "job not found")
		return
	}
	if !reqCanAccessOrg(r, j.OrgID) {
		writeErr(w, http.StatusForbidden, "organization access denied")
		return
	}
	if err := s.hub.CancelJob(r.Context(), j.AgentID, j.ID); err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "cancel_sent"})
}

func (s *Server) handleStreamJob(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	jobID := r.PathValue("id")
	j, err := s.store.GetJob(r.Context(), jobID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "job not found")
		return
	}
	if !reqCanAccessOrg(r, j.OrgID) {
		writeErr(w, http.StatusForbidden, "organization access denied")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	sub := s.vk.SubscribeJob(r.Context(), jobID)
	defer func() { _ = sub.Close() }()
	ch := sub.Channel()

	var maxSeq uint64
	buffered, _ := s.vk.GetBufferedChunks(r.Context(), jobID)
	for _, item := range buffered {
		if item.Seq > maxSeq {
			maxSeq = item.Seq
		}
		b, _ := json.Marshal(item)
		_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
	}
	flusher.Flush()

	if j.Status == "succeeded" || j.Status == "failed" || j.Status == "timed_out" {
		_, _ = fmt.Fprintf(w, "data: {\"done\":true}\n\n")
		flusher.Flush()
		return
	}

	for {
		select {
		case <-r.Context().Done():
			return
		case msg, ok := <-ch:
			if !ok {
				return
			}
			var probe struct {
				Done bool   `json:"done"`
				Seq  uint64 `json:"seq"`
			}
			if json.Unmarshal([]byte(msg.Payload), &probe) == nil {
				if !probe.Done && probe.Seq != 0 && probe.Seq <= maxSeq {
					continue
				}
				if probe.Seq > maxSeq {
					maxSeq = probe.Seq
				}
			}
			_, _ = fmt.Fprintf(w, "data: %s\n\n", msg.Payload)
			flusher.Flush()
			if probe.Done {
				return
			}
		}
	}
}

func (s *Server) handleGetRustDeskConfig(w http.ResponseWriter, r *http.Request) {
	if s.rustdesk == nil {
		writeJSON(w, http.StatusOK, rustdesk.Config{})
		return
	}
	writeJSON(w, http.StatusOK, s.rustdesk.Config())
}

func (s *Server) handleDownloadRustDeskInstaller(w http.ResponseWriter, r *http.Request) {
	inst, ok := agentbin.GetRustDeskInstaller()
	if !ok {
		writeErr(w, http.StatusNotFound, "bundled RustDesk Windows installer is not staged in this server build")
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, inst.Filename))
	w.Header().Set("X-RustDesk-SHA256", inst.SHA256)
	w.Header().Set("X-RustDesk-Sidecar", strconv.FormatBool(inst.Sidecar))
	w.Header().Set("Content-Length", strconv.FormatInt(inst.SizeBytes, 10))
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	_, _ = w.Write(inst.Data)
}

func defaultRustDeskOTPTTLMinutes() int {
	if raw := strings.TrimSpace(os.Getenv("RMM_RUSTDESK_OTP_TTL_MINUTES")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil {
			if n <= 0 {
				return 0
			}
			if n > rustdesk.MaxOTPTTLMinutes {
				return rustdesk.MaxOTPTTLMinutes
			}
			return n
		}
	}
	return rustdesk.DefaultOTPTTLMinutes
}

func (s *Server) dispatchRustDeskOTPScrub(ctx context.Context, ag *db.Agent, actor, reason string) (string, error) {
	scrubBytes := make([]byte, 32)
	_, _ = rand.Read(scrubBytes)
	throwaway := hex.EncodeToString(scrubBytes)

	psBody := `
$candidates = @(
  @{ Exe = "C:\Program Files\RMMRustDesk\rmm-rustdesk.exe"; Svc = "RMMRustDesk" },
  @{ Exe = "C:\Program Files\RMMRustDesk\RMMRustDesk.exe";  Svc = "RMMRustDesk" },
  @{ Exe = "C:\Program Files\RustDesk\rustdesk.exe";        Svc = "RustDesk" }
)
$chosen = $null
foreach ($c in $candidates) {
  if (Test-Path $c.Exe) { $chosen = $c; break }
}
if (-not $chosen) { Write-Output "RUSTDESK_NOT_INSTALLED"; exit 0 }
& $chosen.Exe --password $env:RMM_RD_OTP | Out-Null
Write-Output "RUSTDESK_OTP_SCRUBBED=true"
`
	sp := protocol.ScriptJobPayload{
		Name:           "RustDesk JIT OTP Scrub",
		Shell:          "powershell",
		RunAs:          "system",
		Body:           psBody,
		Env:            map[string]string{"RMM_RD_OTP": throwaway},
		TimeoutSeconds: 30,
		SignatureHex:   pki.SignScript(s.pki.ScriptPrivKey, "powershell", psBody),
	}
	jobID := uuid.NewString()
	disp := protocol.JobDispatch{
		JobID:    jobID,
		Kind:     protocol.JobKindScript,
		IssuedAt: time.Now().UTC(),
		Script:   &sp,
	}
	liveRaw, _ := json.Marshal(disp)

	safeDisp := disp
	safeScript := sp
	safeScript.Env = map[string]string{"RMM_RD_OTP": "***REDACTED***"}
	safeDisp.Script = &safeScript
	safeRaw, _ := json.Marshal(safeDisp)

	j := db.Job{
		ID:      jobID,
		OrgID:   ag.OrgID,
		AgentID: ag.ID,
		Kind:    string(protocol.JobKindScript),
		Summary: "RustDesk JIT OTP Scrub (" + reason + ")",
		Payload: safeRaw,
	}
	if err := s.store.CreateJob(ctx, &j); err != nil {
		return "", err
	}
	dispatchJob := j
	dispatchJob.Payload = liveRaw
	_, _ = s.hub.DispatchJob(ctx, &dispatchJob)
	s.store.WriteAudit(ctx, ag.OrgID, actor, "agent.rustdesk_otp_scrubbed", "agent", ag.ID, map[string]any{
		"job_id": jobID,
		"reason": reason,
	})
	return jobID, nil
}

func (s *Server) handleRustDeskJITScrub(w http.ResponseWriter, r *http.Request) {
	ag, err := s.store.GetAgent(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, "agent not found")
		return
	}
	if !reqCanAccessOrg(r, ag.OrgID) {
		writeErr(w, http.StatusForbidden, "organization access denied")
		return
	}
	if s.rdScrub != nil {
		s.rdScrub.Cancel(ag.ID)
	}
	jobID, err := s.dispatchRustDeskOTPScrub(r.Context(), ag, s.actorFromReq(r), "manual")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"job_id":   jobID,
		"agent_id": ag.ID,
		"scrubbed": true,
		"reason":   "manual",
	})
}

func (s *Server) handleRustDeskJIT(w http.ResponseWriter, r *http.Request) {
	ag, err := s.store.GetAgent(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, "agent not found")
		return
	}
	if !reqCanAccessOrg(r, ag.OrgID) {
		writeErr(w, http.StatusForbidden, "organization access denied")
		return
	}

	ttlMinutes := defaultRustDeskOTPTTLMinutes()
	if r.Body != nil {
		var reqBody struct {
			TTLMinutes *int `json:"ttl_minutes"`
		}
		if decErr := json.NewDecoder(r.Body).Decode(&reqBody); decErr != nil && !errors.Is(decErr, io.EOF) {
			writeErr(w, http.StatusBadRequest, "invalid JSON payload")
			return
		}
		if reqBody.TTLMinutes != nil {
			v := *reqBody.TTLMinutes
			if v <= 0 {
				ttlMinutes = 0
			} else if v > rustdesk.MaxOTPTTLMinutes {
				ttlMinutes = rustdesk.MaxOTPTTLMinutes
			} else {
				ttlMinutes = v
			}
		}
	}

	otpBytes := make([]byte, 16)
	_, _ = rand.Read(otpBytes)
	otp := hex.EncodeToString(otpBytes)

	var rdCfg rustdesk.Config
	if s.rustdesk != nil {
		rdCfg = s.rustdesk.Config()
	}

	psBody := `
$candidates = @(
  @{ Exe = "C:\Program Files\RMMRustDesk\rmm-rustdesk.exe"; Svc = "RMMRustDesk" },
  @{ Exe = "C:\Program Files\RMMRustDesk\RMMRustDesk.exe";  Svc = "RMMRustDesk" },
  @{ Exe = "C:\Program Files\RustDesk\rustdesk.exe";        Svc = "RustDesk" }
)
$chosen = $null
foreach ($c in $candidates) {
  if (Test-Path $c.Exe) { $chosen = $c; break }
}
if (-not $chosen) { Write-Error "RustDesk is not installed on this endpoint"; exit 1 }
$rd = $chosen.Exe
$svcName = $chosen.Svc
if ($env:RMM_RD_CFG) {
  & $rd --config $env:RMM_RD_CFG | Out-Null
}
Start-Service -Name $svcName -ErrorAction SilentlyContinue
& $rd --password $env:RMM_RD_OTP | Out-Null
$peerId = (& $rd --get-id 2>$null | Out-String).Trim()
if (-not $peerId) { Write-Error "RustDesk did not return a Peer ID (desktop session required)"; exit 1 }
Write-Output "RUSTDESK_SVC=$svcName"
Write-Output "RUSTDESK_ID=$peerId"
`
	liveEnv := map[string]string{"RMM_RD_OTP": otp}
	safeEnv := map[string]string{"RMM_RD_OTP": "***REDACTED***"}
	if rdCfg.ConfigString != "" {
		liveEnv["RMM_RD_CFG"] = rdCfg.ConfigString
		safeEnv["RMM_RD_CFG"] = rdCfg.ConfigString
	}

	sp := protocol.ScriptJobPayload{
		Name:           "RustDesk JIT Ephemeral Session",
		Shell:          "powershell",
		RunAs:          "system",
		Body:           psBody,
		Env:            liveEnv,
		TimeoutSeconds: 30,
		SignatureHex:   pki.SignScript(s.pki.ScriptPrivKey, "powershell", psBody),
	}
	jobID := uuid.NewString()
	disp := protocol.JobDispatch{
		JobID:    jobID,
		Kind:     protocol.JobKindScript,
		IssuedAt: time.Now().UTC(),
		Script:   &sp,
	}
	liveRaw, _ := json.Marshal(disp)

	safeDisp := disp
	safeScript := sp
	safeScript.Env = safeEnv
	safeDisp.Script = &safeScript
	safeRaw, _ := json.Marshal(safeDisp)

	j := db.Job{
		ID:      jobID,
		OrgID:   ag.OrgID,
		AgentID: ag.ID,
		Kind:    string(protocol.JobKindScript),
		Summary: "RustDesk JIT Password Rotation",
		Payload: safeRaw,
	}
	if err := s.store.CreateJob(r.Context(), &j); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	dispatchJob := j
	dispatchJob.Payload = liveRaw
	_, _ = s.hub.DispatchJob(r.Context(), &dispatchJob)

	var expiresAt string
	if s.rdScrub != nil {
		if ttlMinutes > 0 {
			agentCopy := *ag
			exp := s.rdScrub.Schedule(ag.ID, time.Duration(ttlMinutes)*time.Minute, func() {
				scrubCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
				defer cancel()
				if scrubJobID, scrubErr := s.dispatchRustDeskOTPScrub(scrubCtx, &agentCopy, "system:rustdesk-ttl", "ttl_expired"); scrubErr != nil {
					if s.logger != nil {
						s.logger.Warn("failed to auto-scrub expired RustDesk OTP", "agent_id", agentCopy.ID, "err", scrubErr)
					}
				} else if s.logger != nil {
					s.logger.Info("auto-scrubbed expired RustDesk OTP", "agent_id", agentCopy.ID, "job_id", scrubJobID)
				}
			})
			if !exp.IsZero() {
				expiresAt = exp.Format(time.RFC3339)
			}
		} else {
			s.rdScrub.Cancel(ag.ID)
		}
	}

	s.store.WriteAudit(r.Context(), ag.OrgID, s.actorFromReq(r), "agent.rustdesk_jit", "agent", ag.ID, map[string]any{
		"job_id":        jobID,
		"relay_enabled": rdCfg.Enabled,
		"relay_host":    rdCfg.Host,
		"ttl_minutes":   ttlMinutes,
		"expires_at":    expiresAt,
	})

	launchURI := rustdesk.BuildDirectLaunchURI(ag.RustDeskID, rdCfg.Host, rdCfg.Key, otp)
	resp := map[string]any{
		"job_id":        jobID,
		"ephemeral_otp": otp,
		"rustdesk_id":   ag.RustDeskID,
		"launch_uri":    launchURI,
		"server_host":   rdCfg.Host,
		"server_relay":  rdCfg.Relay,
		"server_key":    rdCfg.Key,
		"config_string": rdCfg.ConfigString,
		"config_uri":    rdCfg.ConfigURI,
		"cli_command":   rustdesk.BuildCLICommand(ag.RustDeskID, otp),
		"ttl_minutes":   ttlMinutes,
		"auto_scrub":    ttlMinutes > 0,
	}
	if expiresAt != "" {
		resp["expires_at"] = expiresAt
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) actorFromReq(r *http.Request) string {
	if r != nil {
		if sess := sessionFromCtx(r.Context()); sess != nil && strings.TrimSpace(sess.Email) != "" {
			return sess.Email
		}
		if actor := strings.TrimSpace(r.Header.Get("X-RMM-Actor")); actor != "" {
			return actor
		}
	}
	return "admin"
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
