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
import { PageHelpLink } from '../components/PageHelpLink';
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
    bios_date?: string;
    asset_tag?: string;
    base_board_product?: string;
    base_board_serial?: string;
    cpu_name?: string;
    cpu_cores?: number;
    cpu_logical?: number;
    total_ram_mb?: number;
    memory_slots_total?: number;
    ip_addresses?: string[];
    domain_or_workgroup?: string;
    domain_role?: string;
    is_domain_controller?: boolean;
    os_name?: string;
    os_build?: string;
    deep_hw_collected_at?: string;
    memory_modules?: {
      device_locator?: string;
      capacity_mb: number;
      speed_mhz?: number;
      memory_type?: string;
      manufacturer?: string;
      serial_number?: string;
    }[];
    physical_disks?: {
      model: string;
      serial_number?: string;
      firmware_version?: string;
      bus_type?: string;
      media_type?: string;
      size_gb: number;
      health_status?: string;
      operational_status?: string;
    }[];
    monitors?: {
      manufacturer?: string;
      name?: string;
      serial_number?: string;
      year?: number;
      week?: number;
      active?: boolean;
    }[];
    network_adapters?: {
      description: string;
      mac_address?: string;
      ip_addresses?: string[];
      subnets?: string[];
      gateways?: string[];
      dns_servers?: string[];
      dhcp_enabled?: boolean;
      link_speed?: string;
      status?: string;
    }[];
    gpus?: {
      name: string;
      vendor?: string;
      vram_mb?: number;
      driver_version?: string;
      resolution?: string;
    }[];
    batteries?: {
      name?: string;
      manufacturer?: string;
      serial_number?: string;
      chemistry?: string;
      designed_capacity_mwh?: number;
      full_charged_mwh?: number;
      health_percent?: number;
    }[];
    printers?: {
      name: string;
      driver?: string;
      port?: string;
      network?: boolean;
      shared?: boolean;
      share_name?: string;
      status?: string;
    }[];
    usb_devices?: {
      name: string;
      manufacturer?: string;
      device_id?: string;
      vid?: string;
      pid?: string;
      pnp_class?: string;
      status?: string;
    }[];
    virtual_machines?: {
      name: string;
      id?: string;
      state?: string;
    }[];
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

export function InventoryMonitoringView() {
  const { agents, orgs, groups, selectedAgentIds, openJobInDrawer, notify } = useConsole();
  const { t } = useI18n();

  const [overview, setOverview] = useState<InventoryOverview | null>(null);
  const [rules, setRules] = useState<MonitorRule[]>([]);
  const [alerts, setAlerts] = useState<MonitorAlert[]>([]);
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
      const [ov, rl, al] = await Promise.all([
        apiJSON<InventoryOverview>('/api/v1/inventory/overview').catch(() => null),
        apiJSON<MonitorRule[]>('/api/v1/monitors/rules').catch(() => []),
        apiJSON<MonitorAlert[]>(`/api/v1/monitors/alerts?${qs.toString()}`).catch(() => []),
      ]);
      if (ov) setOverview(ov);
      setRules(rl || []);
      setAlerts(al || []);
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
      notify('warning', t('monitor.empty.no_online'), t('monitor.notify.no_online_desc'));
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
      notify('success', t('monitor.notify.scan_dispatched'), t('monitor.notify.jobs_queued', { count: res.jobs?.length ?? 0 }));
      if (res.jobs?.[0]) openJobInDrawer(res.jobs[0]);
    } catch (ex) {
      notify('error', t('monitor.notify.scan_failed'), ex instanceof Error ? ex.message : String(ex));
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
      notify('error', t('monitor.notify.load_failed'), ex instanceof Error ? ex.message : String(ex));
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
        action === 'acknowledge'
          ? t('monitor.notify.alert_acknowledged')
          : action === 'resolve'
            ? t('monitor.notify.alert_resolved')
            : t('monitor.notify.alert_remediated'),
        res.job_id
          ? t('monitor.notify.remediation_job', { id: res.job_id.slice(0, 8) })
          : undefined,
      );
      await loadAll();
    } catch (ex) {
      notify('error', t('monitor.notify.alert_action_failed'), ex instanceof Error ? ex.message : String(ex));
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
      notify('warning', t('monitor.notify.rule_name_required'));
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
      notify(
        'success',
        editingRuleId ? t('monitor.notify.rule_updated') : t('monitor.notify.rule_created'),
        ruleForm.name,
      );
      setRuleModalOpen(false);
      await loadAll();
    } catch (ex) {
      notify('error', t('monitor.notify.save_rule_failed'), ex instanceof Error ? ex.message : String(ex));
    }
  };

  const handleDeleteRule = async (r: MonitorRule) => {
    if (!window.confirm(t('monitor.confirm.delete_rule', { name: r.name }))) return;
    try {
      await apiJSON(`/api/v1/monitors/rules/${encodeURIComponent(r.id)}`, { method: 'DELETE' });
      notify('success', t('monitor.notify.rule_deleted'), r.name);
      await loadAll();
    } catch (ex) {
      notify('error', t('monitor.notify.delete_failed'), ex instanceof Error ? ex.message : String(ex));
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
          <div style={{ display: 'flex', alignItems: 'center', gap: '0.5rem', flexWrap: 'wrap' }}>
            <h1 className="rmm-page-title">{t('monitor.title')}</h1>
            <PageHelpLink viewId="monitor" />
          </div>
          <p className="rmm-page-subtitle">{t('monitor.subtitle')}</p>
        </div>
        <div className="rmm-row">
          <Button kind="primary" size="md" renderIcon={SearchIcon} onClick={() => void handleScanFleet()}>
            {selectedAgentIds.length > 0
              ? t('monitor.btn.scan_selected', { count: selectedAgentIds.length })
              : t('monitor.btn.scan_online_fleet')}
          </Button>
          <Button kind="secondary" size="md" renderIcon={Add} onClick={openCreateRule}>
            {t('monitor.btn.new_rule')}
          </Button>
          <Button kind="ghost" size="md" renderIcon={Renew} disabled={busy} onClick={() => void loadAll()}>
            {t('common.refresh')}
          </Button>
        </div>
      </div>

      <div className="rmm-kpi-grid">
        <Tile className="rmm-kpi-tile rmm-kpi-tile--accent">
          <div className="rmm-kpi-label">{t('monitor.kpi.fleet')}</div>
          <div className="rmm-kpi-value">
            {overview?.scanned_hosts ?? 0} / {overview?.total_hosts ?? agents.length}
          </div>
          <div className="rmm-kpi-sub">{t('monitor.kpi.online_now', { count: overview?.online_hosts ?? 0 })}</div>
        </Tile>
        <Tile className="rmm-kpi-tile rmm-kpi-tile--success">
          <div className="rmm-kpi-label">{t('monitor.kpi.defender')}</div>
          <div className="rmm-kpi-value">{overview?.defender_healthy_hosts ?? 0}</div>
          <div className="rmm-kpi-sub">{t('monitor.kpi.bitlocker_encrypted', { count: overview?.bitlocker_encrypted_hosts ?? 0 })}</div>
        </Tile>
        <Tile className="rmm-kpi-tile">
          <div className="rmm-kpi-label">{t('monitor.kpi.low_disk')}</div>
          <div className="rmm-kpi-value">{overview?.low_disk_hosts ?? 0}</div>
          <div className="rmm-kpi-sub">{t('monitor.kpi.domain_entra_joined', { count: overview?.domain_or_entra_hosts ?? 0 })}</div>
        </Tile>
        <Tile className="rmm-kpi-tile">
          <div className="rmm-kpi-label">{t('monitor.kpi.alerts')}</div>
          <div className="rmm-kpi-value">
            {overview?.open_alerts ?? 0} / {overview?.critical_alerts ?? 0}
          </div>
          <div className="rmm-kpi-sub">{t('monitor.kpi.active_rules', { count: rules.filter((r) => r.enabled).length })}</div>
        </Tile>
      </div>

      <Tabs>
        <TabList aria-label={t('monitor.aria.tabs')}>
          <Tab>{t('monitor.tab.asset_inventory', { count: filteredEndpoints.length })}</Tab>
          <Tab>{t('monitor.tab.alerts', { count: alerts.length })}</Tab>
          <Tab>{t('monitor.tab.rules', { count: rules.length })}</Tab>
        </TabList>

        <TabPanels>
          <TabPanel>
            <TableContainer title={t('monitor.aria.summary')}>
              <div style={{ padding: '0.75rem 1rem', borderBottom: '1px solid var(--cds-border-subtle-01)' }}>
                <Search
                  id="inv-search"
                  size="sm"
                  labelText={t('monitor.filter.endpoints')}
                  placeholder={t('monitor.filter.endpoints_ph')}
                  value={invSearch}
                  onChange={(e) => setInvSearch(e.target.value)}
                />
              </div>
              <Table size="sm">
                <TableHead>
                  <TableRow>
                    <TableHeader>{t('common.hostname')}</TableHeader>
                    <TableHeader>{t('monitor.kpi.hardware')}</TableHeader>
                    <TableHeader>{t('monitor.kpi.telemetry')}</TableHeader>
                    <TableHeader>{t('monitor.tab.posture')}</TableHeader>
                    <TableHeader>{t('monitor.tab.inventory')}</TableHeader>
                    <TableHeader>{t('common.actions')}</TableHeader>
                  </TableRow>
                </TableHead>
                <TableBody>
                  {filteredEndpoints.length === 0 ? (
                    <TableRow>
                      <TableCell colSpan={6}>{t('monitor.empty.endpoints')}</TableCell>
                    </TableRow>
                  ) : (
                    filteredEndpoints.map((ep) => (
                      <TableRow key={ep.agent_id}>
                        <TableCell>
                          <div style={{ display: 'flex', alignItems: 'center', gap: '0.4rem', fontWeight: 600 }}>
                            <span>{ep.agent_hostname}</span>
                            {ep.bitlocker_encrypted && (
                              <DiskEncryptionBadge compact title={t('monitor.chip.bitlocker_on')} />
                            )}
                          </div>
                          <div style={{ fontSize: '0.75rem', color: 'var(--cds-text-secondary)' }}>
                            {ep.org_name || t('monitor.org.default')} ·{' '}
                            <Tag size="sm" type={ep.agent_online ? 'green' : 'red'}>
                              {ep.agent_online ? t('common.online') : t('common.offline')}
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
                            : t('monitor.empty.live_telemetry')}
                          <div style={{ fontSize: '0.75rem', color: 'var(--cds-text-secondary)' }}>
                            {t('monitor.col.min_free_disk')} {ep.has_inventory ? `${ep.lowest_disk_free_pct.toFixed(1)}%` : '-'}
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
                                    <Tag size="sm" type="warm-gray">{t('monitor.chip.unencrypted')}</Tag>
                                  )}
                                  {!ep.defender_enabled && (
                                    <Tag size="sm" type="red">{t('monitor.chip.defender_off')}</Tag>
                                  )}
                                  {!ep.realtime_protection && (
                                    <Tag size="sm" type="red">{t('monitor.chip.av_off')}</Tag>
                                  )}
                                  {!ep.tpm_ready && (
                                    <Tag size="sm" type="warm-gray">{t('monitor.chip.no_tpm')}</Tag>
                                  )}
                                  {!ep.secure_boot && (
                                    <Tag size="sm" type="warm-gray">{t('monitor.chip.secureboot_off')}</Tag>
                                  )}
                                </>
                              );
                            })() : (
                              <span style={{ fontSize: '0.75rem', color: 'var(--cds-text-secondary)' }}>—</span>
                            )}
                            {ep.open_alert_count > 0 && (
                              <Tag size="sm" type="red">
                                {t('monitor.chip.alert_count', { count: ep.open_alert_count })}
                              </Tag>
                            )}
                          </div>
                        </TableCell>
                        <TableCell>
                          <div>
                            {t('monitor.count.apps_disks', { apps: ep.software_count, disks: ep.disk_count })}
                          </div>
                          <div style={{ fontSize: '0.75rem', color: 'var(--cds-text-secondary)' }}>
                            {ep.collected_at ? formatRelativeTime(ep.collected_at) : t('monitor.not_scanned')}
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
                              {t('updates.action.inspect')}
                            </Button>
                            <Button
                              kind="ghost"
                              size="sm"
                              renderIcon={Renew}
                              disabled={!ep.agent_online}
                              onClick={() => void handleScanFleet([ep.agent_id])}
                            >
                              {t('common.scan')}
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
            <TableContainer title={t('monitor.alerts.title')}>
              <div className="rmm-row" style={{ padding: '0.75rem 1rem', borderBottom: '1px solid var(--cds-border-subtle-01)' }}>
                <Select
                  id="alert-status-filter"
                  labelText={t('common.status')}
                  size="sm"
                  value={alertStatus}
                  onChange={(e) => setAlertStatus(e.target.value)}
                >
                  <SelectItem value="active" text={t('monitor.opt.status_active')} />
                  <SelectItem value="open" text={t('monitor.opt.status_open')} />
                  <SelectItem value="acknowledged" text={t('monitor.opt.status_acknowledged')} />
                  <SelectItem value="resolved" text={t('monitor.opt.status_resolved')} />
                  <SelectItem value="all" text={t('monitor.opt.status_all')} />
                </Select>
                <Select
                  id="alert-sev-filter"
                  labelText={t('common.severity')}
                  size="sm"
                  value={alertSeverity}
                  onChange={(e) => setAlertSeverity(e.target.value)}
                >
                  <SelectItem value="all" text={t('monitor.opt.sev_all')} />
                  <SelectItem value="critical" text={t('monitor.opt.sev_critical')} />
                  <SelectItem value="warning" text={t('monitor.opt.sev_warning')} />
                  <SelectItem value="info" text={t('monitor.opt.sev_info')} />
                </Select>
              </div>
              <Table size="sm">
                <TableHead>
                  <TableRow>
                    <TableHeader>{t('common.severity')}</TableHeader>
                    <TableHeader>{t('monitor.alert.col.endpoint_rule')}</TableHeader>
                    <TableHeader>{t('monitor.alert.col.message_value')}</TableHeader>
                    <TableHeader>{t('common.status')}</TableHeader>
                    <TableHeader>{t('monitor.col.last_seen')}</TableHeader>
                    <TableHeader>{t('common.actions')}</TableHeader>
                  </TableRow>
                </TableHead>
                <TableBody>
                  {alerts.length === 0 ? (
                    <TableRow>
                      <TableCell colSpan={6}>{t('monitor.empty.alerts')}</TableCell>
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
                            {t('monitor.label.value')} {al.metric_value}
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
                                {t('monitor.action.ack')}
                              </Button>
                            )}
                            {al.status !== 'resolved' && (
                              <Button
                                kind="ghost"
                                size="sm"
                                renderIcon={Checkmark}
                                onClick={() => void handleAlertAction(al.id, 'resolve')}
                              >
                                {t('monitor.action.resolve')}
                              </Button>
                            )}
                            <Button
                              kind="ghost"
                              size="sm"
                              renderIcon={Play}
                              onClick={() => void handleAlertAction(al.id, 'remediate')}
                            >
                              {t('monitor.action.remediate')}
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
            <TableContainer title={t('monitor.rules.title')}>
              <Table size="sm">
                <TableHead>
                  <TableRow>
                    <TableHeader>{t('monitor.col.rule_name')}</TableHeader>
                    <TableHeader>{t('monitor.col.condition')}</TableHeader>
                    <TableHeader>{t('common.severity')}</TableHeader>
                    <TableHeader>{t('monitor.col.remediation')}</TableHeader>
                    <TableHeader>{t('common.state')}</TableHeader>
                    <TableHeader>{t('common.actions')}</TableHeader>
                  </TableRow>
                </TableHead>
                <TableBody>
                  {rules.length === 0 ? (
                    <TableRow>
                      <TableCell colSpan={6}>{t('monitor.empty.rules')}</TableCell>
                    </TableRow>
                  ) : (
                    rules.map((r) => (
                      <TableRow key={r.id}>
                        <TableCell>
                          <div style={{ fontWeight: 600 }}>{r.name}</div>
                          <div style={{ fontSize: '0.75rem', color: 'var(--cds-text-secondary)' }}>
                            {r.description || r.org_name || r.group_name || t('monitor.all_endpoints')}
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
                        <TableCell>{r.remediation_type === 'none' ? t('monitor.remediation.alert_only') : `${r.remediation_type} (${r.remediation_target || r.remediation_shell})`}</TableCell>
                        <TableCell>
                          <Tag size="sm" type={r.enabled ? 'green' : 'cool-gray'}>
                            {r.enabled ? t('monitor.state.enabled') : t('monitor.state.disabled')}
                          </Tag>
                        </TableCell>
                        <TableCell>
                          <div className="rmm-row" style={{ gap: '0.25rem' }}>
                            <Button kind="ghost" size="sm" renderIcon={Edit} onClick={() => openEditRule(r)}>
                              {t('users.btn.edit')}
                            </Button>
                            <Button kind="danger--ghost" size="sm" renderIcon={TrashCan} onClick={() => void handleDeleteRule(r)}>
                              {t('common.delete')}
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
        open={detailOpen}
        size="lg"
        passiveModal
        modalHeading={
          detailData
            ? t('monitor.detail.title', { hostname: detailData.inventory.agent_hostname })
            : t('monitor.detail.title_plain')
        }
        onRequestClose={() => setDetailOpen(false)}
      >
        {detailData && (
          <Tabs>
            <TabList aria-label={t('monitor.aria.details')}>
              <Tab>{t('monitor.hw.title')}</Tab>
              <Tab>{t('monitor.hw.deep')}</Tab>
              <Tab>{t('monitor.tab.disks', { count: detailData.inventory.disks?.length ?? 0 })}</Tab>
              <Tab>{t('monitor.tab.software', { count: detailData.inventory.software?.length ?? 0 })}</Tab>
              <Tab>{t('monitor.tab.events', { count: detailData.inventory.recent_events?.length ?? 0 })}</Tab>
            </TabList>
            <TabPanels>
              <TabPanel>
                <div className="rmm-grid-2">
                  <Tile>
                    <h4 className="rmm-section-title">{t('monitor.hw.section')}</h4>
                    <div style={{ fontSize: '0.875rem', lineHeight: 1.7 }}>
                      <div><strong>{t('monitor.hw.model')}</strong> {detailData.inventory.hardware?.manufacturer} {detailData.inventory.hardware?.model}</div>
                      <div><strong>{t('monitor.hw.serial')}</strong> <span className="rmm-mono">{detailData.inventory.hardware?.serial_number || '-'}</span></div>
                      <div><strong>CPU:</strong> {detailData.inventory.hardware?.cpu_name} ({detailData.inventory.hardware?.cpu_cores}C/{detailData.inventory.hardware?.cpu_logical}T)</div>
                      <div><strong>OS:</strong> {detailData.inventory.hardware?.os_name} ({detailData.inventory.hardware?.os_build})</div>
                      <div><strong>{t('monitor.hw.domain')}</strong> {detailData.inventory.hardware?.domain_or_workgroup || '-'} ({detailData.inventory.hardware?.domain_role || t('monitor.hw.workstation')})</div>
                      <div><strong>IPs:</strong> <span className="rmm-mono">{(detailData.inventory.hardware?.ip_addresses || []).join(', ') || '-'}</span></div>
                    </div>
                  </Tile>
                  <Tile>
                    <h4 className="rmm-section-title">{t('monitor.tab.posture')}</h4>
                    {(() => {
                      const sec = detailData.inventory.security;
                      const warnings: { label: string; kind: 'red' | 'warm-gray' }[] = [];
                      if (!sec?.defender_enabled) warnings.push({ label: t('monitor.chip.defender_off'), kind: 'red' });
                      if (!sec?.realtime_protection) warnings.push({ label: t('monitor.chip.av_off'), kind: 'red' });
                      if (!sec?.uac_enabled) warnings.push({ label: t('monitor.chip.uac_disabled'), kind: 'red' });
                      if (!sec?.tpm_ready) warnings.push({ label: t('monitor.chip.tpm_not_ready'), kind: 'warm-gray' });
                      if (!sec?.secure_boot) warnings.push({ label: t('monitor.chip.secureboot_off'), kind: 'warm-gray' });
                      if (!detailData.inventory.bitlocker_encrypted) {
                        warnings.push({ label: t('monitor.chip.disk_unencrypted'), kind: 'warm-gray' });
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
                              {t('monitor.posture.no_deviations')}
                            </div>
                          )}
                        </div>
                      );
                    })()}
                    <div style={{ fontSize: '0.8125rem' }}>
                      <strong>{t('monitor.hw.local_admins')}</strong>{' '}
                      <span className="rmm-mono">{(detailData.inventory.security?.local_admins || []).join(', ') || '-'}</span>
                    </div>
                  </Tile>
                </div>
              </TabPanel>
              <TabPanel>
                {(() => {
                  const hw = detailData.inventory.hardware;
                  const mem = hw?.memory_modules || [];
                  const pdisks = hw?.physical_disks || [];
                  const mons = hw?.monitors || [];
                  const nics = hw?.network_adapters || [];
                  const gpus = hw?.gpus || [];
                  const bats = hw?.batteries || [];
                  const prns = hw?.printers || [];
                  const usbs = hw?.usb_devices || [];
                  const vms = hw?.virtual_machines || [];
                  const hasAny =
                    Boolean(hw?.base_board_product || hw?.base_board_serial || hw?.asset_tag || hw?.bios_date) ||
                    mem.length > 0 || pdisks.length > 0 || mons.length > 0 || nics.length > 0 ||
                    gpus.length > 0 || bats.length > 0 || prns.length > 0 || usbs.length > 0 || vms.length > 0;

                  if (!hasAny) {
                    return (
                      <Tile>
                        <div style={{ fontSize: '0.875rem', color: 'var(--cds-text-secondary)' }}>
                          {t('monitor.hw.no_snapshot')}
                        </div>
                      </Tile>
                    );
                  }

                  const emptySlots =
                    hw?.memory_slots_total && hw.memory_slots_total > mem.length
                      ? hw.memory_slots_total - mem.length
                      : 0;

                  return (
                    <Stack gap={5}>
                      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', fontSize: '0.8125rem', color: 'var(--cds-text-secondary)' }}>
                        <div>
                          <strong>{t('monitor.hw.motherboard')}</strong> {hw?.base_board_product || '-'}
                          {hw?.base_board_serial ? <span className="rmm-mono"> (S/N {hw.base_board_serial})</span> : null}
                          {' · '}<strong>BIOS:</strong> {hw?.bios_version || '-'}{hw?.bios_date ? ` (${hw.bios_date})` : ''}
                          {hw?.asset_tag ? <> · <strong>{t('monitor.hw.asset_tag')}</strong> <span className="rmm-mono">{hw.asset_tag}</span></> : null}
                        </div>
                        {hw?.deep_hw_collected_at && (
                          <span>{t('monitor.hw.collected', { time: formatRelativeTime(hw.deep_hw_collected_at) })}</span>
                        )}
                      </div>

                      {mem.length > 0 && (
                        <div>
                          <h4 className="rmm-section-title">
                            {t('monitor.hw.memory_modules')} ({mem.length}{hw?.memory_slots_total ? ` / ${hw.memory_slots_total} ${t('monitor.hw.slots')}` : ''}{emptySlots > 0 ? `, ${emptySlots} ${t('monitor.hw.empty')}` : ''})
                          </h4>
                          <Table size="sm">
                            <TableHead>
                              <TableRow>
                                <TableHeader>{t('monitor.tbl.slot')}</TableHeader>
                                <TableHeader>{t('monitor.col.capacity')}</TableHeader>
                                <TableHeader>{t('monitor.col.type_speed')}</TableHeader>
                                <TableHeader>{t('monitor.col.manufacturer')}</TableHeader>
                                <TableHeader>{t('common.serial')}</TableHeader>
                              </TableRow>
                            </TableHead>
                            <TableBody>
                              {mem.map((m, i) => (
                                <TableRow key={`${m.device_locator || 'dimm'}-${i}`}>
                                  <TableCell className="rmm-mono">{m.device_locator || '-'}</TableCell>
                                  <TableCell className="rmm-mono">{(m.capacity_mb / 1024).toFixed(0)} GB</TableCell>
                                  <TableCell>{[m.memory_type, m.speed_mhz ? `${m.speed_mhz} MHz` : ''].filter(Boolean).join(' ') || '-'}</TableCell>
                                  <TableCell>{m.manufacturer || '-'}</TableCell>
                                  <TableCell className="rmm-mono">{m.serial_number || '-'}</TableCell>
                                </TableRow>
                              ))}
                            </TableBody>
                          </Table>
                        </div>
                      )}

                      {pdisks.length > 0 && (
                        <div>
                          <h4 className="rmm-section-title">{t('monitor.hw.physical_disks', { count: pdisks.length })}</h4>
                          <Table size="sm">
                            <TableHead>
                              <TableRow>
                                <TableHeader>{t('monitor.col.model')}</TableHeader>
                                <TableHeader>{t('monitor.col.bus_media')}</TableHeader>
                                <TableHeader>{t('common.size')}</TableHeader>
                                <TableHeader>{t('monitor.col.health')}</TableHeader>
                                <TableHeader>{t('monitor.col.firmware')}</TableHeader>
                                <TableHeader>{t('common.serial')}</TableHeader>
                              </TableRow>
                            </TableHead>
                            <TableBody>
                              {pdisks.map((d, i) => (
                                <TableRow key={`${d.model}-${i}`}>
                                  <TableCell>{d.model}</TableCell>
                                  <TableCell>{[d.bus_type, d.media_type].filter(Boolean).join(' / ') || '-'}</TableCell>
                                  <TableCell className="rmm-mono">{d.size_gb.toFixed(1)} GB</TableCell>
                                  <TableCell>
                                    {d.health_status && /unhealthy|warning|error|degraded/i.test(d.health_status) ? (
                                      <Tag type="red">{d.health_status}</Tag>
                                    ) : (
                                      d.health_status || '-'
                                    )}
                                  </TableCell>
                                  <TableCell className="rmm-mono">{d.firmware_version || '-'}</TableCell>
                                  <TableCell className="rmm-mono">{d.serial_number || '-'}</TableCell>
                                </TableRow>
                              ))}
                            </TableBody>
                          </Table>
                        </div>
                      )}

                      {nics.length > 0 && (
                        <div>
                          <h4 className="rmm-section-title">{t('monitor.hw.network_adapters', { count: nics.length })}</h4>
                          <Table size="sm">
                            <TableHead>
                              <TableRow>
                                <TableHeader>{t('monitor.col.adapter')}</TableHeader>
                                <TableHeader>{t('monitor.col.ip_gateway')}</TableHeader>
                                <TableHeader>DNS</TableHeader>
                                <TableHeader>{t('monitor.col.speed_status')}</TableHeader>
                                <TableHeader>DHCP</TableHeader>
                              </TableRow>
                            </TableHead>
                            <TableBody>
                              {nics.map((n, i) => (
                                <TableRow key={`${n.description}-${i}`}>
                                  <TableCell>{n.description}</TableCell>
                                  <TableCell className="rmm-mono" style={{ whiteSpace: 'normal' }}>
                                    {(n.ip_addresses || []).join(', ') || '-'}
                                    {n.gateways?.length ? ` (GW ${n.gateways.join(', ')})` : ''}
                                  </TableCell>
                                  <TableCell className="rmm-mono">{(n.dns_servers || []).join(', ') || '-'}</TableCell>
                                  <TableCell>{[n.link_speed, n.status].filter(Boolean).join(' / ') || '-'}</TableCell>
                                  <TableCell>{n.dhcp_enabled ? t('monitor.hw.dhcp_yes') : t('monitor.hw.dhcp_static')}</TableCell>
                                </TableRow>
                              ))}
                            </TableBody>
                          </Table>
                        </div>
                      )}

                      {(gpus.length > 0 || mons.length > 0 || bats.length > 0) && (
                        <div className="rmm-grid-2">
                          {gpus.length > 0 && (
                            <Tile>
                              <h4 className="rmm-section-title">{t('monitor.hw.gpus', { count: gpus.length })}</h4>
                              <div style={{ fontSize: '0.8125rem', lineHeight: 1.7 }}>
                                {gpus.map((g, i) => (
                                  <div key={`${g.name}-${i}`}>
                                    <strong>{g.name}</strong>
                                    {g.vram_mb ? ` · ${(g.vram_mb / 1024).toFixed(1)} GB` : ''}
                                    {g.resolution ? ` · ${g.resolution}` : ''}
                                    {g.driver_version ? <span className="rmm-mono"> · drv {g.driver_version}</span> : null}
                                  </div>
                                ))}
                              </div>
                            </Tile>
                          )}
                          {mons.length > 0 && (
                            <Tile>
                              <h4 className="rmm-section-title">{t('monitor.hw.monitors', { count: mons.length })}</h4>
                              <div style={{ fontSize: '0.8125rem', lineHeight: 1.7 }}>
                                {mons.map((m, i) => (
                                  <div key={`${m.name || m.manufacturer}-${i}`}>
                                    <strong>{[m.manufacturer, m.name].filter(Boolean).join(' ') || t('monitor.hw.display')}</strong>
                                    {m.serial_number ? <span className="rmm-mono"> · S/N {m.serial_number}</span> : null}
                                    {m.year ? ` · ${m.year}W${m.week || '?'}` : ''}
                                  </div>
                                ))}
                              </div>
                            </Tile>
                          )}
                          {bats.length > 0 && (
                            <Tile>
                              <h4 className="rmm-section-title">{t('monitor.hw.batteries', { count: bats.length })}</h4>
                              <div style={{ fontSize: '0.8125rem', lineHeight: 1.7 }}>
                                {bats.map((b, i) => (
                                  <div key={`${b.name || 'bat'}-${i}`}>
                                    <strong>{b.name || b.manufacturer || t('monitor.hw.battery')}</strong>
                                    {b.chemistry ? ` · ${b.chemistry}` : ''}
                                    {b.health_percent ? ` · ${t('monitor.col.health')} ${b.health_percent.toFixed(1)}%` : ''}
                                    {b.designed_capacity_mwh ? ` (${b.full_charged_mwh || 0}/${b.designed_capacity_mwh} mWh)` : ''}
                                  </div>
                                ))}
                              </div>
                            </Tile>
                          )}
                        </div>
                      )}

                      {prns.length > 0 && (
                        <div>
                          <h4 className="rmm-section-title">{t('monitor.hw.printers', { count: prns.length })}</h4>
                          <Table size="sm">
                            <TableHead>
                              <TableRow>
                                <TableHeader>{t('common.name')}</TableHeader>
                                <TableHeader>{t('monitor.col.driver')}</TableHeader>
                                <TableHeader>{t('monitor.col.port')}</TableHeader>
                                <TableHeader>{t('common.status')}</TableHeader>
                              </TableRow>
                            </TableHead>
                            <TableBody>
                              {prns.map((p, i) => (
                                <TableRow key={`${p.name}-${i}`}>
                                  <TableCell>{p.name}{p.network ? ` ${t('monitor.hw.net')}` : ''}{p.shared ? ` ${t('monitor.hw.shared')}` : ''}</TableCell>
                                  <TableCell>{p.driver || '-'}</TableCell>
                                  <TableCell className="rmm-mono">{p.port || '-'}</TableCell>
                                  <TableCell>{p.status || '-'}</TableCell>
                                </TableRow>
                              ))}
                            </TableBody>
                          </Table>
                        </div>
                      )}

                      {usbs.length > 0 && (
                        <div>
                          <h4 className="rmm-section-title">{t('monitor.hw.usb_peripherals', { count: usbs.length })}</h4>
                          <Table size="sm">
                            <TableHead>
                              <TableRow>
                                <TableHeader>{t('monitor.col.device')}</TableHeader>
                                <TableHeader>{t('monitor.col.class')}</TableHeader>
                                <TableHeader>VID:PID</TableHeader>
                                <TableHeader>{t('common.status')}</TableHeader>
                              </TableRow>
                            </TableHead>
                            <TableBody>
                              {usbs.slice(0, 30).map((u, i) => (
                                <TableRow key={`${u.device_id || u.name}-${i}`}>
                                  <TableCell>{u.name}</TableCell>
                                  <TableCell>{u.pnp_class || '-'}</TableCell>
                                  <TableCell className="rmm-mono">{u.vid && u.pid ? `${u.vid}:${u.pid}` : '-'}</TableCell>
                                  <TableCell>{u.status || '-'}</TableCell>
                                </TableRow>
                              ))}
                            </TableBody>
                          </Table>
                        </div>
                      )}

                      {vms.length > 0 && (
                        <div>
                          <h4 className="rmm-section-title">{t('monitor.hw.hyperv_vms', { count: vms.length })}</h4>
                          <Table size="sm">
                            <TableHead>
                              <TableRow>
                                <TableHeader>{t('common.name')}</TableHeader>
                                <TableHeader>{t('common.state')}</TableHeader>
                                <TableHeader>VM ID</TableHeader>
                              </TableRow>
                            </TableHead>
                            <TableBody>
                              {vms.map((v, i) => (
                                <TableRow key={`${v.id || v.name}-${i}`}>
                                  <TableCell>{v.name}</TableCell>
                                  <TableCell>{v.state || '-'}</TableCell>
                                  <TableCell className="rmm-mono">{v.id || '-'}</TableCell>
                                </TableRow>
                              ))}
                            </TableBody>
                          </Table>
                        </div>
                      )}
                    </Stack>
                  );
                })()}
              </TabPanel>
              <TabPanel>
                <Table size="sm">
                  <TableHead>
                    <TableRow>
                      <TableHeader>{t('monitor.col.volume')}</TableHeader>
                      <TableHeader>FS</TableHeader>
                      <TableHeader>{t('monitor.col.free_total')}</TableHeader>
                      <TableHeader>BitLocker</TableHeader>
                    </TableRow>
                  </TableHead>
                  <TableBody>
                    {(detailData.inventory.disks || []).map((d) => (
                      <TableRow key={d.device_id}>
                        <TableCell className="rmm-mono">{d.device_id} {d.volume_name}</TableCell>
                        <TableCell>{d.file_system || '-'}</TableCell>
                        <TableCell className="rmm-mono">
                          {d.free_gb.toFixed(1)} GB / {d.total_gb.toFixed(1)} GB ({t('monitor.disks.pct_free', { pct: d.free_percent.toFixed(1) })})
                        </TableCell>
                        <TableCell>
                          {/fullyencrypted|encryptioninprogress|on\b/i.test(d.bitlocker_status || '') || /on\b/i.test(d.bitlocker_protection || '') ? (
                            <DiskEncryptionBadge label={d.bitlocker_status || t('monitor.chip.encrypted')} title={`BitLocker: ${d.bitlocker_status || t('monitor.chip.encrypted')}`} />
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
                  labelText={t('monitor.filter.software')}
                  placeholder={t('monitor.filter.software_ph')}
                  value={detailSwSearch}
                  onChange={(e) => setDetailSwSearch(e.target.value)}
                  style={{ marginBottom: '0.75rem' }}
                />
                <Table size="sm">
                  <TableHead>
                    <TableRow>
                      <TableHeader>{t('monitor.col.application')}</TableHeader>
                      <TableHeader>{t('common.version')}</TableHeader>
                      <TableHeader>{t('monitor.col.publisher')}</TableHeader>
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
                      <TableHeader>{t('monitor.col.log_id')}</TableHeader>
                      <TableHeader>{t('common.source')}</TableHeader>
                      <TableHeader>{t('monitor.col.message')}</TableHeader>
                      <TableHeader>{t('common.time')}</TableHeader>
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
        modalHeading={editingRuleId ? t('monitor.rule.edit_title') : t('monitor.rule.create_title')}
        primaryButtonText={editingRuleId ? t('monitor.rule.save_changes') : t('monitor.rule.create_button')}
        secondaryButtonText={t('common.cancel')}
        onRequestClose={() => setRuleModalOpen(false)}
        onRequestSubmit={() => void handleSaveRule()}
      >
        <Stack gap={4}>
          <TextInput
            id="rule-name"
            labelText={t('monitor.col.rule_name')}
            value={ruleForm.name}
            onChange={(e) => setRuleForm({ ...ruleForm, name: e.target.value })}
          />
          <TextInput
            id="rule-desc"
            labelText={t('common.description')}
            value={ruleForm.description}
            onChange={(e) => setRuleForm({ ...ruleForm, description: e.target.value })}
          />
          <div className="rmm-grid-2">
            <Select
              id="rule-metric"
              labelText={t('monitor.rule.metric_type')}
              value={ruleForm.metric_type}
              onChange={(e) => setRuleForm({ ...ruleForm, metric_type: e.target.value })}
            >
              <SelectItem value="cpu_pct" text={t('monitor.rule.metric.cpu')} />
              <SelectItem value="memory_pct" text={t('monitor.rule.metric.memory')} />
              <SelectItem value="disk_free_pct" text={t('monitor.rule.metric.disk_free')} />
              <SelectItem value="service_stopped" text={t('monitor.rule.metric.service_stopped')} />
              <SelectItem value="event_log" text={t('monitor.rule.metric.event_log')} />
              <SelectItem value="defender_disabled" text={t('monitor.rule.metric.defender_disabled')} />
              <SelectItem value="bitlocker_disabled" text={t('monitor.rule.metric.bitlocker_disabled')} />
            </Select>
            <Select
              id="rule-op"
              labelText={t('monitor.rule.operator')}
              value={ruleForm.operator}
              onChange={(e) => setRuleForm({ ...ruleForm, operator: e.target.value })}
            >
              <SelectItem value="gt" text={t('monitor.rule.op.gt')} />
              <SelectItem value="lt" text={t('monitor.rule.op.lt')} />
              <SelectItem value="eq" text={t('monitor.rule.op.eq')} />
              <SelectItem value="contains" text={t('monitor.rule.op.contains')} />
            </Select>
          </div>
          <div className="rmm-grid-2">
            <NumberInput
              id="rule-threshold"
              label={t('monitor.rule.threshold')}
              value={ruleForm.threshold}
              onChange={(_, state) => setRuleForm({ ...ruleForm, threshold: Number(state.value) || 0 })}
            />
            <TextInput
              id="rule-target-match"
              labelText={t('monitor.rule.target_match')}
              value={ruleForm.target_match}
              onChange={(e) => setRuleForm({ ...ruleForm, target_match: e.target.value })}
            />
          </div>
          <div className="rmm-grid-2">
            <Select
              id="rule-severity"
              labelText={t('common.severity')}
              value={ruleForm.severity}
              onChange={(e) => setRuleForm({ ...ruleForm, severity: e.target.value })}
            >
              <SelectItem value="info" text={t('monitor.opt.sev_info')} />
              <SelectItem value="warning" text={t('monitor.opt.sev_warning')} />
              <SelectItem value="critical" text={t('monitor.opt.sev_critical')} />
            </Select>
            <NumberInput
              id="rule-cooldown"
              label={t('monitor.rule.cooldown')}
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
              labelText={t('monitor.rule.scope_org')}
              value={ruleForm.org_id || ''}
              onChange={(e) => setRuleForm({ ...ruleForm, org_id: e.target.value })}
            >
              <SelectItem value="" text={t('common.all_orgs')} />
              {orgs.map((o) => (
                <SelectItem key={o.id} value={o.id} text={o.name} />
              ))}
            </Select>
            <Select
              id="rule-group"
              labelText={t('monitor.rule.scope_group')}
              value={ruleForm.group_id || ''}
              onChange={(e) => setRuleForm({ ...ruleForm, group_id: e.target.value })}
            >
              <SelectItem value="" text={t('monitor.rule.all_groups')} />
              {groups.map((g) => (
                <SelectItem key={g.id} value={g.id} text={g.name} />
              ))}
            </Select>
          </div>
          <div className="rmm-grid-2">
            <Select
              id="rule-rem-type"
              labelText={t('monitor.rule.auto_remediation')}
              value={ruleForm.remediation_type}
              onChange={(e) => setRuleForm({ ...ruleForm, remediation_type: e.target.value })}
            >
              <SelectItem value="none" text={t('monitor.rule.rem.none')} />
              <SelectItem value="restart_service" text={t('monitor.rule.rem.restart_service')} />
              <SelectItem value="script" text={t('monitor.rule.rem.script')} />
            </Select>
            <TextInput
              id="rule-rem-target"
              labelText={t('monitor.rule.remediation_target')}
              value={ruleForm.remediation_target || ''}
              onChange={(e) => setRuleForm({ ...ruleForm, remediation_target: e.target.value })}
            />
          </div>
          {ruleForm.remediation_type === 'script' && (
            <TextArea
              id="rule-rem-body"
              labelText={t('monitor.rule.remediation_body')}
              rows={4}
              value={ruleForm.remediation_script_body || ''}
              onChange={(e) => setRuleForm({ ...ruleForm, remediation_script_body: e.target.value })}
            />
          )}
          <Toggle
            id="rule-enabled"
            labelText={t('monitor.rule.enabled')}
            toggled={ruleForm.enabled}
            onToggle={(checked) => setRuleForm({ ...ruleForm, enabled: checked })}
          />
        </Stack>
      </Modal>
    </div>
  );
}
