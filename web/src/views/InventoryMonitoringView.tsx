import { useCallback, useEffect, useMemo, useState } from 'react';
import {
  Button,
  Modal,
  NumberInput,
  Search,
  Select,
  SelectItem,
  Stack,
  Tab,
  TabList,
  TabPanel,
  TabPanels,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableHeader,
  TableRow,
  Tabs,
  Tag,
  TextArea,
  TextInput,
  Tile,
  Toggle,
} from '@carbon/react';
import {
  Add,
  Checkmark,
  Edit,
  Play,
  Renew,
  Search as SearchIcon,
  TrashCan,
  View,
} from '@carbon/icons-react';
import { apiJSON, formatRelativeTime } from '../api/client';
import type { Job } from '../api/types';
import { DiskEncryptionBadge } from '../components/DiskEncryptionBadge';
import { useConsole } from '../context/ConsoleContext';
import { useI18n } from '../i18n';

interface TelemetryPayload {
  collected_at?: string;
  cpu_percent?: number;
  memory_percent?: number;
  memory_used_mb?: number;
  memory_total_mb?: number;
  uptime_seconds?: number;
}

interface AgentInventorySummary {
  agent_id: string;
  org_id: string;
  org_name: string;
  agent_hostname: string;
  agent_os: string;
  agent_arch: string;
  agent_os_version: string;
  agent_online: boolean;
  has_inventory: boolean;
  manufacturer: string;
  model: string;
  serial_number: string;
  domain_name: string;
  domain_joined: boolean;
  entra_joined: boolean;
  defender_enabled: boolean;
  realtime_protection: boolean;
  bitlocker_os_status: string;
  bitlocker_encrypted: boolean;
  tpm_ready: boolean;
  secure_boot: boolean;
  software_count: number;
  disk_count: number;
  lowest_disk_free_pct: number;
  local_admin_count: number;
  open_alert_count: number;
  collected_at?: string;
  live_telemetry?: TelemetryPayload;
}

interface InventoryOverview {
  total_hosts: number;
  online_hosts: number;
  scanned_hosts: number;
  defender_healthy_hosts: number;
  bitlocker_encrypted_hosts: number;
  domain_or_entra_hosts: number;
  low_disk_hosts: number;
  open_alerts: number;
  critical_alerts: number;
  endpoints: AgentInventorySummary[];
}

interface AgentInventoryDetail extends AgentInventorySummary {
  hardware?: {
    manufacturer?: string;
    model?: string;
    serial_number?: string;
    bios_version?: string;
    cpu_name?: string;
    cpu_cores?: number;
    cpu_logical?: number;
    total_ram_mb?: number;
    ip_addresses?: string[];
    domain_or_workgroup?: string;
    domain_role?: string;
    is_domain_controller?: boolean;
    os_name?: string;
    os_build?: string;
  };
  disks?: {
    device_id: string;
    volume_name?: string;
    file_system?: string;
    total_gb: number;
    free_gb: number;
    used_percent: number;
    free_percent: number;
    bitlocker_status?: string;
    bitlocker_protection?: string;
  }[];
  security?: {
    defender_enabled: boolean;
    realtime_protection: boolean;
    antivirus_product?: string;
    firewall_domain: boolean;
    firewall_private: boolean;
    firewall_public: boolean;
    tpm_ready: boolean;
    secure_boot: boolean;
    uac_enabled: boolean;
    local_admins?: string[];
  };
  software?: {
    name: string;
    version?: string;
    publisher?: string;
    install_date?: string;
  }[];
  services?: {
    name: string;
    display_name: string;
    status: string;
    start_type: string;
  }[];
  recent_events?: {
    log_name: string;
    event_id: number;
    level: string;
    source: string;
    message: string;
    time_created: string;
  }[];
}

interface MonitorRule {
  id: string;
  org_id?: string;
  org_name?: string;
  group_id?: string;
  group_name?: string;
  name: string;
  description: string;
  enabled: boolean;
  metric_type: string;
  operator: string;
  threshold: number;
  target_match: string;
  severity: string;
  cooldown_seconds: number;
  remediation_type: string;
  remediation_script_body?: string;
  remediation_shell: string;
  remediation_target?: string;
}

interface MonitorAlert {
  id: string;
  org_id: string;
  org_name?: string;
  agent_id: string;
  agent_hostname: string;
  agent_online: boolean;
  rule_id?: string;
  rule_name: string;
  severity: string;
  status: string;
  metric_type: string;
  metric_value: string;
  message: string;
  remediation_status: string;
  remediation_job_id?: string;
  triggered_at: string;
  last_seen_at: string;
}

const EMPTY_RULE: Omit<MonitorRule, 'id'> = {
  name: '',
  description: '',
  enabled: true,
  metric_type: 'cpu_pct',
  operator: 'gt',
  threshold: 90,
  target_match: '',
  severity: 'warning',
  cooldown_seconds: 300,
  remediation_type: 'none',
  remediation_script_body: '',
  remediation_shell: 'powershell',
  remediation_target: '',
  org_id: '',
  group_id: '',
};

interface ExternalInventoryAsset {
  id: string;
  org_id: string;
  org_name?: string;
  agent_id?: string;
  agent_hostname?: string;
  source: 'glpi' | 'ocs' | string;
  device_id: string;
  hostname: string;
  domain?: string;
  user_name?: string;
  agent_version?: string;
  manufacturer?: string;
  model?: string;
  serial_number?: string;
  bios_version?: string;
  os_name?: string;
  os_version?: string;
  cpu_name?: string;
  ram_mb: number;
  ip_addresses: string[];
  mac_addresses: string[];
  monitor_count: number;
  memory_count: number;
  storage_count: number;
  printer_count: number;
  battery_count: number;
  usb_count: number;
  video_count: number;
  vm_count: number;
  software_count: number;
  updated_at: string;
  details?: {
    monitors?: { caption?: string; manufacturer?: string; serial?: string }[];
    memories?: { slot?: string; capacity_mb?: number; type?: string; speed_mhz?: number; serial?: string }[];
    storages?: { name?: string; model?: string; serial?: string; interface?: string; size_mb?: number }[];
    printers?: { name?: string; port?: string; driver?: string; network?: boolean }[];
    batteries?: { name?: string; manufacturer?: string; health_pct?: number; design_capacity?: number; full_charge_capacity?: number }[];
    usb_devices?: { name?: string; manufacturer?: string; vendor_id?: string; product_id?: string }[];
    videos?: { name?: string; chipset?: string; memory_mb?: number; resolution?: string }[];
    virtual_machines?: { name?: string; vm_type?: string; status?: string; vcpu?: number; memory_mb?: number }[];
    software?: { name: string; version?: string; publisher?: string }[];
  };
}

export function InventoryMonitoringView() {
  const { agents, orgs, groups, selectedAgentIds, openJobInDrawer, notify } = useConsole();
  const { t } = useI18n();

  const [overview, setOverview] = useState<InventoryOverview | null>(null);
  const [rules, setRules] = useState<MonitorRule[]>([]);
  const [alerts, setAlerts] = useState<MonitorAlert[]>([]);
  const [extAssets, setExtAssets] = useState<ExternalInventoryAsset[]>([]);
  const [extDetail, setExtDetail] = useState<ExternalInventoryAsset | null>(null);
  const [extDetailOpen, setExtDetailOpen] = useState(false);
  const [busy, setBusy] = useState(false);

  const [invSearch, setInvSearch] = useState('');
  const [alertStatus, setAlertStatus] = useState('active');
  const [alertSeverity, setAlertSeverity] = useState('all');

  const [detailOpen, setDetailOpen] = useState(false);
  const [detailData, setDetailData] = useState<{
    inventory: AgentInventoryDetail;
    alerts: MonitorAlert[];
  } | null>(null);
  const [detailSwSearch, setDetailSwSearch] = useState('');

  const [ruleModalOpen, setRuleModalOpen] = useState(false);
  const [editingRuleId, setEditingRuleId] = useState<string | null>(null);
  const [ruleForm, setRuleForm] = useState<Omit<MonitorRule, 'id'>>(EMPTY_RULE);

  const loadAll = useCallback(async () => {
    setBusy(true);
    try {
      const qs = new URLSearchParams();
      if (alertStatus && alertStatus !== 'all') qs.set('status', alertStatus);
      if (alertSeverity && alertSeverity !== 'all') qs.set('severity', alertSeverity);
      const [ov, rl, al, ext] = await Promise.all([
        apiJSON<InventoryOverview>('/api/v1/inventory/overview').catch(() => null),
        apiJSON<MonitorRule[]>('/api/v1/monitors/rules').catch(() => []),
        apiJSON<MonitorAlert[]>(`/api/v1/monitors/alerts?${qs.toString()}`).catch(() => []),
        apiJSON<{ assets: ExternalInventoryAsset[] }>('/api/v1/inventory/external').catch(() => ({ assets: [] })),
      ]);
      if (ov) setOverview(ov);
      setRules(rl || []);
      setAlerts(al || []);
      setExtAssets(ext?.assets || []);
    } finally {
      setBusy(false);
    }
  }, [alertStatus, alertSeverity]);

  useEffect(() => {
    void loadAll();
  }, [loadAll]);

  const handleScanFleet = async (agentIds?: string[]) => {
    const ids =
      agentIds && agentIds.length > 0
        ? agentIds
        : selectedAgentIds.length > 0
          ? selectedAgentIds
          : agents.filter((a) => a.online).map((a) => a.id);
    if (ids.length === 0) {
      notify('warning', 'No online endpoints', 'Select or connect at least one endpoint to scan.');
      return;
    }
    try {
      const res = await apiJSON<{ jobs: Job[] }>('/api/v1/inventory/scan', {
        method: 'POST',
        body: JSON.stringify({
          agent_ids: ids,
          include_software: true,
          include_services: true,
          include_events: true,
        }),
      });
      notify('success', 'Asset inventory scan dispatched', `${res.jobs?.length ?? 0} job(s) queued`);
      if (res.jobs?.[0]) openJobInDrawer(res.jobs[0]);
    } catch (ex) {
      notify('error', 'Inventory scan failed', ex instanceof Error ? ex.message : String(ex));
    }
  };

  const openAgentDetail = async (agentId: string) => {
    try {
      const data = await apiJSON<{ inventory: AgentInventoryDetail; alerts: MonitorAlert[] }>(
        `/api/v1/agents/${encodeURIComponent(agentId)}/inventory`,
      );
      setDetailData(data);
      setDetailSwSearch('');
      setDetailOpen(true);
    } catch (ex) {
      notify('error', 'Failed to load endpoint inventory', ex instanceof Error ? ex.message : String(ex));
    }
  };

  const handleAlertAction = async (id: string, action: 'acknowledge' | 'resolve' | 'remediate') => {
    try {
      const res = await apiJSON<{ job_id?: string }>(
        `/api/v1/monitors/alerts/${encodeURIComponent(id)}/${action}`,
        { method: 'POST' },
      );
      notify(
        'success',
        `Alert ${action}d`,
        res.job_id ? `Remediation job ${res.job_id.slice(0, 8)}` : undefined,
      );
      await loadAll();
    } catch (ex) {
      notify('error', `Alert ${action} failed`, ex instanceof Error ? ex.message : String(ex));
    }
  };

  const openCreateRule = () => {
    setEditingRuleId(null);
    setRuleForm(EMPTY_RULE);
    setRuleModalOpen(true);
  };

  const openEditRule = (r: MonitorRule) => {
    setEditingRuleId(r.id);
    setRuleForm({
      name: r.name,
      description: r.description || '',
      enabled: r.enabled,
      metric_type: r.metric_type,
      operator: r.operator || 'gt',
      threshold: r.threshold ?? 0,
      target_match: r.target_match || '',
      severity: r.severity || 'warning',
      cooldown_seconds: r.cooldown_seconds || 300,
      remediation_type: r.remediation_type || 'none',
      remediation_script_body: r.remediation_script_body || '',
      remediation_shell: r.remediation_shell || 'powershell',
      remediation_target: r.remediation_target || '',
      org_id: r.org_id || '',
      group_id: r.group_id || '',
    });
    setRuleModalOpen(true);
  };

  const handleSaveRule = async () => {
    if (!ruleForm.name.trim()) {
      notify('warning', 'Rule name required');
      return;
    }
    try {
      const url = editingRuleId
        ? `/api/v1/monitors/rules/${encodeURIComponent(editingRuleId)}`
        : '/api/v1/monitors/rules';
      await apiJSON(url, {
        method: editingRuleId ? 'PUT' : 'POST',
        body: JSON.stringify(ruleForm),
      });
      notify('success', editingRuleId ? 'Monitor rule updated' : 'Monitor rule created', ruleForm.name);
      setRuleModalOpen(false);
      await loadAll();
    } catch (ex) {
      notify('error', 'Save rule failed', ex instanceof Error ? ex.message : String(ex));
    }
  };

  const handleDeleteRule = async (r: MonitorRule) => {
    if (!window.confirm(`Delete monitor rule "${r.name}"?`)) return;
    try {
      await apiJSON(`/api/v1/monitors/rules/${encodeURIComponent(r.id)}`, { method: 'DELETE' });
      notify('success', 'Rule deleted', r.name);
      await loadAll();
    } catch (ex) {
      notify('error', 'Delete failed', ex instanceof Error ? ex.message : String(ex));
    }
  };

  const filteredEndpoints = useMemo(() => {
    const list = overview?.endpoints ?? [];
    const q = invSearch.trim().toLowerCase();
    if (!q) return list;
    return list.filter(
      (e) =>
        e.agent_hostname.toLowerCase().includes(q) ||
        (e.org_name || '').toLowerCase().includes(q) ||
        (e.model || '').toLowerCase().includes(q) ||
        (e.domain_name || '').toLowerCase().includes(q) ||
        (e.serial_number || '').toLowerCase().includes(q),
    );
  }, [overview, invSearch]);

  const filteredDetailSoftware = useMemo(() => {
    const sw = detailData?.inventory.software ?? [];
    const q = detailSwSearch.trim().toLowerCase();
    if (!q) return sw.slice(0, 150);
    return sw
      .filter(
        (s) =>
          s.name.toLowerCase().includes(q) ||
          (s.publisher || '').toLowerCase().includes(q) ||
          (s.version || '').toLowerCase().includes(q),
      )
      .slice(0, 150);
  }, [detailData, detailSwSearch]);

  return (
    <div>
      <div className="rmm-page-header">
        <div>
          <h1 className="rmm-page-title">{t('monitor.title')}</h1>
          <p className="rmm-page-subtitle">{t('monitor.subtitle')}</p>
        </div>
        <div className="rmm-row">
          <Button kind="primary" size="md" renderIcon={SearchIcon} onClick={() => void handleScanFleet()}>
            {selectedAgentIds.length > 0 ? `Scan Selected (${selectedAgentIds.length})` : 'Scan Online Fleet'}
          </Button>
          <Button kind="secondary" size="md" renderIcon={Add} onClick={openCreateRule}>
            New Monitor Rule
          </Button>
          <Button kind="ghost" size="md" renderIcon={Renew} disabled={busy} onClick={() => void loadAll()}>
            Refresh
          </Button>
        </div>
      </div>

      <div className="rmm-kpi-grid">
        <Tile className="rmm-kpi-tile rmm-kpi-tile--accent">
          <div className="rmm-kpi-label">Fleet Scanned / Online</div>
          <div className="rmm-kpi-value">
            {overview?.scanned_hosts ?? 0} / {overview?.total_hosts ?? agents.length}
          </div>
          <div className="rmm-kpi-sub">{overview?.online_hosts ?? 0} currently online</div>
        </Tile>
        <Tile className="rmm-kpi-tile rmm-kpi-tile--success">
          <div className="rmm-kpi-label">Defender Healthy</div>
          <div className="rmm-kpi-value">{overview?.defender_healthy_hosts ?? 0}</div>
          <div className="rmm-kpi-sub">{overview?.bitlocker_encrypted_hosts ?? 0} BitLocker encrypted</div>
        </Tile>
        <Tile className="rmm-kpi-tile">
          <div className="rmm-kpi-label">Low Disk Hosts</div>
          <div className="rmm-kpi-value">{overview?.low_disk_hosts ?? 0}</div>
          <div className="rmm-kpi-sub">{overview?.domain_or_entra_hosts ?? 0} Domain / Entra joined</div>
        </Tile>
        <Tile className="rmm-kpi-tile">
          <div className="rmm-kpi-label">Open / Critical Alerts</div>
          <div className="rmm-kpi-value">
            {overview?.open_alerts ?? 0} / {overview?.critical_alerts ?? 0}
          </div>
          <div className="rmm-kpi-sub">{rules.filter((r) => r.enabled).length} active rules</div>
        </Tile>
      </div>

      <Tabs>
        <TabList aria-label="Inventory and monitoring tabs">
          <Tab>Asset Inventory ({filteredEndpoints.length})</Tab>
          <Tab>Alerts ({alerts.length})</Tab>
          <Tab>External Assets — GLPI / OCS ({extAssets.length})</Tab>
          <Tab>Monitor Rules ({rules.length})</Tab>
        </TabList>

        <TabPanels>
          <TabPanel>
            <TableContainer title="Endpoint Asset & Telemetry Summary">
              <div style={{ padding: '0.75rem 1rem', borderBottom: '1px solid var(--cds-border-subtle-01)' }}>
                <Search
                  id="inv-search"
                  size="sm"
                  labelText="Filter endpoints"
                  placeholder="Search hostname, organization, model, domain, or serial…"
                  value={invSearch}
                  onChange={(e) => setInvSearch(e.target.value)}
                />
              </div>
              <Table size="sm">
                <TableHead>
                  <TableRow>
                    <TableHeader>Hostname</TableHeader>
                    <TableHeader>Hardware / Domain</TableHeader>
                    <TableHeader>Live CPU / RAM / Free Disk</TableHeader>
                    <TableHeader>Security Posture</TableHeader>
                    <TableHeader>Inventory</TableHeader>
                    <TableHeader>Actions</TableHeader>
                  </TableRow>
                </TableHead>
                <TableBody>
                  {filteredEndpoints.length === 0 ? (
                    <TableRow>
                      <TableCell colSpan={6}>No endpoints matched.</TableCell>
                    </TableRow>
                  ) : (
                    filteredEndpoints.map((ep) => (
                      <TableRow key={ep.agent_id}>
                        <TableCell>
                          <div style={{ display: 'flex', alignItems: 'center', gap: '0.4rem', fontWeight: 600 }}>
                            <span>{ep.agent_hostname}</span>
                            {ep.bitlocker_encrypted && (
                              <DiskEncryptionBadge compact title="BitLocker / Disk Encryption enabled" />
                            )}
                          </div>
                          <div style={{ fontSize: '0.75rem', color: 'var(--cds-text-secondary)' }}>
                            {ep.org_name || 'Default'} ·{' '}
                            <Tag size="sm" type={ep.agent_online ? 'green' : 'red'}>
                              {ep.agent_online ? 'Online' : 'Offline'}
                            </Tag>
                          </div>
                        </TableCell>
                        <TableCell>
                          <div>{[ep.manufacturer, ep.model].filter(Boolean).join(' ') || '-'}</div>
                          <div style={{ fontSize: '0.75rem', color: 'var(--cds-text-secondary)' }}>
                            {ep.domain_name || 'WORKGROUP'}{' '}
                            {ep.domain_joined && <Tag size="sm" type="blue">AD</Tag>}
                            {ep.entra_joined && <Tag size="sm" type="teal">Entra</Tag>}
                          </div>
                        </TableCell>
                        <TableCell className="rmm-mono">
                          {ep.live_telemetry
                            ? `CPU ${(ep.live_telemetry.cpu_percent ?? 0).toFixed(0)}% · RAM ${(ep.live_telemetry.memory_percent ?? 0).toFixed(0)}%`
                            : 'No live telemetry'}
                          <div style={{ fontSize: '0.75rem', color: 'var(--cds-text-secondary)' }}>
                            Min Free Disk: {ep.has_inventory ? `${ep.lowest_disk_free_pct.toFixed(1)}%` : '-'}
                          </div>
                        </TableCell>
                        <TableCell>
                          <div className="rmm-row" style={{ gap: '0.25rem', flexWrap: 'wrap' }}>
                            {ep.has_inventory ? (() => {
                              const hasDev = !ep.bitlocker_encrypted || !ep.defender_enabled || !ep.realtime_protection || !ep.tpm_ready || !ep.secure_boot;
                              if (!hasDev && ep.open_alert_count === 0) {
                                return <span style={{ fontSize: '0.75rem', color: 'var(--cds-text-secondary)' }}>—</span>;
                              }
                              return (
                                <>
                                  {!ep.bitlocker_encrypted && (
                                    <Tag size="sm" type="warm-gray">Unencrypted</Tag>
                                  )}
                                  {!ep.defender_enabled && (
                                    <Tag size="sm" type="red">Defender Off</Tag>
                                  )}
                                  {!ep.realtime_protection && (
                                    <Tag size="sm" type="red">Realtime AV Off</Tag>
                                  )}
                                  {!ep.tpm_ready && (
                                    <Tag size="sm" type="warm-gray">No TPM</Tag>
                                  )}
                                  {!ep.secure_boot && (
                                    <Tag size="sm" type="warm-gray">Secure Boot Off</Tag>
                                  )}
                                </>
                              );
                            })() : (
                              <span style={{ fontSize: '0.75rem', color: 'var(--cds-text-secondary)' }}>—</span>
                            )}
                            {ep.open_alert_count > 0 && (
                              <Tag size="sm" type="red">
                                {ep.open_alert_count} alert(s)
                              </Tag>
                            )}
                          </div>
                        </TableCell>
                        <TableCell>
                          <div>
                            {ep.software_count} apps · {ep.disk_count} disks
                          </div>
                          <div style={{ fontSize: '0.75rem', color: 'var(--cds-text-secondary)' }}>
                            {ep.collected_at ? formatRelativeTime(ep.collected_at) : 'Not scanned'}
                          </div>
                        </TableCell>
                        <TableCell>
                          <div className="rmm-row" style={{ gap: '0.25rem' }}>
                            <Button
                              kind="ghost"
                              size="sm"
                              renderIcon={View}
                              onClick={() => void openAgentDetail(ep.agent_id)}
                            >
                              Inspect
                            </Button>
                            <Button
                              kind="ghost"
                              size="sm"
                              renderIcon={Renew}
                              disabled={!ep.agent_online}
                              onClick={() => void handleScanFleet([ep.agent_id])}
                            >
                              Scan
                            </Button>
                          </div>
                        </TableCell>
                      </TableRow>
                    ))
                  )}
                </TableBody>
              </Table>
            </TableContainer>
          </TabPanel>

          <TabPanel>
            <TableContainer title="Monitoring Alerts">
              <div className="rmm-row" style={{ padding: '0.75rem 1rem', borderBottom: '1px solid var(--cds-border-subtle-01)' }}>
                <Select
                  id="alert-status-filter"
                  labelText="Status"
                  size="sm"
                  value={alertStatus}
                  onChange={(e) => setAlertStatus(e.target.value)}
                >
                  <SelectItem value="active" text="Active (Open + Acknowledged)" />
                  <SelectItem value="open" text="Open Only" />
                  <SelectItem value="acknowledged" text="Acknowledged" />
                  <SelectItem value="resolved" text="Resolved" />
                  <SelectItem value="all" text="All Alerts" />
                </Select>
                <Select
                  id="alert-sev-filter"
                  labelText="Severity"
                  size="sm"
                  value={alertSeverity}
                  onChange={(e) => setAlertSeverity(e.target.value)}
                >
                  <SelectItem value="all" text="All Severities" />
                  <SelectItem value="critical" text="Critical" />
                  <SelectItem value="warning" text="Warning" />
                  <SelectItem value="info" text="Info" />
                </Select>
              </div>
              <Table size="sm">
                <TableHead>
                  <TableRow>
                    <TableHeader>Severity</TableHeader>
                    <TableHeader>Endpoint &amp; Rule</TableHeader>
                    <TableHeader>Message / Value</TableHeader>
                    <TableHeader>Status</TableHeader>
                    <TableHeader>Last Seen</TableHeader>
                    <TableHeader>Actions</TableHeader>
                  </TableRow>
                </TableHead>
                <TableBody>
                  {alerts.length === 0 ? (
                    <TableRow>
                      <TableCell colSpan={6}>No alerts match the current filter.</TableCell>
                    </TableRow>
                  ) : (
                    alerts.map((al) => (
                      <TableRow key={al.id}>
                        <TableCell>
                          <Tag
                            size="sm"
                            type={
                              al.severity === 'critical'
                                ? 'red'
                                : al.severity === 'warning'
                                  ? 'warm-gray'
                                  : 'blue'
                            }
                          >
                            {al.severity}
                          </Tag>
                        </TableCell>
                        <TableCell>
                          <div style={{ fontWeight: 600 }}>{al.agent_hostname}</div>
                          <div style={{ fontSize: '0.75rem', color: 'var(--cds-text-secondary)' }}>
                            {al.rule_name} ({al.metric_type})
                          </div>
                        </TableCell>
                        <TableCell>
                          <div>{al.message}</div>
                          <div className="rmm-mono" style={{ fontSize: '0.75rem', color: 'var(--cds-text-secondary)' }}>
                            Value: {al.metric_value}
                          </div>
                        </TableCell>
                        <TableCell>
                          <Tag
                            size="sm"
                            type={
                              al.status === 'resolved'
                                ? 'green'
                                : al.status === 'acknowledged'
                                  ? 'blue'
                                  : 'red'
                            }
                          >
                            {al.status}
                          </Tag>
                        </TableCell>
                        <TableCell>{formatRelativeTime(al.last_seen_at)}</TableCell>
                        <TableCell>
                          <div className="rmm-row" style={{ gap: '0.25rem' }}>
                            {al.status === 'open' && (
                              <Button
                                kind="ghost"
                                size="sm"
                                onClick={() => void handleAlertAction(al.id, 'acknowledge')}
                              >
                                Ack
                              </Button>
                            )}
                            {al.status !== 'resolved' && (
                              <Button
                                kind="ghost"
                                size="sm"
                                renderIcon={Checkmark}
                                onClick={() => void handleAlertAction(al.id, 'resolve')}
                              >
                                Resolve
                              </Button>
                            )}
                            <Button
                              kind="ghost"
                              size="sm"
                              renderIcon={Play}
                              onClick={() => void handleAlertAction(al.id, 'remediate')}
                            >
                              Remediate
                            </Button>
                          </div>
                        </TableCell>
                      </TableRow>
                    ))
                  )}
                </TableBody>
              </Table>
            </TableContainer>
          </TabPanel>

          <TabPanel>
            <TableContainer title="External Asset Inventory (GLPI-Agent JSON & OCS-Inventory XML)">
              <div style={{ padding: '0.75rem 1rem', borderBottom: '1px solid var(--cds-border-subtle-01)', fontSize: '0.8125rem', color: 'var(--cds-text-secondary)' }}>
                Ingest endpoints: <code className="rmm-mono">POST /api/v1/inventory/ingest/glpi/&lt;enrollment-token&gt;</code> ·{' '}
                <code className="rmm-mono">POST /ocsinventory/&lt;enrollment-token&gt;</code> (supports plain, gzip, and zlib)
              </div>
              <Table size="sm">
                <TableHead>
                  <TableRow>
                    <TableHeader>Hostname</TableHeader>
                    <TableHeader>Source</TableHeader>
                    <TableHeader>Hardware / Serial</TableHeader>
                    <TableHeader>OS / RAM</TableHeader>
                    <TableHeader>Peripherals</TableHeader>
                    <TableHeader>Linked Agent</TableHeader>
                    <TableHeader>Actions</TableHeader>
                  </TableRow>
                </TableHead>
                <TableBody>
                  {extAssets.length === 0 ? (
                    <TableRow>
                      <TableCell colSpan={7}>No external GLPI or OCS assets ingested yet.</TableCell>
                    </TableRow>
                  ) : (
                    extAssets.map((a) => (
                      <TableRow key={a.id}>
                        <TableCell>
                          <div style={{ fontWeight: 600 }}>{a.hostname}</div>
                          <div style={{ fontSize: '0.75rem', color: 'var(--cds-text-secondary)' }}>
                            {a.org_name || a.domain || a.device_id}
                          </div>
                        </TableCell>
                        <TableCell>
                          <Tag size="sm" type={a.source === 'glpi' ? 'blue' : 'purple'}>
                            {a.source.toUpperCase()}
                          </Tag>
                        </TableCell>
                        <TableCell>
                          <div>{[a.manufacturer, a.model].filter(Boolean).join(' ') || '-'}</div>
                          <div className="rmm-mono" style={{ fontSize: '0.75rem', color: 'var(--cds-text-secondary)' }}>
                            {a.serial_number || 'no serial'}
                          </div>
                        </TableCell>
                        <TableCell>
                          <div>{[a.os_name, a.os_version].filter(Boolean).join(' ') || '-'}</div>
                          <div style={{ fontSize: '0.75rem', color: 'var(--cds-text-secondary)' }}>
                            {a.ram_mb ? `${(a.ram_mb / 1024).toFixed(1)} GiB` : '-'}
                          </div>
                        </TableCell>
                        <TableCell style={{ fontSize: '0.75rem' }}>
                          {a.monitor_count} mon · {a.memory_count} DIMM · {a.storage_count} disk · {a.printer_count} prn · {a.software_count} sw
                        </TableCell>
                        <TableCell>
                          {a.agent_id ? (
                            <Tag size="sm" type="green">{a.agent_hostname || 'Linked'}</Tag>
                          ) : (
                            <Tag size="sm" type="cool-gray">External only</Tag>
                          )}
                        </TableCell>
                        <TableCell>
                          <div className="rmm-row" style={{ gap: '0.25rem' }}>
                            <Button
                              kind="ghost"
                              size="sm"
                              onClick={() => {
                                void apiJSON<ExternalInventoryAsset>(`/api/v1/inventory/external/${encodeURIComponent(a.id)}`)
                                  .then((det) => {
                                    setExtDetail(det);
                                    setExtDetailOpen(true);
                                  })
                                  .catch((ex) => notify('error', 'Failed to load asset detail', ex instanceof Error ? ex.message : String(ex)));
                              }}
                            >
                              Inspect
                            </Button>
                            <Button
                              kind="danger--ghost"
                              size="sm"
                              renderIcon={TrashCan}
                              onClick={() => {
                                void apiJSON(`/api/v1/inventory/external/${encodeURIComponent(a.id)}`, { method: 'DELETE' })
                                  .then(() => {
                                    notify('success', 'External asset deleted', a.hostname);
                                    return loadAll();
                                  })
                                  .catch((ex) => notify('error', 'Delete failed', ex instanceof Error ? ex.message : String(ex)));
                              }}
                            >
                              Delete
                            </Button>
                          </div>
                        </TableCell>
                      </TableRow>
                    ))
                  )}
                </TableBody>
              </Table>
            </TableContainer>
          </TabPanel>

          <TabPanel>
            <TableContainer title="Monitoring & Auto-Remediation Rules">
              <Table size="sm">
                <TableHead>
                  <TableRow>
                    <TableHeader>Rule Name</TableHeader>
                    <TableHeader>Condition</TableHeader>
                    <TableHeader>Severity</TableHeader>
                    <TableHeader>Remediation</TableHeader>
                    <TableHeader>State</TableHeader>
                    <TableHeader>Actions</TableHeader>
                  </TableRow>
                </TableHead>
                <TableBody>
                  {rules.length === 0 ? (
                    <TableRow>
                      <TableCell colSpan={6}>No monitoring rules configured yet.</TableCell>
                    </TableRow>
                  ) : (
                    rules.map((r) => (
                      <TableRow key={r.id}>
                        <TableCell>
                          <div style={{ fontWeight: 600 }}>{r.name}</div>
                          <div style={{ fontSize: '0.75rem', color: 'var(--cds-text-secondary)' }}>
                            {r.description || r.org_name || r.group_name || 'All endpoints'}
                          </div>
                        </TableCell>
                        <TableCell className="rmm-mono">
                          {r.metric_type} {r.operator} {r.target_match || r.threshold}
                        </TableCell>
                        <TableCell>
                          <Tag size="sm" type={r.severity === 'critical' ? 'red' : r.severity === 'warning' ? 'warm-gray' : 'blue'}>
                            {r.severity}
                          </Tag>
                        </TableCell>
                        <TableCell>{r.remediation_type === 'none' ? 'Alert only' : `${r.remediation_type} (${r.remediation_target || r.remediation_shell})`}</TableCell>
                        <TableCell>
                          <Tag size="sm" type={r.enabled ? 'green' : 'cool-gray'}>
                            {r.enabled ? 'Enabled' : 'Disabled'}
                          </Tag>
                        </TableCell>
                        <TableCell>
                          <div className="rmm-row" style={{ gap: '0.25rem' }}>
                            <Button kind="ghost" size="sm" renderIcon={Edit} onClick={() => openEditRule(r)}>
                              Edit
                            </Button>
                            <Button kind="danger--ghost" size="sm" renderIcon={TrashCan} onClick={() => void handleDeleteRule(r)}>
                              Delete
                            </Button>
                          </div>
                        </TableCell>
                      </TableRow>
                    ))
                  )}
                </TableBody>
              </Table>
            </TableContainer>
          </TabPanel>
        </TabPanels>
      </Tabs>

      <Modal
        open={extDetailOpen}
        size="lg"
        passiveModal
        modalHeading={extDetail ? `External Asset (${extDetail.source.toUpperCase()}) — ${extDetail.hostname}` : 'External Asset'}
        onRequestClose={() => setExtDetailOpen(false)}
      >
        {extDetail && (
          <Stack gap={4}>
            <div className="rmm-grid-2" style={{ fontSize: '0.8125rem' }}>
              <div><strong>Hardware:</strong> {[extDetail.manufacturer, extDetail.model].filter(Boolean).join(' ') || '-'}</div>
              <div><strong>Serial:</strong> <span className="rmm-mono">{extDetail.serial_number || '-'}</span></div>
              <div><strong>OS:</strong> {[extDetail.os_name, extDetail.os_version].filter(Boolean).join(' ') || '-'}</div>
              <div><strong>CPU:</strong> {extDetail.cpu_name || '-'}</div>
              <div><strong>BIOS:</strong> {extDetail.bios_version || '-'}</div>
              <div><strong>Agent:</strong> {extDetail.agent_version || extDetail.source.toUpperCase()}</div>
            </div>
            {(extDetail.details?.monitors?.length ?? 0) > 0 && (
              <div>
                <h4 style={{ marginBottom: '0.25rem' }}>Monitors ({extDetail.details?.monitors?.length})</h4>
                <pre className="rmm-drawer-pre rmm-mono" style={{ maxHeight: '140px' }}>
                  {extDetail.details?.monitors?.map((m) => `${m.manufacturer || ''} ${m.caption || ''} · SN: ${m.serial || '-'}`).join('\n')}
                </pre>
              </div>
            )}
            {(extDetail.details?.memories?.length ?? 0) > 0 && (
              <div>
                <h4 style={{ marginBottom: '0.25rem' }}>Memory Modules ({extDetail.details?.memories?.length})</h4>
                <pre className="rmm-drawer-pre rmm-mono" style={{ maxHeight: '140px' }}>
                  {extDetail.details?.memories?.map((m) => `${m.slot || 'DIMM'} · ${m.capacity_mb || 0} MiB ${m.type || ''} @ ${m.speed_mhz || 0} MHz · SN: ${m.serial || '-'}`).join('\n')}
                </pre>
              </div>
            )}
            {(extDetail.details?.storages?.length ?? 0) > 0 && (
              <div>
                <h4 style={{ marginBottom: '0.25rem' }}>Physical Storage ({extDetail.details?.storages?.length})</h4>
                <pre className="rmm-drawer-pre rmm-mono" style={{ maxHeight: '140px' }}>
                  {extDetail.details?.storages?.map((s) => `${s.model || s.name || 'disk'} (${s.interface || '-'}) · ${s.size_mb || 0} MiB · SN: ${s.serial || '-'}`).join('\n')}
                </pre>
              </div>
            )}
            {(extDetail.details?.batteries?.length ?? 0) > 0 && (
              <div>
                <h4 style={{ marginBottom: '0.25rem' }}>Batteries ({extDetail.details?.batteries?.length})</h4>
                <pre className="rmm-drawer-pre rmm-mono" style={{ maxHeight: '120px' }}>
                  {extDetail.details?.batteries?.map((b) => `${b.name || 'Battery'} · Health: ${b.health_pct ?? 0}% (${b.full_charge_capacity ?? 0}/${b.design_capacity ?? 0})`).join('\n')}
                </pre>
              </div>
            )}
            {(extDetail.details?.printers?.length ?? 0) > 0 && (
              <div>
                <h4 style={{ marginBottom: '0.25rem' }}>Printers ({extDetail.details?.printers?.length})</h4>
                <pre className="rmm-drawer-pre rmm-mono" style={{ maxHeight: '140px' }}>
                  {extDetail.details?.printers?.map((p) => `${p.name || ''} · ${p.port || '-'} · ${p.driver || ''}`).join('\n')}
                </pre>
              </div>
            )}
            {(extDetail.details?.software?.length ?? 0) > 0 && (
              <div>
                <h4 style={{ marginBottom: '0.25rem' }}>Software ({extDetail.details?.software?.length})</h4>
                <pre className="rmm-drawer-pre rmm-mono" style={{ maxHeight: '180px' }}>
                  {extDetail.details?.software?.slice(0, 200).map((s) => `${s.name} ${s.version || ''} (${s.publisher || '-'})`).join('\n')}
                </pre>
              </div>
            )}
          </Stack>
        )}
      </Modal>

      <Modal
        open={detailOpen}
        size="lg"
        passiveModal
        modalHeading={
          detailData
            ? `Endpoint Inventory — ${detailData.inventory.agent_hostname}`
            : 'Endpoint Inventory'
        }
        onRequestClose={() => setDetailOpen(false)}
      >
        {detailData && (
          <Tabs>
            <TabList aria-label="Endpoint inventory details">
              <Tab>Hardware &amp; Security</Tab>
              <Tab>Disks ({detailData.inventory.disks?.length ?? 0})</Tab>
              <Tab>Software ({detailData.inventory.software?.length ?? 0})</Tab>
              <Tab>Events ({detailData.inventory.recent_events?.length ?? 0})</Tab>
            </TabList>
            <TabPanels>
              <TabPanel>
                <div className="rmm-grid-2">
                  <Tile>
                    <h4 className="rmm-section-title">Hardware</h4>
                    <div style={{ fontSize: '0.875rem', lineHeight: 1.7 }}>
                      <div><strong>Model:</strong> {detailData.inventory.hardware?.manufacturer} {detailData.inventory.hardware?.model}</div>
                      <div><strong>Serial:</strong> <span className="rmm-mono">{detailData.inventory.hardware?.serial_number || '-'}</span></div>
                      <div><strong>CPU:</strong> {detailData.inventory.hardware?.cpu_name} ({detailData.inventory.hardware?.cpu_cores}C/{detailData.inventory.hardware?.cpu_logical}T)</div>
                      <div><strong>OS:</strong> {detailData.inventory.hardware?.os_name} ({detailData.inventory.hardware?.os_build})</div>
                      <div><strong>Domain:</strong> {detailData.inventory.hardware?.domain_or_workgroup || '-'} ({detailData.inventory.hardware?.domain_role || 'Workstation'})</div>
                      <div><strong>IPs:</strong> <span className="rmm-mono">{(detailData.inventory.hardware?.ip_addresses || []).join(', ') || '-'}</span></div>
                    </div>
                  </Tile>
                  <Tile>
                    <h4 className="rmm-section-title">Security Posture</h4>
                    {(() => {
                      const sec = detailData.inventory.security;
                      const warnings: { label: string; kind: 'red' | 'warm-gray' }[] = [];
                      if (!sec?.defender_enabled) warnings.push({ label: 'Defender Off', kind: 'red' });
                      if (!sec?.realtime_protection) warnings.push({ label: 'Realtime AV Off', kind: 'red' });
                      if (!sec?.uac_enabled) warnings.push({ label: 'UAC Disabled', kind: 'red' });
                      if (!sec?.tpm_ready) warnings.push({ label: 'TPM Not Ready', kind: 'warm-gray' });
                      if (!sec?.secure_boot) warnings.push({ label: 'Secure Boot Off', kind: 'warm-gray' });
                      if (!detailData.inventory.bitlocker_encrypted) {
                        warnings.push({ label: 'Disk Unencrypted', kind: 'warm-gray' });
                      }
                      return (
                        <div style={{ marginBottom: '0.75rem' }}>
                          {warnings.length > 0 ? (
                            <div className="rmm-row" style={{ flexWrap: 'wrap', gap: '0.375rem' }}>
                              {warnings.map((w) => (
                                <Tag key={w.label} type={w.kind}>
                                  ⚠ {w.label}
                                </Tag>
                              ))}
                            </div>
                          ) : (
                            <div style={{ fontSize: '0.8125rem', color: 'var(--cds-text-secondary)' }}>
                              No deviations from sane defaults (Defender, Realtime AV, TPM, Secure Boot, UAC).
                            </div>
                          )}
                        </div>
                      );
                    })()}
                    <div style={{ fontSize: '0.8125rem' }}>
                      <strong>Local Administrators:</strong>{' '}
                      <span className="rmm-mono">{(detailData.inventory.security?.local_admins || []).join(', ') || '-'}</span>
                    </div>
                  </Tile>
                </div>
              </TabPanel>
              <TabPanel>
                <Table size="sm">
                  <TableHead>
                    <TableRow>
                      <TableHeader>Volume</TableHeader>
                      <TableHeader>FS</TableHeader>
                      <TableHeader>Free / Total</TableHeader>
                      <TableHeader>BitLocker</TableHeader>
                    </TableRow>
                  </TableHead>
                  <TableBody>
                    {(detailData.inventory.disks || []).map((d) => (
                      <TableRow key={d.device_id}>
                        <TableCell className="rmm-mono">{d.device_id} {d.volume_name}</TableCell>
                        <TableCell>{d.file_system || '-'}</TableCell>
                        <TableCell className="rmm-mono">
                          {d.free_gb.toFixed(1)} GB / {d.total_gb.toFixed(1)} GB ({d.free_percent.toFixed(1)}% free)
                        </TableCell>
                        <TableCell>
                          {/fullyencrypted|encryptioninprogress|on\b/i.test(d.bitlocker_status || '') || /on\b/i.test(d.bitlocker_protection || '') ? (
                            <DiskEncryptionBadge label={d.bitlocker_status || 'Encrypted'} title={`BitLocker: ${d.bitlocker_status || 'Encrypted'}`} />
                          ) : (
                            d.bitlocker_status || '-'
                          )}
                        </TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              </TabPanel>
              <TabPanel>
                <Search
                  id="detail-sw-search"
                  size="sm"
                  labelText="Filter software"
                  placeholder="Filter installed applications…"
                  value={detailSwSearch}
                  onChange={(e) => setDetailSwSearch(e.target.value)}
                  style={{ marginBottom: '0.75rem' }}
                />
                <Table size="sm">
                  <TableHead>
                    <TableRow>
                      <TableHeader>Application</TableHeader>
                      <TableHeader>Version</TableHeader>
                      <TableHeader>Publisher</TableHeader>
                    </TableRow>
                  </TableHead>
                  <TableBody>
                    {filteredDetailSoftware.map((sw, idx) => (
                      <TableRow key={`${sw.name}-${idx}`}>
                        <TableCell>{sw.name}</TableCell>
                        <TableCell className="rmm-mono">{sw.version || '-'}</TableCell>
                        <TableCell>{sw.publisher || '-'}</TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              </TabPanel>
              <TabPanel>
                <Table size="sm">
                  <TableHead>
                    <TableRow>
                      <TableHeader>Log / ID</TableHeader>
                      <TableHeader>Source</TableHeader>
                      <TableHeader>Message</TableHeader>
                      <TableHeader>Time</TableHeader>
                    </TableRow>
                  </TableHead>
                  <TableBody>
                    {(detailData.inventory.recent_events || []).slice(0, 60).map((ev, idx) => (
                      <TableRow key={`${ev.log_name}-${ev.event_id}-${idx}`}>
                        <TableCell className="rmm-mono">{ev.log_name} #{ev.event_id}</TableCell>
                        <TableCell>{ev.source}</TableCell>
                        <TableCell style={{ maxWidth: '340px', whiteSpace: 'normal' }}>{ev.message}</TableCell>
                        <TableCell>{formatRelativeTime(ev.time_created)}</TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              </TabPanel>
            </TabPanels>
          </Tabs>
        )}
      </Modal>

      <Modal
        open={ruleModalOpen}
        modalHeading={editingRuleId ? 'Edit Monitor Rule' : 'Create Monitor Rule'}
        primaryButtonText={editingRuleId ? 'Save Changes' : 'Create Rule'}
        secondaryButtonText="Cancel"
        onRequestClose={() => setRuleModalOpen(false)}
        onRequestSubmit={() => void handleSaveRule()}
      >
        <Stack gap={4}>
          <TextInput
            id="rule-name"
            labelText="Rule Name"
            value={ruleForm.name}
            onChange={(e) => setRuleForm({ ...ruleForm, name: e.target.value })}
          />
          <TextInput
            id="rule-desc"
            labelText="Description"
            value={ruleForm.description}
            onChange={(e) => setRuleForm({ ...ruleForm, description: e.target.value })}
          />
          <div className="rmm-grid-2">
            <Select
              id="rule-metric"
              labelText="Metric Type"
              value={ruleForm.metric_type}
              onChange={(e) => setRuleForm({ ...ruleForm, metric_type: e.target.value })}
            >
              <SelectItem value="cpu_pct" text="CPU Usage (%)" />
              <SelectItem value="memory_pct" text="Memory Usage (%)" />
              <SelectItem value="disk_free_pct" text="Disk Free Space (%)" />
              <SelectItem value="service_stopped" text="Auto Service Stopped" />
              <SelectItem value="event_log" text="Event Log Match" />
              <SelectItem value="defender_disabled" text="Defender Disabled" />
              <SelectItem value="bitlocker_disabled" text="BitLocker Disabled" />
            </Select>
            <Select
              id="rule-op"
              labelText="Operator"
              value={ruleForm.operator}
              onChange={(e) => setRuleForm({ ...ruleForm, operator: e.target.value })}
            >
              <SelectItem value="gt" text="Greater than (>)" />
              <SelectItem value="lt" text="Less than (<)" />
              <SelectItem value="eq" text="Equals (=)" />
              <SelectItem value="contains" text="Contains" />
            </Select>
          </div>
          <div className="rmm-grid-2">
            <NumberInput
              id="rule-threshold"
              label="Threshold"
              value={ruleForm.threshold}
              onChange={(_, state) => setRuleForm({ ...ruleForm, threshold: Number(state.value) || 0 })}
            />
            <TextInput
              id="rule-target-match"
              labelText="Target Match (service/event filter)"
              value={ruleForm.target_match}
              onChange={(e) => setRuleForm({ ...ruleForm, target_match: e.target.value })}
            />
          </div>
          <div className="rmm-grid-2">
            <Select
              id="rule-severity"
              labelText="Severity"
              value={ruleForm.severity}
              onChange={(e) => setRuleForm({ ...ruleForm, severity: e.target.value })}
            >
              <SelectItem value="info" text="Info" />
              <SelectItem value="warning" text="Warning" />
              <SelectItem value="critical" text="Critical" />
            </Select>
            <NumberInput
              id="rule-cooldown"
              label="Cooldown (seconds)"
              min={30}
              value={ruleForm.cooldown_seconds}
              onChange={(_, state) =>
                setRuleForm({ ...ruleForm, cooldown_seconds: Number(state.value) || 300 })
              }
            />
          </div>
          <div className="rmm-grid-2">
            <Select
              id="rule-org"
              labelText="Scope Organization (optional)"
              value={ruleForm.org_id || ''}
              onChange={(e) => setRuleForm({ ...ruleForm, org_id: e.target.value })}
            >
              <SelectItem value="" text="All Organizations" />
              {orgs.map((o) => (
                <SelectItem key={o.id} value={o.id} text={o.name} />
              ))}
            </Select>
            <Select
              id="rule-group"
              labelText="Scope Computer Group (optional)"
              value={ruleForm.group_id || ''}
              onChange={(e) => setRuleForm({ ...ruleForm, group_id: e.target.value })}
            >
              <SelectItem value="" text="All Computer Groups" />
              {groups.map((g) => (
                <SelectItem key={g.id} value={g.id} text={g.name} />
              ))}
            </Select>
          </div>
          <div className="rmm-grid-2">
            <Select
              id="rule-rem-type"
              labelText="Auto-Remediation"
              value={ruleForm.remediation_type}
              onChange={(e) => setRuleForm({ ...ruleForm, remediation_type: e.target.value })}
            >
              <SelectItem value="none" text="None (Alert only)" />
              <SelectItem value="restart_service" text="Restart Windows Service" />
              <SelectItem value="script" text="Run Remediation Script" />
            </Select>
            <TextInput
              id="rule-rem-target"
              labelText="Remediation Target (e.g. service name)"
              value={ruleForm.remediation_target || ''}
              onChange={(e) => setRuleForm({ ...ruleForm, remediation_target: e.target.value })}
            />
          </div>
          {ruleForm.remediation_type === 'script' && (
            <TextArea
              id="rule-rem-body"
              labelText="Remediation PowerShell Body"
              rows={4}
              value={ruleForm.remediation_script_body || ''}
              onChange={(e) => setRuleForm({ ...ruleForm, remediation_script_body: e.target.value })}
            />
          )}
          <Toggle
            id="rule-enabled"
            labelText="Rule Enabled"
            toggled={ruleForm.enabled}
            onToggle={(checked) => setRuleForm({ ...ruleForm, enabled: checked })}
          />
        </Stack>
      </Modal>
    </div>
  );
}
