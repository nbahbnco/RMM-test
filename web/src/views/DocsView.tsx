import { useMemo, useState } from 'react';
import {
  Accordion,
  AccordionItem,
  Button,
  Search,
  Stack,
  Tab,
  TabList,
  TabPanel,
  TabPanels,
  Tabs,
  Tag,
  Tile,
} from '@carbon/react';
import { Launch } from '@carbon/icons-react';
import type { ViewId } from '../api/types';
import { useConsole } from '../context/ConsoleContext';
import { useI18n } from '../i18n';

interface DocSubSection {
  title: string;
  description: string;
}

interface DocTabEntry {
  id: Exclude<ViewId, 'docs'>;
  group: 'fleet' | 'automation' | 'security' | 'support' | 'config';
  title: string;
  summary: string;
  subSections: DocSubSection[];
  mechanics: string[];
  endpoints: string[];
  modules: string[];
}

const GROUP_META: { key: 'all' | DocTabEntry['group']; label: string }[] = [
  { key: 'all', label: 'All Tabs (16)' },
  { key: 'fleet', label: 'Fleet & Tenancy' },
  { key: 'automation', label: 'Automation & Policies' },
  { key: 'security', label: 'Security & Compliance' },
  { key: 'support', label: 'Remote Support & Observability' },
  { key: 'config', label: 'Configuration' },
];

const DOC_ENTRIES: DocTabEntry[] = [
  {
    id: 'endpoints',
    group: 'fleet',
    title: 'Endpoints & Fleet',
    summary: 'Live roster of enrolled devices with tenant filtering, batch targeting, and quick jump actions.',
    subSections: [
      {
        title: 'Filtering & Search',
        description:
          'Filter endpoints by organization, online/offline status, or search by hostname, OS version, active user, or agent ID.',
      },
      {
        title: 'Classify / Edit Modal',
        description:
          'Move an endpoint between organizations and update its Global Computer Group and Org Group memberships so targeting updates immediately.',
      },
      {
        title: 'Batch Selection & Quick Actions',
        description:
          'Select multiple devices to carry them into Remote Scripting, Software & Deployments, Windows Updates, or Inventory & Monitoring. Row buttons launch Live Troubleshooting directly.',
      },
    ],
    mechanics: [
      'Online presence is tracked via Valkey heartbeats; durable host metadata lives in PostgreSQL.',
      'Users restricted by allowed_org_ids only see devices inside their permitted organizations.',
    ],
    endpoints: ['PATCH /api/v1/agents/{id}'],
    modules: ['server/hub', 'server/db', 'agent/client', 'agent/sysinfo'],
  },
  {
    id: 'orgs',
    group: 'fleet',
    title: 'Organizations & Groups',
    summary: 'Multi-tenant organization hierarchy, device grouping, and agent enrollment bootstrap tokens.',
    subSections: [
      {
        title: 'Organizations',
        description: 'Create, edit, and remove MSP customer tenants. Deletion is blocked while enrolled agents remain attached.',
      },
      {
        title: 'Global Computer Groups',
        description: 'Cross-tenant device classes (Workstations, Laptops, Servers, Virtual Machines, Kiosks) for uniform targeting.',
      },
      {
        title: 'Organization Groups',
        description: 'Tenant-scoped sub-groups belonging to a single organization (e.g., Finance, Branch offices).',
      },
      {
        title: 'Enrollment Tokens',
        description:
          'Mint and revoke bootstrap tokens bound to an organization and optional default groups. Used during rmm-agent.exe install to sign the CSR and pin the Ed25519 key.',
      },
    ],
    mechanics: [
      'Tokens establish trust-on-first-use enrollment against the internal Root CA.',
      'Group assignments automatically drive script, software, update, and policy targeting.',
    ],
    endpoints: ['POST/PATCH/DELETE /api/v1/organizations', 'POST /api/v1/groups', 'POST /api/v1/tokens'],
    modules: ['server/db', 'agent/config', 'shared/pki'],
  },
  {
    id: 'scripts',
    group: 'automation',
    title: 'Remote Scripting',
    summary: 'Dispatch ad-hoc or saved Ed25519-signed scripts across endpoints, orgs, or groups with live output streaming.',
    subSections: [
      {
        title: 'Saved Script Library',
        description: 'Create and reuse versioned scripts stored as TEXT in PostgreSQL with atomic Ed25519 signing.',
      },
      {
        title: 'Shell & Execution Context',
        description:
          'Supports PowerShell 5.1, PowerShell 7 (pwsh), cmd.exe, and bash running as SYSTEM or active_user (WTSQueryUserToken + CreateProcessAsUser).',
      },
      {
        title: 'Ephemeral Secret Env Vars',
        description: 'Secret environment variables are delivered only in the live job envelope and redacted from jobs.payload in PostgreSQL.',
      },
      {
        title: 'Four-Eyes Approval & Offline Queue',
        description:
          'High-risk runs pause in pending state until approved by a second operator. Offline agents receive queued jobs on reconnect.',
      },
    ],
    mechanics: [
      'Live stdout/stderr streams via Valkey Pub/Sub -> SSE into the bottom Live Job Output Drawer.',
      'Windows executions run inside a Job Object so timeouts terminate the full process tree.',
    ],
    endpoints: ['POST /api/v1/jobs/script', 'GET/POST /api/v1/scripts'],
    modules: ['server/api', 'shared/protocol', 'shared/pki', 'agent/executor'],
  },
  {
    id: 'apps',
    group: 'automation',
    title: 'Software & Deployments',
    summary: 'Desired-state application deployment with SeaweedFS S3 artifact hosting, upstream checks, and version pinning.',
    subSections: [
      {
        title: 'Packages',
        description:
          'Upload .msi/.exe/.zip installers directly to SeaweedFS S3 via presigned URLs, track SHA-256 digests, pin versions, check upstream releases, and launch one-click upgrades.',
      },
      {
        title: 'Deployments',
        description:
          'Monitors the per-endpoint state machine (pending -> downloading -> installing -> installed/failed) with up to 3 automatic retries plus manual Retry and Delete controls.',
      },
      {
        title: 'Built-in Catalog',
        description: 'Browse pre-configured YAML blueprints bundled with the server and instantiate them into Packages in one click.',
      },
    ],
    mechanics: [
      'Heavy installer binaries never flow through PostgreSQL or the Go API; agents download directly from SeaweedFS S3 via short-lived presigned URLs.',
      'Newly enrolled or offline endpoints automatically converge on desired-state assignments when they connect.',
    ],
    endpoints: ['GET/POST /api/v1/packages', 'POST /api/v1/packages/{id}/upgrade', 'POST /api/v1/deployments/{id}/retry'],
    modules: ['server/catalog', 'server/storage', 'agent/installer', 'shared/versionutil'],
  },
  {
    id: 'studio',
    group: 'automation',
    title: 'YAML Template Studio',
    summary: 'Author, validate, and preview reusable YAML package blueprints with inheritance.',
    subSections: [
      {
        title: 'Inheritance & Validation',
        description:
          'Templates can extend base blueprints (e.g., extends: msi). Preview/Validate resolves inheritance chains, silent flags, detection rules, and installer types without saving.',
      },
      {
        title: 'Built-in vs. Custom Templates',
        description:
          'Built-in templates are read-only. Custom templates are saved atomically in PostgreSQL and can automatically infer upstream version checks.',
      },
    ],
    mechanics: ['Templates live as plain YAML text in PostgreSQL for atomic updates and search.'],
    endpoints: ['GET /api/v1/templates', 'POST /api/v1/templates/preview', 'POST/PUT /api/v1/templates'],
    modules: ['server/catalog', 'shared/versionutil'],
  },
  {
    id: 'admx',
    group: 'automation',
    title: 'ADMX Templates',
    summary: 'Parse, configure, preview, and enforce authentic Windows Group Policy (.admx/.adml) bundles.',
    subSections: [
      {
        title: 'ADMX Policy Builder',
        description:
          'Select built-in bundles (Chrome, Edge, Firefox, Brave, Windows Security Baseline) or upload custom .admx/.adml XML pairs, configure options, and export .reg previews.',
      },
      {
        title: 'Saved Policies',
        description: 'Store reusable configured policy profiles in PostgreSQL for consistent org/group rollouts.',
      },
      {
        title: 'Deployments',
        description: 'Tracks per-endpoint enforcement status with bounded 3-attempt retries and read-back verification.',
      },
    ],
    mechanics: [
      'The Windows agent writes keys natively via golang.org/x/sys/windows/registry (zero reg.exe shelling), supporting WOW6432 views and HKCU-from-Session-0 SID mapping.',
    ],
    endpoints: ['GET/POST /api/v1/admx/templates', 'POST /api/v1/admx/templates/{slug}'],
    modules: ['server/admx', 'agent/winreg'],
  },
  {
    id: 'registry',
    group: 'automation',
    title: 'Registry Editor',
    summary: 'Compose declarative Windows Registry key/value operations without authoring ADMX XML.',
    subSections: [
      {
        title: 'Operation Builder',
        description:
          'Build set/delete batches across HKLM, HKCU, HKCR, and HKU supporting REG_SZ, REG_EXPAND_SZ, REG_DWORD, REG_QWORD, REG_MULTI_SZ, REG_BINARY, WOW6432 targeting, and subkey clearing.',
      },
      {
        title: 'Saved Policies',
        description: 'Save named operation bundles in PostgreSQL and generate .reg exports.',
      },
      {
        title: 'Deployments',
        description: 'Push profiles to endpoints or groups and inspect verification outcomes per device.',
      },
    ],
    mechanics: ['Uses the same native winreg agent executor and read-back compliance check as ADMX Templates.'],
    endpoints: ['GET/POST /api/v1/registry/policies'],
    modules: ['server/admx', 'agent/winreg'],
  },
  {
    id: 'baselines',
    group: 'security',
    title: 'Security Baselines',
    summary: 'CIS/Microsoft-aligned Windows hardening profiles compiled directly into auditable ADMX registry operations.',
    subSections: [
      {
        title: 'Baseline Configurator',
        description:
          'Loads the built-in Microsoft Windows Security Baseline (61 policies across 10 SCT domains) and one-click presets. Compile produces the exact .reg preview before rollout.',
      },
      {
        title: 'Saved Baselines',
        description: 'Store customized hardening profiles in PostgreSQL for fleet standardization.',
      },
      {
        title: 'Deployments',
        description: 'Track stateful enforcement and compliance across targeted endpoints.',
      },
    ],
    mechanics: ['Compiles cleanly through the server ADMX compiler into verifiable winreg operations.'],
    endpoints: ['GET /api/v1/baselines/catalog', 'POST /api/v1/baselines/compile'],
    modules: ['server/admx', 'agent/winreg'],
  },
  {
    id: 'updates',
    group: 'security',
    title: 'Windows Updates',
    summary: 'Native Windows Update Agent (WUA) COM compliance scanning, KB rollouts, and reboot control.',
    subSections: [
      {
        title: 'Endpoint Compliance',
        description:
          'Shows last scan time, pending update counts, critical/security breakdown, and reboot-pending status. Click any endpoint for Pending Updates and Recent History modals.',
      },
      {
        title: 'Rollout Deployments',
        description:
          'Dispatch stateful 3-attempt patch installations by KB, UpdateID, or category with opt-in auto_reboot.',
      },
    ],
    mechanics: ['Executes Microsoft.Update.Session via an isolated embedded PowerShell runner and reports structured JSON compliance snapshots.'],
    endpoints: ['GET /api/v1/agents/{id}/windows-updates'],
    modules: ['server/api', 'agent/winupdate'],
  },
  {
    id: 'jitad',
    group: 'security',
    title: 'Active Directory & JIT',
    summary: 'Zero-standing-privilege ephemeral Active Directory accounts over outbound-mTLS DC agents.',
    subSections: [
      {
        title: 'JIT Sessions',
        description:
          'Provision time-bound AD accounts from role presets (Remote Desktop Users, Server Operators, DNSAdmins, DHCP Administrators, Domain Admins) with native AccountExpirationDate and optional LogonWorkstations scoping.',
      },
      {
        title: 'Tenant AD Connector Config',
        description:
          'Bind an outbound-mTLS domain controller/member-server agent per organization and run Discover to enumerate forest, domain DN, OUs, and groups automatically.',
      },
    ],
    mechanics: [
      'Zero inbound LDAP ports and zero stored domain admin passwords.',
      'Tier-0 requests require Four-Eyes approval; passwords are served once from Valkey with audited Reveal & Burn actions.',
    ],
    endpoints: [
      'GET /api/v1/jit-ad/presets',
      'POST /api/v1/jit-ad/sessions/{id}/reveal',
      'POST /api/v1/organizations/{id}/ad-config/discover',
    ],
    modules: ['server/ad', 'server/valkey', 'agent/executor'],
  },
  {
    id: 'secad',
    group: 'security',
    title: 'Endpoint Security & AD',
    summary: 'Local account & LAPS vaulting, BitLocker AD recovery key escrow, and AD directory administration.',
    subSections: [
      {
        title: 'Local Users & LAPS',
        description:
          'Scan local Windows accounts, perform lifecycle actions (create, enable/disable, reset password, group membership), configure per-org Local LAPS policies, rotate passwords, and reveal sealed credentials once.',
      },
      {
        title: 'BitLocker & Escrow',
        description:
          'Inspect per-volume encryption status (encrypted hosts show a compact DiskEncryptionBadge next to the hostname), trigger enable/scan/rotation, sync msFVE-RecoveryInformation AD escrow records, and perform audited recovery-key reveals.',
      },
      {
        title: 'Active Directory Directory',
        description:
          'Sync and browse Users, Groups, OUs, Computers, and privileged baselines, run user actions, and download GPO Backups.',
      },
    ],
    mechanics: [
      'All endpoints enforce allowed_org_ids RBAC scoping.',
      'Passwords and recovery keys are AES-GCM sealed at rest and exposed only via audited Valkey one-time reveals.',
    ],
    endpoints: [
      'POST /api/v1/agents/{id}/local-laps/rotate',
      'POST /api/v1/ad/bitlocker/sync',
      'GET /api/v1/ad/directory',
      'GET /api/v1/ad/gpo-backups',
    ],
    modules: ['server/localusers', 'server/bitlocker', 'server/ad', 'server/valkey'],
  },
  {
    id: 'live',
    group: 'support',
    title: 'Live Troubleshooting',
    summary: 'Zero-interruption ConPTY terminal, Backstage system tools, and RustDesk JIT remote desktop.',
    subSections: [
      {
        title: 'Interactive Terminal (ConPTY)',
        description: 'Full-duplex @xterm/xterm shell bridged over WebSocket to Windows CreatePseudoConsole (PowerShell 5.1, cmd.exe, PowerShell 7, Bash).',
      },
      {
        title: 'Task Manager',
        description: 'Live process list with memory/CPU usage and remote Kill Process actions.',
      },
      {
        title: 'Services',
        description: 'Windows SCM service manager supporting start/stop/restart with safeguards protecting RMMAgent.',
      },
      {
        title: 'File Browser',
        description: 'Browse drives and directories, preview/download files, upload up to 8 MiB, create folders, and delete non-protected paths.',
      },
      {
        title: 'RustDesk JIT Panel',
        description: 'Generate short-lived Ed25519-signed OTP credentials, launch rustdesk:// directly with the relay key, and scrub OTP immediately after disconnect.',
      },
    ],
    mechanics: [
      'All Backstage operations run request-response over the persistent outbound-mTLS WebSocket.',
      'RustDesk /api/audit/conn triggers atomic single-fire post-disconnect OTP scrubbing.',
    ],
    endpoints: [
      'WS /api/v1/agents/{id}/terminal/ws',
      'GET /api/v1/agents/{id}/backstage/*',
      'POST /api/v1/agents/{id}/rustdesk-jit',
    ],
    modules: ['agent/terminal', 'agent/backstage', 'server/hub', 'shared/rustdesk'],
  },
  {
    id: 'monitor',
    group: 'support',
    title: 'Inventory & Monitoring',
    summary: 'Live 30 s telemetry, 6 h/24 h-cached WMI hardware discovery, exception-based security posture, and auto-remediation.',
    subSections: [
      {
        title: 'Asset Inventory & Detail Modal (5 tabs)',
        description:
          'Encrypted hosts display a compact DiskEncryptionBadge beside the hostname. Security Posture hides healthy defaults (TPM, UAC, Defender, Realtime AV, Secure Boot) and warns only on deviations. Click any endpoint to open Hardware & Security, Deep Hardware, Disks, Software, and Events.',
      },
      {
        title: 'Deep Hardware (24 h cache)',
        description:
          'Collects 10 WMI/CIM classes: motherboard/BIOS/asset tag, RAM DIMMs & empty slots, physical disks & SMART health, IP-enabled NICs (gateway/DNS/DHCP/link speed), GPUs, EDID monitors, battery wear %, printers, USB peripherals (VID/PID), and Hyper-V local VMs. Bogus OEM serials are filtered automatically.',
      },
      {
        title: 'Alerts',
        description: 'Track triggered monitor_alerts with acknowledge, resolve, and auto-recovery status.',
      },
      {
        title: 'Monitor Rules',
        description: 'Create org/group-scoped alert rules with cooldowns and auto-remediation (restart_service, signed script, or package deployment).',
      },
    ],
    mechanics: [
      '30 s telemetry loop uses native Win32 syscalls only (zero WMI PowerShell).',
      'Background 6 h scans reuse the persisted 24 h deep_hw_cache.json; explicit on-demand scans (POST /api/v1/inventory/scan) always force a fresh WMI/CIM capture.',
    ],
    endpoints: ['GET /api/v1/inventory/overview', 'POST /api/v1/inventory/scan', 'GET/POST /api/v1/monitors/rules'],
    modules: ['agent/inventory', 'server/valkey', 'server/db'],
  },
  {
    id: 'jobs',
    group: 'support',
    title: 'Jobs & Activity',
    summary: 'Searchable ledger of every dispatched job across the fleet with live or persisted log playback.',
    subSections: [
      {
        title: 'Job Ledger',
        description: 'Inspect job kind, target endpoint, summary, status, exit code, and timestamps across all automation modules.',
      },
      {
        title: 'Live Output Replay',
        description: 'Click any job row to open its full stdout/stderr stream in the bottom Live Job Output Drawer.',
      },
    ],
    mechanics: ['Completed outputs persist in PostgreSQL; active jobs attach seamlessly to the live Valkey Pub/Sub SSE stream.'],
    endpoints: ['GET /api/v1/jobs'],
    modules: ['server/hub', 'server/api', 'server/valkey', 'server/db'],
  },
  {
    id: 'auth',
    group: 'config',
    title: 'OIDC & Authentication',
    summary: 'RBAC governance, OIDC/SSO providers, RustDesk SSO passthrough, Four-Eyes approvals, and immutable audit logs.',
    subSections: [
      {
        title: 'Settings & OIDC',
        description:
          'Toggle strict RBAC vs. Open Mode, configure OIDC/SSO providers (PKCE S256, JWKS RS*/ES*, claim/group -> role mapping), and run Test Discovery. Configured providers also power RustDesk SSO passthrough.',
      },
      {
        title: 'Users',
        description: 'Manage local PBKDF2-SHA256 and JIT OIDC accounts, roles (admin/operator/viewer), and allowed_org_ids scoping.',
      },
      {
        title: 'Script Approvals',
        description: 'Two-person approval queue for pending high-risk script runs and Tier-0 JIT AD sessions.',
      },
      {
        title: 'Audit Logs',
        description: 'Immutable, searchable log of authentication, approval, reveal, and configuration events.',
      },
    ],
    mechanics: ['Sessions live in Valkey behind HttpOnly cookies (or Bearer tokens for API automation).'],
    endpoints: [
      'GET/POST /api/v1/auth/providers',
      'POST /api/v1/auth/providers/test-discovery',
      'GET/POST /api/v1/approvals',
      'GET /api/v1/audit-logs',
    ],
    modules: ['server/auth', 'server/api', 'server/valkey'],
  },
  {
    id: 'settings',
    group: 'config',
    title: 'Console & Server Settings',
    summary: 'Appearance/locale preferences, PKI/enrollment artifacts, bundled agent installers, and RustDesk relay config.',
    subSections: [
      {
        title: 'Appearance & Language',
        description: 'Switch IBM Carbon Light (g10) / Dark (g100) and UI language (en / es, persisted via /api/v1/ui/prefs).',
      },
      {
        title: 'PKI & Enrollment',
        description: 'Copy the default active enrollment token and download the internal Root CA certificate (ca.pem).',
      },
      {
        title: 'Built-in Agent Binaries & WiX MSI',
        description: 'Verify SHA-256 digests and download the bundled WiX Windows MSI and matching Windows/Linux agent binaries.',
      },
      {
        title: 'Self-Hosted RustDesk Relay',
        description:
          'Copy the hbbs Ed25519 public key, --config string, API Server URL, launch rustdesk://config/..., or download the bundled RustDesk sidecar MSI.',
      },
    ],
    mechanics: ['Server metadata is served dynamically from the embedded binaries and live compose environment.'],
    endpoints: [
      'POST /api/v1/ui/prefs',
      'GET /api/v1/ca.pem',
      'GET /api/v1/agent-installer/windows/amd64',
      'GET /api/v1/rustdesk/config',
    ],
    modules: ['shared/rustdesk', 'shared/pki', 'server/api'],
  },
];

export function DocsView() {
  const { setActiveView } = useConsole();
  const { t } = useI18n();
  const [search, setSearch] = useState('');
  const [activeGroupIdx, setActiveGroupIdx] = useState(0);

  const selectedGroup = GROUP_META[activeGroupIdx]?.key ?? 'all';

  const filteredEntries = useMemo(() => {
    const q = search.trim().toLowerCase();
    return DOC_ENTRIES.filter((entry) => {
      if (selectedGroup !== 'all' && entry.group !== selectedGroup) {
        return false;
      }
      if (!q) return true;
      const hay = [
        entry.title,
        entry.summary,
        ...entry.subSections.map((s) => `${s.title} ${s.description}`),
        ...entry.mechanics,
        ...entry.endpoints,
        ...entry.modules,
      ]
        .join(' ')
        .toLowerCase();
      return hay.includes(q);
    });
  }, [search, selectedGroup]);

  return (
    <div>
      <div className="rmm-page-header">
        <div>
          <h1 className="rmm-page-title">{t('docs.title')}</h1>
          <p className="rmm-page-subtitle">{t('docs.subtitle')}</p>
        </div>
      </div>

      <Stack gap={5}>
        <Tile>
          <h2 className="rmm-section-title" style={{ marginBottom: '0.5rem' }}>
            {t('docs.global_chrome.title')}
          </h2>
          <div style={{ fontSize: '0.875rem', lineHeight: 1.65, color: 'var(--cds-text-secondary)' }}>
            <strong>Header Bar:</strong> Copy active enrollment token, toggle IBM Carbon{' '}
            <span className="rmm-mono">g10</span>/<span className="rmm-mono">g100</span> theme, switch UI language (
            <span className="rmm-mono">en</span>/<span className="rmm-mono">es</span>, persisted via{' '}
            <span className="rmm-mono">/api/v1/ui/prefs</span>), refresh fleet data, open the SSE{' '}
            <strong>Live Job Output Drawer</strong>, and sign in via local credentials or OIDC SSO.{' '}
            <strong>Trust Boundaries:</strong> Agents trust only the pinned Root CA and Ed25519 signing key; console access
            is scoped by RBAC roles and <span className="rmm-mono">allowed_org_ids</span>.
          </div>
        </Tile>

        <Search
          id="docs-search"
          size="md"
          labelText="Search console documentation"
          placeholder="Search tabs, features, API endpoints, security rules, or modules…"
          value={search}
          onChange={(e) => setSearch(e.target.value)}
        />

        <Tabs
          selectedIndex={activeGroupIdx}
          onChange={({ selectedIndex }) => setActiveGroupIdx(selectedIndex)}
        >
          <TabList aria-label="Documentation groups" contained>
            {GROUP_META.map((g) => (
              <Tab key={g.key}>{g.label}</Tab>
            ))}
          </TabList>
          <TabPanels>
            {GROUP_META.map((g) => (
              <TabPanel key={g.key} style={{ paddingLeft: 0, paddingRight: 0 }}>
                {filteredEntries.length === 0 ? (
                  <Tile>
                    <div style={{ fontSize: '0.875rem', color: 'var(--cds-text-secondary)' }}>
                      No documentation entries match &ldquo;{search}&rdquo;.
                    </div>
                  </Tile>
                ) : (
                  <Stack gap={4}>
                    {filteredEntries.map((entry) => (
                      <Tile key={entry.id}>
                        <div
                          style={{
                            display: 'flex',
                            justifyContent: 'space-between',
                            alignItems: 'flex-start',
                            gap: '1rem',
                            flexWrap: 'wrap',
                            marginBottom: '0.75rem',
                          }}
                        >
                          <div>
                            <div style={{ display: 'flex', alignItems: 'center', gap: '0.5rem', flexWrap: 'wrap' }}>
                              <h3 style={{ margin: 0, fontSize: '1.05rem', fontWeight: 600 }}>{entry.title}</h3>
                              <Tag size="sm" type="cool-gray">
                                {GROUP_META.find((m) => m.key === entry.group)?.label}
                              </Tag>
                            </div>
                            <p style={{ margin: '0.35rem 0 0', fontSize: '0.875rem', color: 'var(--cds-text-secondary)' }}>
                              {entry.summary}
                            </p>
                          </div>
                          <Button
                            kind="tertiary"
                            size="sm"
                            renderIcon={Launch}
                            onClick={() => setActiveView(entry.id)}
                          >
                            Open tab
                          </Button>
                        </div>

                        <Accordion align="start">
                          <AccordionItem title={`Functions & sub-tabs (${entry.subSections.length})`} open>
                            <Stack gap={3}>
                              {entry.subSections.map((sub) => (
                                <div key={sub.title} style={{ fontSize: '0.875rem', lineHeight: 1.55 }}>
                                  <strong>{sub.title}:</strong> {sub.description}
                                </div>
                              ))}
                            </Stack>
                          </AccordionItem>
                          <AccordionItem title="How it works under the hood">
                            <Stack gap={3}>
                              <ul style={{ margin: 0, paddingLeft: '1.25rem', fontSize: '0.875rem', lineHeight: 1.6 }}>
                                {entry.mechanics.map((m) => (
                                  <li key={m}>{m}</li>
                                ))}
                              </ul>
                              <div style={{ display: 'flex', gap: '0.375rem', flexWrap: 'wrap', alignItems: 'center' }}>
                                <strong style={{ fontSize: '0.8125rem' }}>Endpoints:</strong>
                                {entry.endpoints.map((ep) => (
                                  <Tag key={ep} size="sm" type="blue" className="rmm-mono">
                                    {ep}
                                  </Tag>
                                ))}
                              </div>
                              <div style={{ display: 'flex', gap: '0.375rem', flexWrap: 'wrap', alignItems: 'center' }}>
                                <strong style={{ fontSize: '0.8125rem' }}>Modules:</strong>
                                {entry.modules.map((mod) => (
                                  <Tag key={mod} size="sm" type="gray" className="rmm-mono">
                                    {mod}
                                  </Tag>
                                ))}
                              </div>
                            </Stack>
                          </AccordionItem>
                        </Accordion>
                      </Tile>
                    ))}
                  </Stack>
                )}
              </TabPanel>
            ))}
          </TabPanels>
        </Tabs>
      </Stack>
    </div>
  );
}
