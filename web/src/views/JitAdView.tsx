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
import { Add, Checkmark, Close, Copy, Password, Renew, Save, Search } from '@carbon/icons-react';
import { apiJSON, formatRelativeTime } from '../api/client';
import type { Job } from '../api/types';
import { PageHelpLink } from '../components/PageHelpLink';
import { useConsole } from '../context/ConsoleContext';
import { useI18n } from '../i18n';

interface RolePreset {
  id: string;
  name: string;
  description: string;
  groups: string[];
  tier0: boolean;
}

interface ADConnectorCandidate {
  agent_id: string;
  hostname: string;
  domain_name: string;
  domain_role: string;
  is_domain_controller: boolean;
  online: boolean;
}

interface TenantADConfig {
  org_id: string;
  org_name?: string;
  connector_agent_id?: string;
  connector_hostname?: string;
  enabled: boolean;
  ad_status: string;
  domain_name: string;
  domain_dn: string;
  jit_ou_dn: string;
  account_prefix: string;
  default_ttl_minutes: number;
  max_ttl_minutes: number;
  expiry_action: string;
  require_tier0_approval: boolean;
  restrict_workstations: boolean;
  candidates?: ADConnectorCandidate[];
  last_discovered_at?: string;
  last_discovery_error?: string;
}

interface JITADSession {
  id: string;
  org_id: string;
  org_name?: string;
  requester_actor: string;
  approver_actor?: string;
  reason: string;
  sam_account_name: string;
  user_principal_name: string;
  domain_name: string;
  role_preset?: string;
  groups: string[];
  is_tier0: boolean;
  status: string;
  ttl_minutes: number;
  expires_at: string;
  created_at: string;
}

interface RevealedCred {
  sessionId: string;
  sam_account_name: string;
  user_principal_name: string;
  domain_name: string;
  password: string;
  expires_at: string;
}

export function JitAdView() {
  const { orgs, openJobInDrawer, notify } = useConsole();
  const { t } = useI18n();

  const [presets, setPresets] = useState<RolePreset[]>([]);
  const [sessions, setSessions] = useState<JITADSession[]>([]);
  const [selectedOrgId, setSelectedOrgId] = useState('');
  const [adConfig, setAdConfig] = useState<TenantADConfig | null>(null);
  const [busy, setBusy] = useState(false);

  // Request session modal
  const [reqOpen, setReqOpen] = useState(false);
  const [reqPreset, setReqPreset] = useState('');
  const [reqTTL, setReqTTL] = useState(60);
  const [reqReason, setReqReason] = useState('');
  const [reqWorkstations, setReqWorkstations] = useState('');

  // Revealed secret modal
  const [revealed, setRevealed] = useState<RevealedCred | null>(null);

  useEffect(() => {
    if (!selectedOrgId && orgs.length > 0) setSelectedOrgId(orgs[0].id);
  }, [orgs, selectedOrgId]);

  const loadAll = useCallback(async () => {
    setBusy(true);
    try {
      const [pr, sess] = await Promise.all([
        apiJSON<RolePreset[]>('/api/v1/jit-ad/presets').catch(() => []),
        apiJSON<JITADSession[]>('/api/v1/jit-ad/sessions').catch(() => []),
      ]);
      setPresets(pr || []);
      if (!reqPreset && pr.length > 0) setReqPreset(pr[0].id);
      setSessions(sess || []);
      if (selectedOrgId) {
        const cfg = await apiJSON<TenantADConfig>(`/api/v1/organizations/${encodeURIComponent(selectedOrgId)}/ad-config`).catch(() => null);
        setAdConfig(cfg);
      }
    } finally {
      setBusy(false);
    }
  }, [selectedOrgId, reqPreset]);

  useEffect(() => {
    void loadAll();
  }, [loadAll]);

  const handleSaveConfig = async () => {
    if (!selectedOrgId || !adConfig) return;
    try {
      const updated = await apiJSON<TenantADConfig>(`/api/v1/organizations/${encodeURIComponent(selectedOrgId)}/ad-config`, {
        method: 'PUT',
        body: JSON.stringify(adConfig),
      });
      setAdConfig(updated);
      notify('success', t('jitad.notify.config_saved'));
    } catch (ex) {
      notify('error', t('jitad.notify.save_failed'), ex instanceof Error ? ex.message : String(ex));
    }
  };

  const handleDiscover = async () => {
    if (!selectedOrgId) return;
    try {
      const res = await apiJSON<{ job?: Job }>(`/api/v1/organizations/${encodeURIComponent(selectedOrgId)}/ad-config/discover`, {
        method: 'POST',
      });
      notify('success', t('jitad.notify.discovery_dispatched'));
      if (res.job) openJobInDrawer(res.job);
    } catch (ex) {
      notify('error', t('jitad.notify.discovery_failed'), ex instanceof Error ? ex.message : String(ex));
    }
  };

  const handleRequestSession = async () => {
    if (!reqReason.trim()) return notify('warning', t('jitad.notify.reason_required'));
    try {
      const res = await apiJSON<{ approval_required?: boolean; session: JITADSession; job?: Job }>('/api/v1/jit-ad/sessions', {
        method: 'POST',
        body: JSON.stringify({
          org_id: selectedOrgId,
          role_preset: reqPreset,
          ttl_minutes: reqTTL,
          reason: reqReason.trim(),
          target_workstations: reqWorkstations.split(',').map((s) => s.trim()).filter(Boolean),
        }),
      });
      notify(
        'success',
        res.approval_required
          ? t('jitad.notify.session_pending_approval')
          : t('jitad.notify.session_provisioning'),
        res.session.sam_account_name,
      );
      if (res.job) openJobInDrawer(res.job);
      setReqOpen(false);
      setReqReason('');
      await loadAll();
    } catch (ex) {
      notify('error', t('jitad.notify.request_failed'), ex instanceof Error ? ex.message : String(ex));
    }
  };

  const handleSessionAction = async (id: string, action: 'approve' | 'reject' | 'extend' | 'revoke') => {
    try {
      const body = action === 'extend' ? JSON.stringify({ add_minutes: 30 }) : '{}';
      const res = await apiJSON<{ job?: Job }>(`/api/v1/jit-ad/sessions/${encodeURIComponent(id)}/${action}`, {
        method: 'POST',
        body,
      });
      const actionKeys = {
        approve: 'jitad.notify.session_approved',
        reject: 'jitad.notify.session_rejected',
        extend: 'jitad.notify.session_extended',
        revoke: 'jitad.notify.session_revoked',
      } as const;
      notify('success', t(actionKeys[action]));
      if (res.job) openJobInDrawer(res.job);
      await loadAll();
    } catch (ex) {
      notify('error', t('jitad.notify.action_failed', { action }), ex instanceof Error ? ex.message : String(ex));
    }
  };

  const handleReveal = async (id: string) => {
    try {
      const res = await apiJSON<Omit<RevealedCred, 'sessionId'>>(`/api/v1/jit-ad/sessions/${encodeURIComponent(id)}/reveal`, {
        method: 'POST',
      });
      setRevealed({ ...res, sessionId: id });
    } catch (ex) {
      notify('error', t('jitad.notify.reveal_failed'), ex instanceof Error ? ex.message : String(ex));
    }
  };

  const handleBurn = async () => {
    if (!revealed) return;
    try {
      await apiJSON(`/api/v1/jit-ad/sessions/${encodeURIComponent(revealed.sessionId)}/burn`, { method: 'POST' });
      notify('info', t('jitad.notify.burned'));
      setRevealed(null);
    } catch (ex) {
      notify('error', t('jitad.notify.burn_failed'), ex instanceof Error ? ex.message : String(ex));
    }
  };

  return (
    <div>
      <div className="rmm-page-header">
        <div>
          <div style={{ display: 'flex', alignItems: 'center', gap: '0.5rem', flexWrap: 'wrap' }}>
            <h1 className="rmm-page-title">{t('jitad.title')}</h1>
            <PageHelpLink viewId="jitad" />
          </div>
          <p className="rmm-page-subtitle">{t('jitad.subtitle')}</p>
        </div>
        <div className="rmm-row">
          <Button kind="primary" size="md" renderIcon={Add} onClick={() => setReqOpen(true)}>
            {t('jitad.action.request_session')}
          </Button>
          <Button kind="ghost" size="md" renderIcon={Renew} disabled={busy} onClick={() => void loadAll()}>
            {t('common.refresh')}
          </Button>
        </div>
      </div>

      <Tabs>
        <TabList aria-label={t('jitad.aria.tabs')}>
          <Tab>{t('jitad.tab.sessions', { count: sessions.length })}</Tab>
          <Tab>{t('jitad.section.connector')}</Tab>
        </TabList>

        <TabPanels>
          <TabPanel>
            <TableContainer title={t('jitad.sessions.title')}>
              <Table size="sm">
                <TableHead>
                  <TableRow>
                    <TableHeader>{t('jitad.col.account_domain')}</TableHeader>
                    <TableHeader>{t('jitad.col.role_requester')}</TableHeader>
                    <TableHeader>{t('common.status')}</TableHeader>
                    <TableHeader>{t('jitad.col.expires')}</TableHeader>
                    <TableHeader>{t('common.actions')}</TableHeader>
                  </TableRow>
                </TableHead>
                <TableBody>
                  {sessions.length === 0 ? (
                    <TableRow><TableCell colSpan={5}>{t('jitad.empty.sessions')}</TableCell></TableRow>
                  ) : (
                    sessions.map((s) => (
                      <TableRow key={s.id}>
                        <TableCell>
                          <div className="rmm-mono" style={{ fontWeight: 600 }}>{s.sam_account_name}</div>
                          <div style={{ fontSize: '0.75rem', color: 'var(--cds-text-secondary)' }}>{s.domain_name}</div>
                        </TableCell>
                        <TableCell>
                          <div>
                            {s.role_preset || (s.groups || []).join(', ')}{' '}
                            {s.is_tier0 && <Tag size="sm" type="red">Tier-0</Tag>}
                          </div>
                          <div style={{ fontSize: '0.75rem', color: 'var(--cds-text-secondary)' }}>
                            {s.requester_actor} — {s.reason}
                          </div>
                        </TableCell>
                        <TableCell>
                          <Tag size="sm" type={s.status === 'active' ? 'green' : s.status === 'pending_approval' ? 'warm-gray' : s.status === 'failed' ? 'red' : 'cool-gray'}>
                            {s.status}
                          </Tag>
                        </TableCell>
                        <TableCell>{formatRelativeTime(s.expires_at)}</TableCell>
                        <TableCell>
                          <div className="rmm-row" style={{ gap: '0.25rem' }}>
                            {s.status === 'pending_approval' && (
                              <>
                                <Button kind="primary" size="sm" renderIcon={Checkmark} onClick={() => void handleSessionAction(s.id, 'approve')}>{t('jitad.action.approve')}</Button>
                                <Button kind="danger--ghost" size="sm" renderIcon={Close} onClick={() => void handleSessionAction(s.id, 'reject')}>{t('jitad.action.reject')}</Button>
                              </>
                            )}
                            {s.status === 'active' && (
                              <>
                                <Button kind="secondary" size="sm" renderIcon={Password} onClick={() => void handleReveal(s.id)}>{t('common.reveal')}</Button>
                                <Button kind="ghost" size="sm" onClick={() => void handleSessionAction(s.id, 'extend')}>+30m</Button>
                                <Button kind="danger--ghost" size="sm" onClick={() => void handleSessionAction(s.id, 'revoke')}>{t('jitad.action.revoke')}</Button>
                              </>
                            )}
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
            <Tile>
              <Stack gap={4}>
                <div className="rmm-row" style={{ justifyContent: 'space-between', alignItems: 'flex-end' }}>
                  <Select id="adcfg-org" labelText={t('common.organization')} value={selectedOrgId} onChange={(e) => setSelectedOrgId(e.target.value)}>
                    {orgs.map((o) => <SelectItem key={o.id} value={o.id} text={o.name} />)}
                  </Select>
                  <div className="rmm-row">
                    <Button kind="secondary" size="md" renderIcon={Search} onClick={() => void handleDiscover()}>
                      {t('jitad.action.discover')}
                    </Button>
                    <Button kind="primary" size="md" renderIcon={Save} onClick={() => void handleSaveConfig()}>
                      {t('jitad.action.save_config')}
                    </Button>
                  </div>
                </div>

                {adConfig && (
                  <>
                    <div className="rmm-grid-2">
                      <Select
                        id="adcfg-conn"
                        labelText={t('jitad.section.dc')}
                        value={adConfig.connector_agent_id || ''}
                        onChange={(e) => setAdConfig({ ...adConfig, connector_agent_id: e.target.value })}
                      >
                        <SelectItem value="" text={t('jitad.form.select_connector')} />
                        {(adConfig.candidates || []).map((c) => (
                          <SelectItem
                            key={c.agent_id}
                            value={c.agent_id}
                            text={`${c.hostname} (${c.is_domain_controller ? 'DC' : c.domain_role} · ${c.online ? t('common.online') : t('common.offline')})`}
                          />
                        ))}
                      </Select>
                      <TextInput id="adcfg-dom" labelText={t('jitad.form.domain_name')} value={adConfig.domain_name || ''} onChange={(e) => setAdConfig({ ...adConfig, domain_name: e.target.value })} />
                    </div>
                    <div className="rmm-grid-2">
                      <TextInput id="adcfg-ou" labelText={t('jitad.form.ou_dn')} value={adConfig.jit_ou_dn || ''} onChange={(e) => setAdConfig({ ...adConfig, jit_ou_dn: e.target.value })} />
                      <TextInput id="adcfg-pref" labelText={t('jitad.form.prefix')} value={adConfig.account_prefix || 'jit-'} onChange={(e) => setAdConfig({ ...adConfig, account_prefix: e.target.value })} />
                    </div>
                    <div className="rmm-grid-2">
                      <NumberInput id="adcfg-ttl" label={t('jitad.form.default_ttl')} value={adConfig.default_ttl_minutes || 60} onChange={(_, s) => setAdConfig({ ...adConfig, default_ttl_minutes: Number(s.value) || 60 })} />
                      <Select id="adcfg-exp" labelText={t('jitad.form.expiry_action')} value={adConfig.expiry_action || 'delete'} onChange={(e) => setAdConfig({ ...adConfig, expiry_action: e.target.value })}>
                        <SelectItem value="delete" text={t('jitad.form.expiry_delete')} />
                        <SelectItem value="disable" text={t('jitad.form.expiry_disable')} />
                      </Select>
                    </div>
                    <div className="rmm-row">
                      <Toggle id="adcfg-en" labelText={t('jitad.form.enabled')} toggled={adConfig.enabled} onToggle={(v) => setAdConfig({ ...adConfig, enabled: v })} />
                      <Toggle id="adcfg-t0" labelText={t('jitad.form.four_eyes')} toggled={adConfig.require_tier0_approval} onToggle={(v) => setAdConfig({ ...adConfig, require_tier0_approval: v })} />
                      <Toggle id="adcfg-rw" labelText={t('jitad.form.restrict_workstations')} toggled={adConfig.restrict_workstations} onToggle={(v) => setAdConfig({ ...adConfig, restrict_workstations: v })} />
                    </div>
                  </>
                )}
              </Stack>
            </Tile>
          </TabPanel>
        </TabPanels>
      </Tabs>

      <Modal
        open={reqOpen}
        modalHeading={t('jitad.modal.request_title')}
        primaryButtonText={t('jitad.modal.request_submit')}
        secondaryButtonText={t('common.cancel')}
        onRequestClose={() => setReqOpen(false)}
        onRequestSubmit={() => void handleRequestSession()}
      >
        <Stack gap={4}>
          <Select id="req-org" labelText={t('common.organization')} value={selectedOrgId} onChange={(e) => setSelectedOrgId(e.target.value)}>
            {orgs.map((o) => <SelectItem key={o.id} value={o.id} text={o.name} />)}
          </Select>
          <Select id="req-preset" labelText={t('jitad.form.role_preset')} value={reqPreset} onChange={(e) => setReqPreset(e.target.value)}>
            {presets.map((p) => (
              <SelectItem key={p.id} value={p.id} text={`${p.name}${p.tier0 ? ' [Tier-0]' : ''}`} />
            ))}
          </Select>
          <NumberInput id="req-ttl" label="Session Duration (minutes)" min={15} max={480} value={reqTTL} onChange={(_, s) => setReqTTL(Number(s.value) || 60)} />
          <TextInput id="req-ws" labelText={t('jitad.form.target_workstations')} value={reqWorkstations} onChange={(e) => setReqWorkstations(e.target.value)} />
          <TextInput id="req-reason" labelText={t('jitad.form.ticket')} value={reqReason} onChange={(e) => setReqReason(e.target.value)} />
        </Stack>
      </Modal>

      <Modal
        open={Boolean(revealed)}
        passiveModal
        modalHeading={t('jitad.modal.reveal_title')}
        onRequestClose={() => setRevealed(null)}
      >
        {revealed && (
          <Stack gap={4}>
            <InlineNotification
              kind="warning"
              lowContrast
              hideCloseButton
              title={t('jitad.action.reveal')}
              subtitle={t('jitad.modal.reveal_subtitle', { time: formatRelativeTime(revealed.expires_at) })}
            />
            <TextInput id="rev-upn" labelText={t('jitad.col.upn_username')} readOnly value={revealed.user_principal_name || revealed.sam_account_name} className="rmm-mono" />
            <div className="rmm-row" style={{ alignItems: 'flex-end' }}>
              <div style={{ flex: 1 }}>
                <TextInput id="rev-pwd" labelText={t('jitad.col.ephemeral_password')} readOnly value={revealed.password} className="rmm-mono" />
              </div>
              <Button
                kind="secondary"
                size="md"
                renderIcon={Copy}
                onClick={() => {
                  void navigator.clipboard.writeText(revealed.password);
                  notify('success', t('jitad.notify.password_copied'));
                }}
              >
                {t('common.copy')}
              </Button>
            </div>
            <Button kind="danger" size="sm" onClick={() => void handleBurn()}>
              {t('jitad.action.burn')}
            </Button>
          </Stack>
        )}
      </Modal>
    </div>
  );
}
