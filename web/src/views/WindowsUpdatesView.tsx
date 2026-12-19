import { useCallback, useEffect, useState } from 'react';
import {
  Button,
  Checkbox,
  Modal,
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
  TextInput,
  Tile,
} from '@carbon/react';
import { Play, Renew, Search, TrashCan, View } from '@carbon/icons-react';
import { apiJSON, formatBytes, formatRelativeTime } from '../api/client';
import type { Job } from '../api/types';
import { PageHelpLink } from '../components/PageHelpLink';
import { useConsole } from '../context/ConsoleContext';
import { useI18n } from '../i18n';

interface WinUpdateItem {
  update_id: string;
  title: string;
  kb_ids?: string[];
  categories?: string[];
  msrc_severity?: string;
  is_driver: boolean;
  max_download_size_bytes: number;
}

interface WinUpdateHistoryItem {
  title: string;
  kb_id?: string;
  operation: string;
  result_code: string;
  installed_at?: string;
}

interface AgentUpdateState {
  agent_id: string;
  agent_hostname: string;
  agent_os_version: string;
  agent_online: boolean;
  has_scanned: boolean;
  scanned_at?: string;
  compliance_status: string;
  reboot_pending: boolean;
  wu_service_status: string;
  pending_count: number;
  security_count: number;
  critical_count: number;
  driver_count: number;
  pending_updates?: WinUpdateItem[];
  recent_history?: WinUpdateHistoryItem[];
}

interface OverviewRes {
  total_windows_hosts: number;
  online_hosts: number;
  scanned_hosts: number;
  compliant_hosts: number;
  security_pending_hosts: number;
  updates_available_hosts: number;
  reboot_pending_hosts: number;
  total_pending_updates: number;
  total_security_updates: number;
  endpoints: AgentUpdateState[];
}

interface WinUpdateDeployment {
  id: string;
  agent_id: string;
  agent_hostname?: string;
  label: string;
  status: string;
  attempts: number;
  max_attempts: number;
  installed_count: number;
  failed_count: number;
  reboot_required: boolean;
  last_error?: string;
  updated_at: string;
}

export function WindowsUpdatesView() {
  const { agents, orgs, groups, selectedAgentIds, openJobInDrawer, notify } = useConsole();
  const { t } = useI18n();

  const [overview, setOverview] = useState<OverviewRes | null>(null);
  const [deployments, setDeployments] = useState<WinUpdateDeployment[]>([]);
  const [busy, setBusy] = useState(false);

  // Deploy modal
  const [deployOpen, setDeployOpen] = useState(false);
  const [targetMode, setTargetMode] = useState<'selected' | 'org' | 'group'>('selected');
  const [targetOrgId, setTargetOrgId] = useState('');
  const [targetGroupId, setTargetGroupId] = useState('');
  const [deployLabel, setDeployLabel] = useState('Monthly Security & Critical Updates');
  const [kbFilter, setKbFilter] = useState('');
  const [includeOptional, setIncludeOptional] = useState(false);
  const [includeDrivers, setIncludeDrivers] = useState(false);
  const [autoReboot, setAutoReboot] = useState(false);

  // Detail modal
  const [detail, setDetail] = useState<AgentUpdateState | null>(null);

  const loadAll = useCallback(async () => {
    setBusy(true);
    try {
      const [ov, deps] = await Promise.all([
        apiJSON<OverviewRes>('/api/v1/windows-updates/overview').catch(() => null),
        apiJSON<WinUpdateDeployment[]>('/api/v1/windows-updates/deployments').catch(() => []),
      ]);
      if (ov) setOverview(ov);
      setDeployments(deps || []);
    } finally {
      setBusy(false);
    }
  }, []);

  useEffect(() => {
    void loadAll();
  }, [loadAll]);

  const handleScan = async (agentIds?: string[]) => {
    const ids =
      agentIds && agentIds.length > 0
        ? agentIds
        : selectedAgentIds.length > 0
          ? selectedAgentIds
          : agents.filter((a) => a.online && a.os === 'windows').map((a) => a.id);
    if (ids.length === 0) return notify('warning', t('updates.empty.no_online'));
    try {
      const res = await apiJSON<{ jobs: Job[] }>('/api/v1/windows-updates/scan', {
        method: 'POST',
        body: JSON.stringify({ agent_ids: ids, include_optional: true, include_drivers: false }),
      });
      notify('success', t('updates.notify.scan_dispatched'), t('updates.notify.jobs_count', { count: res.jobs?.length ?? 0 }));
      if (res.jobs?.[0]) openJobInDrawer(res.jobs[0]);
    } catch (ex) {
      notify('error', t('updates.notify.scan_failed'), ex instanceof Error ? ex.message : String(ex));
    }
  };

  const handleDeploy = async () => {
    const payload: Record<string, unknown> = {
      label: deployLabel.trim() || 'Windows Updates',
      include_optional: includeOptional,
      include_drivers: includeDrivers,
      auto_reboot: autoReboot,
      max_attempts: 3,
    };
    const kbs = kbFilter
      .split(',')
      .map((s) => s.trim())
      .filter(Boolean);
    if (kbs.length > 0) payload.kb_ids = kbs;

    if (targetMode === 'selected') {
      const ids =
        selectedAgentIds.length > 0
          ? selectedAgentIds
          : agents.filter((a) => a.online && a.os === 'windows').slice(0, 1).map((a) => a.id);
      if (ids.length === 0) return notify('warning', t('updates.notify.no_selected'));
      payload.agent_ids = ids;
    } else if (targetMode === 'org') {
      if (!targetOrgId) return notify('warning', t('updates.notify.select_org'));
      payload.org_ids = [targetOrgId];
    } else {
      if (!targetGroupId) return notify('warning', t('updates.notify.select_group'));
      payload.group_ids = [targetGroupId];
    }

    try {
      const res = await apiJSON<{ deployments: WinUpdateDeployment[]; jobs: Job[] }>('/api/v1/windows-updates/deploy', {
        method: 'POST',
        body: JSON.stringify(payload),
      });
      notify('success', t('updates.notify.rollout_queued'), t('updates.notify.endpoints_count', { count: res.deployments?.length ?? 0 }));
      if (res.jobs?.[0]) openJobInDrawer(res.jobs[0]);
      setDeployOpen(false);
      await loadAll();
    } catch (ex) {
      notify('error', t('updates.notify.deploy_failed'), ex instanceof Error ? ex.message : String(ex));
    }
  };

  const inspectAgent = async (agentId: string) => {
    try {
      const res = await apiJSON<{ state: AgentUpdateState }>(`/api/v1/agents/${encodeURIComponent(agentId)}/windows-updates`);
      setDetail(res.state);
    } catch (ex) {
      notify('error', t('updates.notify.load_details_failed'), ex instanceof Error ? ex.message : String(ex));
    }
  };

  const complianceTagType = (s: string) => {
    if (s === 'compliant') return 'green';
    if (s === 'security_pending') return 'red';
    if (s === 'reboot_required') return 'purple';
    if (s === 'updates_available') return 'warm-gray';
    return 'cool-gray';
  };

  return (
    <div>
      <div className="rmm-page-header">
        <div>
          <div style={{ display: 'flex', alignItems: 'center', gap: '0.5rem', flexWrap: 'wrap' }}>
            <h1 className="rmm-page-title">{t('updates.title')}</h1>
            <PageHelpLink viewId="updates" />
          </div>
          <p className="rmm-page-subtitle">{t('updates.subtitle')}</p>
        </div>
        <div className="rmm-row">
          <Button kind="primary" size="md" renderIcon={Play} onClick={() => setDeployOpen(true)}>
            {t('updates.action.deploy_updates')}
          </Button>
          <Button kind="secondary" size="md" renderIcon={Search} onClick={() => void handleScan()}>
            {t('updates.action.scan_fleet')}
          </Button>
          <Button kind="ghost" size="md" renderIcon={Renew} disabled={busy} onClick={() => void loadAll()}>
            {t('common.refresh')}
          </Button>
        </div>
      </div>

      <div className="rmm-kpi-grid">
        <Tile className="rmm-kpi-tile rmm-kpi-tile--accent">
          <div className="rmm-kpi-label">{t('updates.kpi.scanned')}</div>
          <div className="rmm-kpi-value">
            {overview?.scanned_hosts ?? 0} / {overview?.total_windows_hosts ?? 0}
          </div>
          <div className="rmm-kpi-sub">{t('updates.kpi.online', { count: overview?.online_hosts ?? 0 })}</div>
        </Tile>
        <Tile className="rmm-kpi-tile rmm-kpi-tile--success">
          <div className="rmm-kpi-label">{t('updates.kpi.compliant')}</div>
          <div className="rmm-kpi-value">{overview?.compliant_hosts ?? 0}</div>
          <div className="rmm-kpi-sub">{t('updates.kpi.uptodate')}</div>
        </Tile>
        <Tile className="rmm-kpi-tile">
          <div className="rmm-kpi-label">{t('updates.kpi.security_pending')}</div>
          <div className="rmm-kpi-value">{overview?.security_pending_hosts ?? 0}</div>
          <div className="rmm-kpi-sub">{t('updates.kpi.security_kb_pending', { count: overview?.total_security_updates ?? 0 })}</div>
        </Tile>
        <Tile className="rmm-kpi-tile">
          <div className="rmm-kpi-label">{t('updates.kpi.reboot_required')}</div>
          <div className="rmm-kpi-value">{overview?.reboot_pending_hosts ?? 0}</div>
          <div className="rmm-kpi-sub">{t('updates.kpi.updates_pending', { count: overview?.total_pending_updates ?? 0 })}</div>
        </Tile>
      </div>

      <Tabs>
        <TabList aria-label={t('updates.aria.tabs')}>
          <Tab>{t('updates.tab.endpoint_compliance')} ({overview?.endpoints?.length ?? 0})</Tab>
          <Tab>{t('updates.tab.rollout_deployments')} ({deployments.length})</Tab>
        </TabList>

        <TabPanels>
          <TabPanel>
            <TableContainer title={t('updates.compliance.title')}>
              <Table size="sm">
                <TableHead>
                  <TableRow>
                    <TableHeader>{t('common.hostname')}</TableHeader>
                    <TableHeader>{t('updates.tab.compliance')}</TableHeader>
                    <TableHeader>{t('updates.col.pending')}</TableHeader>
                    <TableHeader>{t('updates.col.wua_service')}</TableHeader>
                    <TableHeader>{t('updates.col.last_scanned')}</TableHeader>
                    <TableHeader>{t('common.actions')}</TableHeader>
                  </TableRow>
                </TableHead>
                <TableBody>
                  {(overview?.endpoints || []).length === 0 ? (
                    <TableRow><TableCell colSpan={6}>{t('updates.empty.hosts')}</TableCell></TableRow>
                  ) : (
                    (overview?.endpoints || []).map((ep) => (
                      <TableRow key={ep.agent_id}>
                        <TableCell>
                          <div style={{ fontWeight: 600 }}>{ep.agent_hostname}</div>
                          <div style={{ fontSize: '0.75rem', color: 'var(--cds-text-secondary)' }}>{ep.agent_os_version}</div>
                        </TableCell>
                        <TableCell>
                          <Tag size="sm" type={complianceTagType(ep.compliance_status)}>{ep.compliance_status}</Tag>
                          {ep.reboot_pending && <Tag size="sm" type="purple">{t('updates.chip.reboot_pending')}</Tag>}
                        </TableCell>
                        <TableCell className="rmm-mono">
                          {ep.security_count} / {ep.critical_count} / {ep.pending_count}
                        </TableCell>
                        <TableCell>{ep.wu_service_status || '-'}</TableCell>
                        <TableCell>{ep.scanned_at ? formatRelativeTime(ep.scanned_at) : t('updates.never_scanned')}</TableCell>
                        <TableCell>
                          <div className="rmm-row" style={{ gap: '0.25rem' }}>
                            <Button kind="ghost" size="sm" renderIcon={View} onClick={() => void inspectAgent(ep.agent_id)}>{t('updates.action.inspect')}</Button>
                            <Button kind="ghost" size="sm" renderIcon={Renew} disabled={!ep.agent_online} onClick={() => void handleScan([ep.agent_id])}>{t('common.scan')}</Button>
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
            <TableContainer title={t('updates.rollout.title')}>
              <Table size="sm">
                <TableHead>
                  <TableRow>
                    <TableHeader>{t('common.endpoint')}</TableHeader>
                    <TableHeader>{t('common.label')}</TableHeader>
                    <TableHeader>{t('common.status')}</TableHeader>
                    <TableHeader>{t('updates.col.installed_failed')}</TableHeader>
                    <TableHeader>{t('common.updated')}</TableHeader>
                    <TableHeader>{t('common.actions')}</TableHeader>
                  </TableRow>
                </TableHead>
                <TableBody>
                  {deployments.length === 0 ? (
                    <TableRow><TableCell colSpan={6}>{t('updates.empty.deployments')}</TableCell></TableRow>
                  ) : (
                    deployments.map((d) => (
                      <TableRow key={d.id}>
                        <TableCell>{d.agent_hostname || d.agent_id.slice(0, 8)}</TableCell>
                        <TableCell>{d.label}</TableCell>
                        <TableCell>
                          <Tag size="sm" type={d.status === 'completed' ? 'green' : d.status === 'failed' ? 'red' : 'blue'}>{d.status}</Tag>
                        </TableCell>
                        <TableCell className="rmm-mono">{d.installed_count} / {d.failed_count}</TableCell>
                        <TableCell>{formatRelativeTime(d.updated_at)}</TableCell>
                        <TableCell>
                          <div className="rmm-row" style={{ gap: '0.25rem' }}>
                            <Button
                              kind="ghost"
                              size="sm"
                              renderIcon={Renew}
                              onClick={async () => {
                                await apiJSON(`/api/v1/windows-updates/deployments/${encodeURIComponent(d.id)}/retry`, { method: 'POST' });
                                await loadAll();
                              }}
                            >
                              {t('updates.action.retry')}
                            </Button>
                            <Button
                              kind="danger--ghost"
                              size="sm"
                              renderIcon={TrashCan}
                              onClick={async () => {
                                await apiJSON(`/api/v1/windows-updates/deployments/${encodeURIComponent(d.id)}`, { method: 'DELETE' });
                                await loadAll();
                              }}
                            >
                              {t('updates.action.remove')}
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
        open={deployOpen}
        modalHeading={t('updates.deploy_modal.title')}
        primaryButtonText={t('updates.deploy_modal.queue')}
        secondaryButtonText={t('common.cancel')}
        onRequestClose={() => setDeployOpen(false)}
        onRequestSubmit={() => void handleDeploy()}
      >
        <Stack gap={4}>
          <TextInput id="wu-lbl" labelText={t('updates.rollout.label')} value={deployLabel} onChange={(e) => setDeployLabel(e.target.value)} />
          <Select id="wu-tmode" labelText={t('common.target_scope')} value={targetMode} onChange={(e) => setTargetMode(e.target.value as 'selected' | 'org' | 'group')}>
            <SelectItem value="selected" text={selectedAgentIds.length > 0 ? t('updates.rollout.selected_count', { count: selectedAgentIds.length }) : t('updates.rollout.first_online_host')} />
            <SelectItem value="org" text={t('common.organization')} />
            <SelectItem value="group" text={t('apps.filter.computer_group')} />
          </Select>
          {targetMode === 'org' && (
            <Select id="wu-org" labelText={t('common.org')} value={targetOrgId} onChange={(e) => setTargetOrgId(e.target.value)}>
              <SelectItem value="" text={t('updates.rollout.choose')} />
              {orgs.map((o) => <SelectItem key={o.id} value={o.id} text={o.name} />)}
            </Select>
          )}
          {targetMode === 'group' && (
            <Select id="wu-grp" labelText={t('common.group')} value={targetGroupId} onChange={(e) => setTargetGroupId(e.target.value)}>
              <SelectItem value="" text={t('updates.rollout.choose')} />
              {groups.map((g) => <SelectItem key={g.id} value={g.id} text={g.name} />)}
            </Select>
          )}
          <TextInput id="wu-kbs" labelText={t('updates.rollout.kb_filter')} value={kbFilter} onChange={(e) => setKbFilter(e.target.value)} />
          <Checkbox id="wu-opt" labelText={t('updates.rollout.include_optional')} checked={includeOptional} onChange={(_, { checked }) => setIncludeOptional(checked)} />
          <Checkbox id="wu-drv" labelText={t('updates.rollout.include_drivers')} checked={includeDrivers} onChange={(_, { checked }) => setIncludeDrivers(checked)} />
          <Checkbox id="wu-reb" labelText={t('updates.rollout.auto_reboot')} checked={autoReboot} onChange={(_, { checked }) => setAutoReboot(checked)} />
        </Stack>
      </Modal>

      <Modal
        open={Boolean(detail)}
        size="lg"
        passiveModal
        modalHeading={t('updates.details_modal.title', { hostname: detail?.agent_hostname || '' })}
        onRequestClose={() => setDetail(null)}
      >
        {detail && (
          <Tabs>
            <TabList aria-label={t('updates.aria.details')}>
              <Tab>{t('updates.tab.pending_updates')} ({detail.pending_updates?.length ?? 0})</Tab>
              <Tab>{t('updates.tab.recent_history')} ({detail.recent_history?.length ?? 0})</Tab>
            </TabList>
            <TabPanels>
              <TabPanel>
                <Table size="sm">
                  <TableHead>
                    <TableRow>
                      <TableHeader>{t('updates.col.kb_severity')}</TableHeader>
                      <TableHeader>{t('common.title')}</TableHeader>
                      <TableHeader>{t('common.size')}</TableHeader>
                    </TableRow>
                  </TableHead>
                  <TableBody>
                    {(detail.pending_updates || []).map((u) => (
                      <TableRow key={u.update_id}>
                        <TableCell className="rmm-mono">
                          {(u.kb_ids || []).join(', ') || '-'}{' '}
                          {u.msrc_severity && <Tag size="sm" type={u.msrc_severity === 'Critical' ? 'red' : 'blue'}>{u.msrc_severity}</Tag>}
                        </TableCell>
                        <TableCell>{u.title}</TableCell>
                        <TableCell className="rmm-mono">{formatBytes(u.max_download_size_bytes)}</TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              </TabPanel>
              <TabPanel>
                <Table size="sm">
                  <TableHead>
                    <TableRow>
                      <TableHeader>KB</TableHeader>
                      <TableHeader>{t('common.title')}</TableHeader>
                      <TableHeader>{t('updates.col.result')}</TableHeader>
                      <TableHeader>{t('updates.chip.installed')}</TableHeader>
                    </TableRow>
                  </TableHead>
                  <TableBody>
                    {(detail.recent_history || []).slice(0, 50).map((h, i) => (
                      <TableRow key={i}>
                        <TableCell className="rmm-mono">{h.kb_id || '-'}</TableCell>
                        <TableCell>{h.title}</TableCell>
                        <TableCell>{h.result_code}</TableCell>
                        <TableCell>{h.installed_at ? formatRelativeTime(h.installed_at) : '-'}</TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              </TabPanel>
            </TabPanels>
          </Tabs>
        )}
      </Modal>
    </div>
  );
}
