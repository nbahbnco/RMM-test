import { useCallback, useEffect, useState } from 'react';
import {
  Button,
  InlineNotification,
  Modal,
  NumberInput,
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
  Toggle,
} from '@carbon/react';
import { Add, Copy, Download, Locked, Password, Renew, Save, Search } from '@carbon/icons-react';
import { apiJSON, formatBytes, formatRelativeTime } from '../api/client';
import type { Job } from '../api/types';
import { DiskEncryptionBadge } from '../components/DiskEncryptionBadge';
import { PageHelpLink } from '../components/PageHelpLink';
import { useConsole } from '../context/ConsoleContext';
import { useI18n } from '../i18n';

interface LocalUsersOverviewRow {
  agent_id: string;
  org_id: string;
  org_name: string;
  hostname: string;
  online: boolean;
  domain_joined: boolean;
  user_count: number;
  admin_count: number;
  scan_status: string;
  scanned_at?: string;
  laps_status: string;
  laps_managed_username: string;
  laps_has_password: boolean;
  laps_last_rotated_at?: string;
  laps_reveal_count: number;
}

interface LocalUserRecord {
  username: string;
  full_name?: string;
  enabled: boolean;
  locked_out: boolean;
  is_admin: boolean;
  groups?: string[];
}

interface LocalLAPSPolicy {
  org_id: string;
  enabled: boolean;
  managed_username: string;
  create_if_missing: boolean;
  password_length: number;
  rotation_days: number;
  auto_rotate: boolean;
}

interface BitLockerState {
  agent_id: string;
  hostname?: string;
  online?: boolean;
  domain_joined: boolean;
  tpm_present: boolean;
  tpm_ready: boolean;
  os_encrypted: boolean;
  os_protection_on: boolean;
  ad_escrow_count: number;
  compliance_state: string;
  scanned_at?: string;
}

interface ADBitLockerEscrowRecord {
  id: string;
  computer_name: string;
  recovery_key_id: string;
  created_at_ad?: string;
  synced_at: string;
}

interface ADDirectorySnapshot {
  domain_name: string;
  forest_name: string;
  users: { sam_account_name: string; display_name: string; enabled: boolean; locked_out: boolean; stale_90d: boolean }[];
  computers: { name: string; operating_system: string; enabled: boolean; missing_rmm_agent: boolean; bitlocker_key_count: number }[];
  gpos: { guid: string; name: string; status: string }[];
  recycle_bin: { object_guid: string; name: string; object_class: string; deleted_at: string }[];
  privileged_drift: { group_name: string; current_members: string[]; unexpected_members: string[] }[];
  health: {
    pdc_emulator?: string;
    sysvol_shared?: boolean;
    dfsr_service_running?: boolean;
    recycle_bin_enabled?: boolean;
  };
  synced_at?: string;
}

interface ADGPOBackup {
  id: string;
  gpo_name: string;
  size_bytes: number;
  status: string;
  created_at: string;
}

export function EndpointSecurityAdView() {
  const { orgs, openJobInDrawer, notify } = useConsole();
  const { t } = useI18n();

  const [selectedOrgId, setSelectedOrgId] = useState(() => orgs[0]?.id || '');
  const [luRows, setLuRows] = useState<LocalUsersOverviewRow[]>([]);
  const [lapsPolicy, setLapsPolicy] = useState<LocalLAPSPolicy | null>(null);
  const [blRows, setBlRows] = useState<BitLockerState[]>([]);
  const [escrowKeys, setEscrowKeys] = useState<ADBitLockerEscrowRecord[]>([]);
  const [adDir, setAdDir] = useState<ADDirectorySnapshot | null>(null);
  const [gpoBackups, setGpoBackups] = useState<ADGPOBackup[]>([]);
  const [busy, setBusy] = useState(false);

  // Local Users drawer/modal for a single agent
  const [luModalAgent, setLuModalAgent] = useState<{ id: string; hostname: string } | null>(null);
  const [luUsers, setLuUsers] = useState<LocalUserRecord[]>([]);
  const [newLuName, setNewLuName] = useState('');
  const [newLuGroups, setNewLuGroups] = useState('Users');

  // Revealed secret modal (LAPS or BitLocker recovery key)
  const [secretModal, setSecretModal] = useState<{ title: string; label: string; value: string; subtitle?: string } | null>(null);

  useEffect(() => {
    if (!selectedOrgId && orgs.length > 0) setSelectedOrgId(orgs[0].id);
  }, [orgs, selectedOrgId]);

  const loadAll = useCallback(async () => {
    setBusy(true);
    try {
      const oq = selectedOrgId ? `?org_id=${encodeURIComponent(selectedOrgId)}` : '';
      const [luOv, lapsPols, blOv, esc, gpos, dir] = await Promise.all([
        apiJSON<{ endpoints: LocalUsersOverviewRow[] }>(`/api/v1/local-users/overview${oq}`).catch(() => ({ endpoints: [] })),
        apiJSON<LocalLAPSPolicy[]>('/api/v1/local-laps/policies').catch(() => []),
        apiJSON<{ endpoints: BitLockerState[] }>(`/api/v1/bitlocker/overview${oq}`).catch(() => ({ endpoints: [] })),
        apiJSON<{ keys: ADBitLockerEscrowRecord[] }>(`/api/v1/ad/bitlocker/escrow${oq}`).catch(() => ({ keys: [] })),
        apiJSON<{ backups: ADGPOBackup[] }>(`/api/v1/ad/gpo-backups${oq}`).catch(() => ({ backups: [] })),
        selectedOrgId
          ? apiJSON<ADDirectorySnapshot>(`/api/v1/ad/directory?org_id=${encodeURIComponent(selectedOrgId)}`).catch(() => null)
          : Promise.resolve(null),
      ]);
      setLuRows(luOv.endpoints || []);
      const pol = (lapsPols || []).find((p) => p.org_id === selectedOrgId) || lapsPols?.[0] || null;
      setLapsPolicy(pol);
      setBlRows(blOv.endpoints || []);
      setEscrowKeys(esc.keys || []);
      setGpoBackups(gpos.backups || []);
      setAdDir(dir);
    } finally {
      setBusy(false);
    }
  }, [selectedOrgId]);

  useEffect(() => {
    void loadAll();
  }, [loadAll]);

  const openLocalUsers = async (agentId: string, hostname: string) => {
    setLuModalAgent({ id: agentId, hostname });
    try {
      const res = await apiJSON<{ snapshot?: { users?: LocalUserRecord[] } }>(`/api/v1/agents/${encodeURIComponent(agentId)}/local-users`);
      setLuUsers(res.snapshot?.users || []);
    } catch {
      setLuUsers([]);
    }
  };

  const handleSaveLapsPolicy = async () => {
    if (!selectedOrgId || !lapsPolicy) return;
    try {
      const updated = await apiJSON<LocalLAPSPolicy>(`/api/v1/organizations/${encodeURIComponent(selectedOrgId)}/local-laps-policy`, {
        method: 'PUT',
        body: JSON.stringify(lapsPolicy),
      });
      setLapsPolicy(updated);
      notify('success', t('secad.notify.laps_saved'));
    } catch (ex) {
      notify('error', t('secad.notify.laps_save_failed'), ex instanceof Error ? ex.message : String(ex));
    }
  };

  const handleRotateLaps = async (agentId: string) => {
    try {
      const res = await apiJSON<{ job?: Job; username: string }>(`/api/v1/agents/${encodeURIComponent(agentId)}/local-laps/rotate`, {
        method: 'POST',
        body: '{}',
      });
      notify('success', t('secad.notify.laps_rotate_dispatched'), res.username);
      if (res.job) openJobInDrawer(res.job);
    } catch (ex) {
      notify('error', t('secad.notify.laps_rotate_failed'), ex instanceof Error ? ex.message : String(ex));
    }
  };

  const handleRevealLaps = async (agentId: string) => {
    try {
      const res = await apiJSON<{ hostname: string; username: string; password: string; reveal_count: number }>(
        `/api/v1/agents/${encodeURIComponent(agentId)}/local-laps/reveal`,
        { method: 'POST' },
      );
      setSecretModal({
        title: `Local LAPS Password — ${res.hostname}`,
        label: `Account: ${res.username}`,
        value: res.password,
        subtitle: `Audited reveal #${res.reveal_count}`,
      });
    } catch (ex) {
      notify('error', t('secad.notify.laps_reveal_failed'), ex instanceof Error ? ex.message : String(ex));
    }
  };

  const handleCreateLocalUser = async () => {
    if (!luModalAgent || !newLuName.trim()) return;
    try {
      const res = await apiJSON<{ job?: Job; ephemeral_password?: string }>(
        `/api/v1/agents/${encodeURIComponent(luModalAgent.id)}/local-users`,
        {
          method: 'POST',
          body: JSON.stringify({
            username: newLuName.trim(),
            groups: newLuGroups.split(',').map((s) => s.trim()).filter(Boolean),
          }),
        },
      );
      notify('success', t('secad.notify.user_create_dispatched'), newLuName);
      if (res.ephemeral_password) {
        setSecretModal({
          title: `Created Local User — ${newLuName}`,
          label: 'Generated Initial Password',
          value: res.ephemeral_password,
        });
      }
      if (res.job) openJobInDrawer(res.job);
      setNewLuName('');
    } catch (ex) {
      notify('error', t('secad.notify.user_create_failed'), ex instanceof Error ? ex.message : String(ex));
    }
  };

  const handleLocalUserAction = async (username: string, action: string) => {
    if (!luModalAgent) return;
    try {
      const res = await apiJSON<{ job?: Job; ephemeral_password?: string }>(
        `/api/v1/agents/${encodeURIComponent(luModalAgent.id)}/local-users/action`,
        { method: 'POST', body: JSON.stringify({ username, action }) },
      );
      notify('success', `Local user ${action} dispatched`, username);
      if (res.ephemeral_password) {
        setSecretModal({
          title: `Reset Password — ${username}`,
          label: 'Generated Password',
          value: res.ephemeral_password,
        });
      }
      if (res.job) openJobInDrawer(res.job);
    } catch (ex) {
      notify('error', t('secad.notify.action_failed'), ex instanceof Error ? ex.message : String(ex));
    }
  };

  const handleBitLockerAction = async (agentId: string, endpoint: 'scan' | 'setup' | 'backup-ad' | 'rotate') => {
    try {
      const body = endpoint === 'scan' ? undefined : JSON.stringify({ mount_point: 'C:' });
      const res = await apiJSON<{ job?: Job }>(`/api/v1/agents/${encodeURIComponent(agentId)}/bitlocker/${endpoint}`, {
        method: 'POST',
        body,
      });
      notify('success', `BitLocker ${endpoint} dispatched`);
      if (res.job) openJobInDrawer(res.job);
    } catch (ex) {
      notify('error', `BitLocker ${endpoint} failed`, ex instanceof Error ? ex.message : String(ex));
    }
  };

  const handleRevealEscrowKey = async (rec: ADBitLockerEscrowRecord) => {
    const reason = window.prompt(`Enter audit reason (min 5 chars) to reveal BitLocker key for ${rec.computer_name}:`);
    if (!reason || reason.trim().length < 5) return;
    try {
      const init = await apiJSON<{ job_id: string }>(`/api/v1/ad/bitlocker/escrow/${encodeURIComponent(rec.id)}/reveal`, {
        method: 'POST',
        body: JSON.stringify({ reason: reason.trim() }),
      });
      notify('info', t('secad.notify.fetching_key'), `Job ${init.job_id.slice(0, 8)}`);
      for (let i = 0; i < 15; i++) {
        await new Promise((r) => setTimeout(r, 2000));
        const polled = await apiJSON<{ status: string; recovery_password?: string }>(
          `/api/v1/ad/bitlocker/reveal/${encodeURIComponent(init.job_id)}`,
          { method: 'POST' },
        );
        if (polled.status === 'ready' && polled.recovery_password) {
          setSecretModal({
            title: `BitLocker Recovery Key — ${rec.computer_name}`,
            label: `Key ID: ${rec.recovery_key_id}`,
            value: polled.recovery_password,
            subtitle: 'Burned from ephemeral vault on read.',
          });
          return;
        }
      }
      notify('warning', t('secad.notify.reveal_pending'), 'Check Jobs & Activity for DC connector output.');
    } catch (ex) {
      notify('error', t('secad.notify.reveal_failed'), ex instanceof Error ? ex.message : String(ex));
    }
  };

  const handleAdSync = async () => {
    if (!selectedOrgId) return;
    try {
      const res = await apiJSON<{ job?: Job }>('/api/v1/ad/directory/sync', {
        method: 'POST',
        body: JSON.stringify({ org_id: selectedOrgId }),
      });
      notify('success', t('secad.notify.ad_sync_dispatched'));
      if (res.job) openJobInDrawer(res.job);
    } catch (ex) {
      notify('error', t('secad.notify.ad_sync_failed'), ex instanceof Error ? ex.message : String(ex));
    }
  };

  return (
    <div>
      <div className="rmm-page-header">
        <div>
          <div style={{ display: 'flex', alignItems: 'center', gap: '0.5rem', flexWrap: 'wrap' }}>
            <h1 className="rmm-page-title">{t('secad.title')}</h1>
            <PageHelpLink viewId="secad" />
          </div>
          <p className="rmm-page-subtitle">{t('secad.subtitle')}</p>
        </div>
        <div className="rmm-row">
          <Select id="secad-org" labelText="" hideLabel size="md" value={selectedOrgId} onChange={(e) => setSelectedOrgId(e.target.value)}>
            {orgs.map((o) => <SelectItem key={o.id} value={o.id} text={o.name} />)}
          </Select>
          <Button kind="ghost" size="md" renderIcon={Renew} disabled={busy} onClick={() => void loadAll()}>
            Refresh
          </Button>
        </div>
      </div>

      <Tabs>
        <TabList aria-label={t('secad.aria.tabs')}>
          <Tab>Local Users &amp; LAPS ({luRows.length})</Tab>
          <Tab>BitLocker &amp; Escrow ({blRows.length})</Tab>
          <Tab>Active Directory Directory ({adDir?.users?.length ?? 0} users)</Tab>
        </TabList>

        <TabPanels>
          <TabPanel>
            <Stack gap={4}>
              {lapsPolicy && (
                <Tile>
                  <div className="rmm-row" style={{ alignItems: 'flex-end', justifyContent: 'space-between' }}>
                    <div className="rmm-row" style={{ alignItems: 'flex-end' }}>
                      <TextInput id="laps-usr" size="sm" labelText={t('secad.laps.managed_account')} value={lapsPolicy.managed_username} onChange={(e) => setLapsPolicy({ ...lapsPolicy, managed_username: e.target.value })} />
                      <NumberInput id="laps-len" size="sm" label="Password Len" min={14} max={64} value={lapsPolicy.password_length} onChange={(_, s) => setLapsPolicy({ ...lapsPolicy, password_length: Number(s.value) || 20 })} />
                      <NumberInput id="laps-days" size="sm" label="Rotation Days" min={1} value={lapsPolicy.rotation_days} onChange={(_, s) => setLapsPolicy({ ...lapsPolicy, rotation_days: Number(s.value) || 30 })} />
                      <Toggle id="laps-en" size="sm" labelText={t('secad.chip.enabled')} toggled={lapsPolicy.enabled} onToggle={(v) => setLapsPolicy({ ...lapsPolicy, enabled: v })} />
                    </div>
                    <Button kind="primary" size="sm" renderIcon={Save} onClick={() => void handleSaveLapsPolicy()}>
                      Save LAPS Policy
                    </Button>
                  </div>
                </Tile>
              )}

              <TableContainer title={t('secad.laps.title')}>
                <Table size="sm">
                  <TableHead>
                    <TableRow>
                      <TableHeader>{t('common.hostname')}</TableHeader>
                      <TableHeader>{t('secad.tab.local_users')}</TableHeader>
                      <TableHeader>{t('secad.tab.laps')}</TableHeader>
                      <TableHeader>{t('common.actions')}</TableHeader>
                    </TableRow>
                  </TableHead>
                  <TableBody>
                    {luRows.map((r) => (
                      <TableRow key={r.agent_id}>
                        <TableCell>
                          <strong>{r.hostname}</strong>{' '}
                          <Tag size="sm" type={r.online ? 'green' : 'cool-gray'}>{r.online ? 'Online' : 'Offline'}</Tag>
                        </TableCell>
                        <TableCell className="rmm-mono">{r.user_count} users · {r.admin_count} admins</TableCell>
                        <TableCell>
                          <Tag size="sm" type={r.laps_has_password ? 'green' : 'warm-gray'}>
                            {r.laps_has_password ? `Vaulted (${r.laps_managed_username})` : r.laps_status || 'Unconfigured'}
                          </Tag>
                        </TableCell>
                        <TableCell>
                          <div className="rmm-row" style={{ gap: '0.25rem' }}>
                            <Button kind="ghost" size="sm" onClick={() => void openLocalUsers(r.agent_id, r.hostname)}>{t('secad.tab.users')}</Button>
                            <Button
                              kind="ghost"
                              size="sm"
                              disabled={!r.online}
                              onClick={async () => {
                                const res = await apiJSON<{ job?: Job }>(`/api/v1/agents/${encodeURIComponent(r.agent_id)}/local-users/scan`, { method: 'POST' });
                                notify('success', t('secad.notify.scan_dispatched'));
                                if (res.job) openJobInDrawer(res.job);
                              }}
                            >
                              Scan
                            </Button>
                            <Button kind="tertiary" size="sm" disabled={!r.online} onClick={() => void handleRotateLaps(r.agent_id)}>{t('secad.action.rotate_laps')}</Button>
                            {r.laps_has_password && (
                              <Button kind="secondary" size="sm" renderIcon={Password} onClick={() => void handleRevealLaps(r.agent_id)}>{t('common.reveal')}</Button>
                            )}
                          </div>
                        </TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              </TableContainer>
            </Stack>
          </TabPanel>

          <TabPanel>
            <Stack gap={4}>
              <TableContainer title={t('secad.encryption.title')}>
                <Table size="sm">
                  <TableHead>
                    <TableRow>
                      <TableHeader>{t('common.hostname')}</TableHeader>
                      <TableHeader>{t('secad.tab.deviations')}</TableHeader>
                      <TableHeader>{t('secad.tab.encryption')}</TableHeader>
                      <TableHeader>{t('secad.tab.escrow')}</TableHeader>
                      <TableHeader>{t('common.actions')}</TableHeader>
                    </TableRow>
                  </TableHead>
                  <TableBody>
                    {blRows.map((b) => (
                      <TableRow key={b.agent_id}>
                        <TableCell>
                          <div style={{ display: 'flex', alignItems: 'center', gap: '0.4rem' }}>
                            <strong>{b.hostname || b.agent_id.slice(0, 8)}</strong>
                            {b.os_encrypted && (
                              <DiskEncryptionBadge
                                compact
                                title={`BitLocker / Disk Encryption enabled (${b.compliance_state || 'encrypted'})`}
                              />
                            )}
                          </div>
                        </TableCell>
                        <TableCell>
                          {!b.tpm_ready ? (
                            <Tag size="sm" type="warm-gray">
                              ⚠ {b.tpm_present ? 'TPM Not Ready' : 'No TPM'}
                            </Tag>
                          ) : (
                            <span style={{ fontSize: '0.75rem', color: 'var(--cds-text-secondary)' }}>—</span>
                          )}
                        </TableCell>
                        <TableCell>
                          {b.os_encrypted ? (
                            <span style={{ fontSize: '0.8125rem', color: 'var(--cds-text-secondary)' }}>
                              {b.compliance_state || 'encrypted'}
                            </span>
                          ) : (
                            <Tag size="sm" type="warm-gray">⚠ {b.compliance_state || 'unencrypted'}</Tag>
                          )}
                        </TableCell>
                        <TableCell className="rmm-mono">{b.ad_escrow_count}</TableCell>
                        <TableCell>
                          <div className="rmm-row" style={{ gap: '0.25rem' }}>
                            <Button kind="ghost" size="sm" disabled={!b.online} onClick={() => void handleBitLockerAction(b.agent_id, 'scan')}>{t('common.scan')}</Button>
                            <Button kind="tertiary" size="sm" disabled={!b.online} renderIcon={Locked} onClick={() => void handleBitLockerAction(b.agent_id, 'setup')}>{t('secad.action.enable')}</Button>
                            <Button kind="ghost" size="sm" disabled={!b.online} onClick={() => void handleBitLockerAction(b.agent_id, 'backup-ad')}>{t('secad.action.backup_ad')}</Button>
                            <Button kind="ghost" size="sm" disabled={!b.online} onClick={() => void handleBitLockerAction(b.agent_id, 'rotate')}>{t('secad.action.rotate')}</Button>
                          </div>
                        </TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              </TableContainer>

              <TableContainer title={t('secad.escrow.title')}>
                <div style={{ padding: '0.75rem 1rem', borderBottom: '1px solid var(--cds-border-subtle-01)' }}>
                  <Button
                    kind="secondary"
                    size="sm"
                    renderIcon={Renew}
                    onClick={async () => {
                      const res = await apiJSON<{ job?: Job }>('/api/v1/ad/bitlocker/sync', {
                        method: 'POST',
                        body: JSON.stringify({ org_id: selectedOrgId }),
                      });
                      notify('success', t('secad.notify.escrow_sync_dispatched'));
                      if (res.job) openJobInDrawer(res.job);
                    }}
                  >
                    Sync Escrow from AD
                  </Button>
                </div>
                <Table size="sm">
                  <TableHead>
                    <TableRow>
                      <TableHeader>{t('secad.col.computer')}</TableHeader>
                      <TableHeader>{t('secad.col.recovery_key_id')}</TableHeader>
                      <TableHeader>{t('secad.col.created_in_ad')}</TableHeader>
                      <TableHeader>{t('common.action')}</TableHeader>
                    </TableRow>
                  </TableHead>
                  <TableBody>
                    {escrowKeys.length === 0 ? (
                      <TableRow><TableCell colSpan={4}>{t('secad.empty.escrow')}</TableCell></TableRow>
                    ) : (
                      escrowKeys.map((k) => (
                        <TableRow key={k.id}>
                          <TableCell><strong>{k.computer_name}</strong></TableCell>
                          <TableCell className="rmm-mono">{k.recovery_key_id}</TableCell>
                          <TableCell>{k.created_at_ad ? formatRelativeTime(k.created_at_ad) : '-'}</TableCell>
                          <TableCell>
                            <Button kind="secondary" size="sm" renderIcon={Password} onClick={() => void handleRevealEscrowKey(k)}>
                              Reveal Key
                            </Button>
                          </TableCell>
                        </TableRow>
                      ))
                    )}
                  </TableBody>
                </Table>
              </TableContainer>
            </Stack>
          </TabPanel>

          <TabPanel>
            <Stack gap={4}>
              <Tile>
                <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: '0.5rem' }}>
                  <div>
                    <strong>{adDir?.domain_name || 'AD Directory Not Synced'}</strong>
                    <div style={{ fontSize: '0.75rem', color: 'var(--cds-text-secondary)' }}>
                      PDC: {adDir?.health?.pdc_emulator || '-'} · Last sync: {adDir?.synced_at ? formatRelativeTime(adDir.synced_at) : 'Never'}
                    </div>
                  </div>
                  <div className="rmm-row">
                    <Button kind="primary" size="sm" renderIcon={Search} onClick={() => void handleAdSync()}>
                      Sync AD Directory
                    </Button>
                    <Button
                      kind="secondary"
                      size="sm"
                      onClick={async () => {
                        await apiJSON('/api/v1/ad/directory/privileged-baseline', {
                          method: 'PUT',
                          body: JSON.stringify({ org_id: selectedOrgId, use_current: true }),
                        });
                        notify('success', t('secad.notify.gpo_snapshot'));
                        await loadAll();
                      }}
                    >
                      Snapshot Privileged Baseline
                    </Button>
                  </div>
                </div>
              </Tile>

              <div className="rmm-grid-2">
                <TableContainer title={`AD Users (${adDir?.users?.length ?? 0})`}>
                  <Table size="sm">
                    <TableHead>
                      <TableRow>
                        <TableHeader>{t('secad.col.sam_name')}</TableHeader>
                        <TableHeader>{t('common.state')}</TableHeader>
                        <TableHeader>{t('common.actions')}</TableHeader>
                      </TableRow>
                    </TableHead>
                    <TableBody>
                      {(adDir?.users || []).slice(0, 50).map((u) => (
                        <TableRow key={u.sam_account_name}>
                          <TableCell>
                            <div className="rmm-mono" style={{ fontWeight: 600 }}>{u.sam_account_name}</div>
                            <div style={{ fontSize: '0.75rem', color: 'var(--cds-text-secondary)' }}>{u.display_name}</div>
                          </TableCell>
                          <TableCell>
                            <Tag size="sm" type={u.enabled ? 'green' : 'red'}>{u.enabled ? 'Enabled' : 'Disabled'}</Tag>
                            {u.locked_out && <Tag size="sm" type="warm-gray">{t('secad.col.locked')}</Tag>}
                          </TableCell>
                          <TableCell>
                            <Button
                              kind="ghost"
                              size="sm"
                              onClick={async () => {
                                const act = u.locked_out ? 'unlock' : u.enabled ? 'disable' : 'enable';
                                await apiJSON('/api/v1/ad/users/action', {
                                  method: 'POST',
                                  body: JSON.stringify({ org_id: selectedOrgId, sam_account_name: u.sam_account_name, action: act }),
                                });
                                notify('success', `AD user ${act} dispatched`, u.sam_account_name);
                              }}
                            >
                              {u.locked_out ? 'Unlock' : u.enabled ? 'Disable' : 'Enable'}
                            </Button>
                          </TableCell>
                        </TableRow>
                      ))}
                    </TableBody>
                  </Table>
                </TableContainer>

                <TableContainer title={`GPOs (${adDir?.gpos?.length ?? 0}) & Backups (${gpoBackups.length})`}>
                  <Table size="sm">
                    <TableHead>
                      <TableRow>
                        <TableHeader>{t('secad.col.gpo_name')}</TableHeader>
                        <TableHeader>{t('common.status')}</TableHeader>
                        <TableHeader>{t('secad.col.backup')}</TableHeader>
                      </TableRow>
                    </TableHead>
                    <TableBody>
                      {(adDir?.gpos || []).slice(0, 30).map((g) => (
                        <TableRow key={g.guid}>
                          <TableCell>{g.name}</TableCell>
                          <TableCell>{g.status}</TableCell>
                          <TableCell>
                            <Button
                              kind="ghost"
                              size="sm"
                              onClick={async () => {
                                const res = await apiJSON<{ job?: Job }>('/api/v1/ad/gpo-backups', {
                                  method: 'POST',
                                  body: JSON.stringify({ org_id: selectedOrgId, gpo_guid: g.guid, gpo_name: g.name }),
                                });
                                notify('success', t('secad.notify.gpo_backup_dispatched'), g.name);
                                if (res.job) openJobInDrawer(res.job);
                              }}
                            >
                              Backup
                            </Button>
                          </TableCell>
                        </TableRow>
                      ))}
                      {gpoBackups.map((bk) => (
                        <TableRow key={bk.id}>
                          <TableCell><strong>{t('secad.label.backup')}</strong> {bk.gpo_name}</TableCell>
                          <TableCell className="rmm-mono">{formatBytes(bk.size_bytes)}</TableCell>
                          <TableCell>
                            <Button
                              kind="ghost"
                              size="sm"
                              renderIcon={Download}
                              onClick={async () => {
                                const res = await apiJSON<{ url: string }>(`/api/v1/ad/gpo-backups/${encodeURIComponent(bk.id)}/download`);
                                window.open(res.url, '_blank', 'noopener');
                              }}
                            >
                              Download
                            </Button>
                          </TableCell>
                        </TableRow>
                      ))}
                    </TableBody>
                  </Table>
                </TableContainer>
              </div>
            </Stack>
          </TabPanel>
        </TabPanels>
      </Tabs>

      <Modal
        open={Boolean(luModalAgent)}
        size="lg"
        passiveModal
        modalHeading={`Local Users — ${luModalAgent?.hostname || ''}`}
        onRequestClose={() => setLuModalAgent(null)}
      >
        <Stack gap={4}>
          <div className="rmm-row" style={{ alignItems: 'flex-end' }}>
            <TextInput id="new-lu-name" size="sm" labelText={t('secad.users.new_username')} value={newLuName} onChange={(e) => setNewLuName(e.target.value)} />
            <TextInput id="new-lu-grps" size="sm" labelText={t('secad.users.groups_csv')} value={newLuGroups} onChange={(e) => setNewLuGroups(e.target.value)} />
            <Button kind="primary" size="sm" renderIcon={Add} onClick={() => void handleCreateLocalUser()}>
              Create User
            </Button>
          </div>
          <Table size="sm">
            <TableHead>
              <TableRow>
                <TableHeader>{t('secad.col.username')}</TableHeader>
                <TableHeader>{t('common.status')}</TableHeader>
                <TableHeader>{t('secad.col.groups')}</TableHeader>
                <TableHeader>{t('common.actions')}</TableHeader>
              </TableRow>
            </TableHead>
            <TableBody>
              {luUsers.map((u) => (
                <TableRow key={u.username}>
                  <TableCell className="rmm-mono">
                    {u.username} {u.is_admin && <Tag size="sm" type="red">{t('secad.col.admin')}</Tag>}
                  </TableCell>
                  <TableCell>
                    <Tag size="sm" type={u.enabled ? 'green' : 'cool-gray'}>{u.enabled ? 'Enabled' : 'Disabled'}</Tag>
                  </TableCell>
                  <TableCell>{(u.groups || []).join(', ')}</TableCell>
                  <TableCell>
                    <div className="rmm-row" style={{ gap: '0.25rem' }}>
                      <Button kind="ghost" size="sm" onClick={() => void handleLocalUserAction(u.username, u.enabled ? 'disable' : 'enable')}>
                        {u.enabled ? 'Disable' : 'Enable'}
                      </Button>
                      <Button kind="ghost" size="sm" onClick={() => void handleLocalUserAction(u.username, 'reset_password')}>
                        Reset PW
                      </Button>
                    </div>
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </Stack>
      </Modal>

      <Modal
        open={Boolean(secretModal)}
        passiveModal
        modalHeading={secretModal?.title || 'Audited Secret'}
        onRequestClose={() => setSecretModal(null)}
      >
        {secretModal && (
          <Stack gap={4}>
            {secretModal.subtitle && (
              <InlineNotification kind="warning" lowContrast hideCloseButton title={t('secad.action.audited_reveal')} subtitle={secretModal.subtitle} />
            )}
            <div className="rmm-row" style={{ alignItems: 'flex-end' }}>
              <div style={{ flex: 1 }}>
                <TextInput id="sec-val" labelText={secretModal.label} readOnly value={secretModal.value} className="rmm-mono" />
              </div>
              <Button
                kind="primary"
                size="md"
                renderIcon={Copy}
                onClick={() => {
                  void navigator.clipboard.writeText(secretModal.value);
                  notify('success', t('secad.notify.secret_copied'));
                }}
              >
                Copy
              </Button>
            </div>
          </Stack>
        )}
      </Modal>
    </div>
  );
}
