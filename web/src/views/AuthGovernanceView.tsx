import { useCallback, useEffect, useState } from 'react';
import {
  Button,
  InlineNotification,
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
  TextInput,
  Tile,
  Toggle,
} from '@carbon/react';
import { Add, Checkmark, Close, Edit, Renew, Save, TrashCan } from '@carbon/icons-react';
import { apiJSON, formatRelativeTime } from '../api/client';
import type { Job } from '../api/types';
import { PageHelpLink } from '../components/PageHelpLink';
import { useConsole } from '../context/ConsoleContext';
import { useI18n } from '../i18n';

interface OIDCProvider {
  id: string;
  name: string;
  slug: string;
  issuer_url: string;
  client_id: string;
  has_client_secret: boolean;
  redirect_url: string;
  scopes: string;
  group_claim: string;
  admin_groups: string[];
  operator_groups: string[];
  viewer_groups: string[];
  default_role: string;
  auto_provision: boolean;
  enabled: boolean;
}

interface ConsoleUser {
  id: string;
  email: string;
  display_name: string;
  role: string;
  auth_source: string;
  oidc_provider_name?: string;
  allowed_org_ids: string[];
  enabled: boolean;
  last_login_at?: string;
  created_at: string;
}

interface AuthSettings {
  enforce_auth: boolean;
  allow_local_login: boolean;
  require_script_approval: boolean;
  script_approval_min_targets: number;
  session_ttl_hours: number;
}

interface ScriptApproval {
  id: string;
  org_name?: string;
  requester_actor: string;
  reviewer_actor?: string;
  status: string;
  decision_note?: string;
  script_name: string;
  shell: string;
  run_as: string;
  script_body: string;
  script_sha256: string;
  target_summary: string;
  created_at: string;
  reviewed_at?: string;
}

interface AuditLogEntry {
  id: string;
  org_name?: string;
  actor: string;
  action: string;
  target_type: string;
  target_id: string;
  details: unknown;
  created_at: string;
}

export function AuthGovernanceView() {
  const { openJobInDrawer, refreshAll, notify } = useConsole();
  const { t } = useI18n();

  const [settings, setSettings] = useState<AuthSettings>({
    enforce_auth: false,
    allow_local_login: true,
    require_script_approval: false,
    script_approval_min_targets: 5,
    session_ttl_hours: 12,
  });
  const [providers, setProviders] = useState<OIDCProvider[]>([]);
  const [users, setUsers] = useState<ConsoleUser[]>([]);
  const [approvals, setApprovals] = useState<ScriptApproval[]>([]);
  const [auditLogs, setAuditLogs] = useState<AuditLogEntry[]>([]);
  const [approvalFilter, setApprovalFilter] = useState('pending');
  const [auditQuery, setAuditQuery] = useState('');
  const [busy, setBusy] = useState(false);

  // OIDC modal
  const [oidcModalOpen, setOidcModalOpen] = useState(false);
  const [editingOidcId, setEditingOidcId] = useState<string | null>(null);
  const [oidcForm, setOidcForm] = useState({
    name: '',
    slug: '',
    issuer_url: '',
    client_id: '',
    client_secret: '',
    redirect_url: '',
    scopes: 'openid profile email groups',
    group_claim: 'groups',
    admin_groups: '',
    operator_groups: '',
    viewer_groups: '',
    default_role: 'viewer',
    auto_provision: true,
    enabled: true,
  });
  const [probeMsg, setProbeMsg] = useState<string>('');

  // User modal
  const [userModalOpen, setUserModalOpen] = useState(false);
  const [editingUserId, setEditingUserId] = useState<string | null>(null);
  const [userForm, setUserForm] = useState({
    email: '',
    display_name: '',
    role: 'operator',
    password: '',
    enabled: true,
  });

  // Approval review modal
  const [reviewItem, setReviewItem] = useState<ScriptApproval | null>(null);
  const [reviewNote, setReviewNote] = useState('');

  const loadAll = useCallback(async () => {
    setBusy(true);
    try {
      const aqs = new URLSearchParams({ limit: '150' });
      if (auditQuery.trim()) aqs.set('q', auditQuery.trim());
      const apqs = approvalFilter !== 'all' ? `?status=${encodeURIComponent(approvalFilter)}` : '';
      const [st, pr, us, ap, au] = await Promise.all([
        apiJSON<AuthSettings>('/api/v1/auth/settings').catch(() => null),
        apiJSON<OIDCProvider[]>('/api/v1/auth/providers').catch(() => []),
        apiJSON<ConsoleUser[]>('/api/v1/auth/users').catch(() => []),
        apiJSON<ScriptApproval[]>(`/api/v1/approvals${apqs}`).catch(() => []),
        apiJSON<AuditLogEntry[]>(`/api/v1/audit-logs?${aqs.toString()}`).catch(() => []),
      ]);
      if (st) setSettings(st);
      setProviders(pr || []);
      setUsers(us || []);
      setApprovals(ap || []);
      setAuditLogs(au || []);
    } finally {
      setBusy(false);
    }
  }, [approvalFilter, auditQuery]);

  useEffect(() => {
    void loadAll();
  }, [loadAll]);

  const handleSaveSettings = async () => {
    try {
      const updated = await apiJSON<AuthSettings>('/api/v1/auth/settings', {
        method: 'PUT',
        body: JSON.stringify(settings),
      });
      setSettings(updated);
      notify('success', t('authgov.notify.saved'));
      await refreshAll();
    } catch (ex) {
      notify('error', t('authgov.notify.save_failed'), ex instanceof Error ? ex.message : String(ex));
    }
  };

  const openCreateOidc = () => {
    setEditingOidcId(null);
    setProbeMsg('');
    setOidcForm({
      name: '',
      slug: '',
      issuer_url: '',
      client_id: '',
      client_secret: '',
      redirect_url: `${window.location.origin}/api/v1/auth/oidc/callback`,
      scopes: 'openid profile email groups',
      group_claim: 'groups',
      admin_groups: 'rmm-admins',
      operator_groups: 'rmm-operators',
      viewer_groups: 'rmm-viewers',
      default_role: 'viewer',
      auto_provision: true,
      enabled: true,
    });
    setOidcModalOpen(true);
  };

  const openEditOidc = (p: OIDCProvider) => {
    setEditingOidcId(p.id);
    setProbeMsg('');
    setOidcForm({
      name: p.name,
      slug: p.slug,
      issuer_url: p.issuer_url,
      client_id: p.client_id,
      client_secret: '',
      redirect_url: p.redirect_url || '',
      scopes: p.scopes || 'openid profile email groups',
      group_claim: p.group_claim || 'groups',
      admin_groups: (p.admin_groups || []).join(', '),
      operator_groups: (p.operator_groups || []).join(', '),
      viewer_groups: (p.viewer_groups || []).join(', '),
      default_role: p.default_role || 'viewer',
      auto_provision: p.auto_provision,
      enabled: p.enabled,
    });
    setOidcModalOpen(true);
  };

  const handleProbeDiscovery = async () => {
    if (!oidcForm.issuer_url.trim()) return;
    try {
      const res = await apiJSON<{ issuer: string; jwks_key_count: number; authorization_endpoint: string }>(
        '/api/v1/auth/providers/test-discovery',
        { method: 'POST', body: JSON.stringify({ issuer_url: oidcForm.issuer_url.trim() }) },
      );
      setProbeMsg(
        t('authgov.oidc.probe_verified', {
          issuer: res.issuer,
          keys: res.jwks_key_count,
          auth: res.authorization_endpoint,
        }),
      );
    } catch (ex) {
      setProbeMsg(t('authgov.oidc.discovery_error', { error: ex instanceof Error ? ex.message : String(ex) }));
    }
  };

  const splitCSV = (s: string) =>
    s
      .split(',')
      .map((x) => x.trim())
      .filter(Boolean);

  const handleSaveOidc = async () => {
    if (!oidcForm.name.trim() || !oidcForm.issuer_url.trim() || !oidcForm.client_id.trim()) {
      notify('warning', t('authgov.notify.missing_fields'), t('authgov.notify.missing_fields_detail'));
      return;
    }
    try {
      const payload = {
        ...oidcForm,
        admin_groups: splitCSV(oidcForm.admin_groups),
        operator_groups: splitCSV(oidcForm.operator_groups),
        viewer_groups: splitCSV(oidcForm.viewer_groups),
      };
      const url = editingOidcId
        ? `/api/v1/auth/providers/${encodeURIComponent(editingOidcId)}`
        : '/api/v1/auth/providers';
      await apiJSON(url, { method: editingOidcId ? 'PUT' : 'POST', body: JSON.stringify(payload) });
      notify(
        'success',
        editingOidcId ? t('authgov.notify.provider_updated') : t('authgov.notify.provider_created'),
        oidcForm.name,
      );
      setOidcModalOpen(false);
      await loadAll();
      await refreshAll();
    } catch (ex) {
      notify('error', t('authgov.notify.save_provider_failed'), ex instanceof Error ? ex.message : String(ex));
    }
  };

  const handleDeleteOidc = async (p: OIDCProvider) => {
    if (!window.confirm(t('authgov.confirm.delete_provider', { name: p.name }))) return;
    try {
      await apiJSON(`/api/v1/auth/providers/${encodeURIComponent(p.id)}`, { method: 'DELETE' });
      notify('success', t('authgov.notify.provider_deleted'), p.name);
      await loadAll();
    } catch (ex) {
      notify('error', t('authgov.notify.delete_failed'), ex instanceof Error ? ex.message : String(ex));
    }
  };

  const openCreateUser = () => {
    setEditingUserId(null);
    setUserForm({ email: '', display_name: '', role: 'operator', password: '', enabled: true });
    setUserModalOpen(true);
  };

  const openEditUser = (u: ConsoleUser) => {
    setEditingUserId(u.id);
    setUserForm({
      email: u.email,
      display_name: u.display_name || '',
      role: u.role,
      password: '',
      enabled: u.enabled,
    });
    setUserModalOpen(true);
  };

  const handleSaveUser = async () => {
    try {
      if (editingUserId) {
        await apiJSON(`/api/v1/auth/users/${encodeURIComponent(editingUserId)}`, {
          method: 'PUT',
          body: JSON.stringify({
            display_name: userForm.display_name,
            role: userForm.role,
            enabled: userForm.enabled,
            password: userForm.password || undefined,
          }),
        });
        notify('success', t('authgov.notify.user_updated'), userForm.email);
      } else {
        if (!userForm.email.trim() || !userForm.password) {
          notify('warning', t('authgov.notify.email_password_required'));
          return;
        }
        await apiJSON('/api/v1/auth/users', {
          method: 'POST',
          body: JSON.stringify({
            email: userForm.email.trim(),
            display_name: userForm.display_name.trim(),
            role: userForm.role,
            password: userForm.password,
          }),
        });
        notify('success', t('authgov.notify.user_created'), userForm.email);
      }
      setUserModalOpen(false);
      await loadAll();
    } catch (ex) {
      notify('error', t('authgov.notify.save_user_failed'), ex instanceof Error ? ex.message : String(ex));
    }
  };

  const handleDeleteUser = async (u: ConsoleUser) => {
    if (!window.confirm(t('users.confirm.delete', { email: u.email }))) return;
    try {
      await apiJSON(`/api/v1/auth/users/${encodeURIComponent(u.id)}`, { method: 'DELETE' });
      notify('success', t('authgov.notify.user_deleted'), u.email);
      await loadAll();
    } catch (ex) {
      notify('error', t('authgov.notify.delete_user_failed'), ex instanceof Error ? ex.message : String(ex));
    }
  };

  const handleDecision = async (decision: 'approve' | 'reject') => {
    if (!reviewItem) return;
    try {
      const res = await apiJSON<{ jobs?: Job[] }>(
        `/api/v1/approvals/${encodeURIComponent(reviewItem.id)}/${decision}`,
        { method: 'POST', body: JSON.stringify({ note: reviewNote }) },
      );
      notify(
        'success',
        decision === 'approve' ? t('authgov.notify.approved') : t('authgov.notify.rejected'),
        reviewItem.script_name,
      );
      if (res.jobs?.[0]) openJobInDrawer(res.jobs[0]);
      setReviewItem(null);
      setReviewNote('');
      await loadAll();
    } catch (ex) {
      notify('error', t('authgov.notify.decision_failed'), ex instanceof Error ? ex.message : String(ex));
    }
  };

  return (
    <div>
      <div className="rmm-page-header">
        <div>
          <div style={{ display: 'flex', alignItems: 'center', gap: '0.5rem', flexWrap: 'wrap' }}>
            <h1 className="rmm-page-title">{t('authgov.title')}</h1>
            <PageHelpLink viewId="auth" />
          </div>
          <p className="rmm-page-subtitle">{t('authgov.subtitle')}</p>
        </div>
        <Button kind="ghost" size="md" renderIcon={Renew} disabled={busy} onClick={() => void loadAll()}>
          {t('common.refresh')}
        </Button>
      </div>

      <Tabs>
        <TabList aria-label={t('authgov.aria.sections')}>
          <Tab>{t('authgov.tab.settings')} ({providers.length})</Tab>
          <Tab>{t('authgov.tab.users')} ({users.length})</Tab>
          <Tab>{t('authgov.tab.approvals')} ({approvals.filter((a) => a.status === 'pending').length})</Tab>
          <Tab>{t('authgov.tab.audit')} ({auditLogs.length})</Tab>
        </TabList>

        <TabPanels>
          <TabPanel>
            <div className="rmm-stack">
              <Tile>
                <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: '1rem' }}>
                  <h2 className="rmm-section-title" style={{ margin: 0 }}>
                    {t('authgov.setting.section_title')}
                  </h2>
                  <Button kind="primary" size="sm" renderIcon={Save} onClick={() => void handleSaveSettings()}>
                    {t('authgov.setting.save')}
                  </Button>
                </div>
                <div className="rmm-grid-2">
                  <Stack gap={4}>
                    <Toggle
                      id="auth-enforce"
                      labelText={t('authgov.setting.enforce_auth')}
                      toggled={settings.enforce_auth}
                      onToggle={(v) => setSettings({ ...settings, enforce_auth: v })}
                    />
                    <Toggle
                      id="auth-local"
                      labelText={t('authgov.setting.breakglass')}
                      toggled={settings.allow_local_login}
                      onToggle={(v) => setSettings({ ...settings, allow_local_login: v })}
                    />
                    <Toggle
                      id="auth-4eyes"
                      labelText={t('authgov.setting.two_person')}
                      toggled={settings.require_script_approval}
                      onToggle={(v) => setSettings({ ...settings, require_script_approval: v })}
                    />
                  </Stack>
                  <Stack gap={4}>
                    <NumberInput
                      id="auth-min-targets"
                      label={t('authgov.setting.min_targets')}
                      min={1}
                      value={settings.script_approval_min_targets}
                      onChange={(_, s) =>
                        setSettings({ ...settings, script_approval_min_targets: Number(s.value) || 1 })
                      }
                    />
                    <NumberInput
                      id="auth-ttl"
                      label={t('authgov.setting.session_ttl')}
                      min={1}
                      max={168}
                      value={settings.session_ttl_hours}
                      onChange={(_, s) =>
                        setSettings({ ...settings, session_ttl_hours: Number(s.value) || 12 })
                      }
                    />
                  </Stack>
                </div>
              </Tile>

              <TableContainer title={t('authgov.providers.title')}>
                <div style={{ padding: '0.75rem 1rem', borderBottom: '1px solid var(--cds-border-subtle-01)' }}>
                  <Button kind="primary" size="sm" renderIcon={Add} onClick={openCreateOidc}>
                    {t('authgov.action.add_provider')}
                  </Button>
                </div>
                <Table size="sm">
                  <TableHead>
                    <TableRow>
                      <TableHeader>{t('authgov.col.provider')}</TableHeader>
                      <TableHeader>{t('authgov.col.issuer_url')}</TableHeader>
                      <TableHeader>{t('authgov.col.default_role_claim')}</TableHeader>
                      <TableHeader>{t('common.status')}</TableHeader>
                      <TableHeader>{t('common.actions')}</TableHeader>
                    </TableRow>
                  </TableHead>
                  <TableBody>
                    {providers.length === 0 ? (
                      <TableRow>
                        <TableCell colSpan={5}>{t('authgov.empty.providers')}</TableCell>
                      </TableRow>
                    ) : (
                      providers.map((p) => (
                        <TableRow key={p.id}>
                          <TableCell>
                            <strong>{p.name}</strong> <span className="rmm-mono">({p.slug})</span>
                          </TableCell>
                          <TableCell className="rmm-mono">{p.issuer_url}</TableCell>
                          <TableCell>
                            <Tag size="sm" type="blue">{p.default_role}</Tag> · claim <code>{p.group_claim || 'groups'}</code>
                          </TableCell>
                          <TableCell>
                            <Tag size="sm" type={p.enabled ? 'green' : 'cool-gray'}>
                              {p.enabled ? t('users.status.enabled') : t('users.status.disabled')}
                            </Tag>
                          </TableCell>
                          <TableCell>
                            <div className="rmm-row" style={{ gap: '0.25rem' }}>
                              <Button kind="ghost" size="sm" renderIcon={Edit} onClick={() => openEditOidc(p)}>
                                {t('users.btn.edit')}
                              </Button>
                              <Button kind="danger--ghost" size="sm" renderIcon={TrashCan} onClick={() => void handleDeleteOidc(p)}>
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
            </div>
          </TabPanel>

          <TabPanel>
            <TableContainer title={t('authgov.users.title')}>
              <div style={{ padding: '0.75rem 1rem', borderBottom: '1px solid var(--cds-border-subtle-01)' }}>
                <Button kind="primary" size="sm" renderIcon={Add} onClick={openCreateUser}>
                  {t('users.btn.create')}
                </Button>
              </div>
              <Table size="sm">
                <TableHead>
                  <TableRow>
                    <TableHeader>{t('authgov.col.email_name')}</TableHeader>
                    <TableHeader>{t('authgov.col.role')}</TableHeader>
                    <TableHeader>{t('common.source')}</TableHeader>
                    <TableHeader>{t('common.status')}</TableHeader>
                    <TableHeader>{t('authgov.col.last_login')}</TableHeader>
                    <TableHeader>{t('common.actions')}</TableHeader>
                  </TableRow>
                </TableHead>
                <TableBody>
                  {users.map((u) => (
                    <TableRow key={u.id}>
                      <TableCell>
                        <div style={{ fontWeight: 600 }}>{u.email}</div>
                        <div style={{ fontSize: '0.75rem', color: 'var(--cds-text-secondary)' }}>{u.display_name}</div>
                      </TableCell>
                      <TableCell>
                        <Tag size="sm" type={u.role === 'admin' ? 'purple' : u.role === 'operator' ? 'blue' : 'cool-gray'}>
                          {u.role}
                        </Tag>
                      </TableCell>
                      <TableCell>{u.auth_source}{u.oidc_provider_name ? ` (${u.oidc_provider_name})` : ''}</TableCell>
                      <TableCell>
                        <Tag size="sm" type={u.enabled ? 'green' : 'red'}>
                          {u.enabled ? t('users.status.enabled') : t('users.status.disabled')}
                        </Tag>
                      </TableCell>
                      <TableCell>{u.last_login_at ? formatRelativeTime(u.last_login_at) : t('users.never_logged_in')}</TableCell>
                      <TableCell>
                        <div className="rmm-row" style={{ gap: '0.25rem' }}>
                          <Button kind="ghost" size="sm" renderIcon={Edit} onClick={() => openEditUser(u)}>
                            {t('users.btn.edit')}
                          </Button>
                          <Button kind="danger--ghost" size="sm" renderIcon={TrashCan} onClick={() => void handleDeleteUser(u)}>
                            {t('common.delete')}
                          </Button>
                        </div>
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </TableContainer>
          </TabPanel>

          <TabPanel>
            <TableContainer title={t('authgov.approvals.title')}>
              <div className="rmm-row" style={{ padding: '0.75rem 1rem', borderBottom: '1px solid var(--cds-border-subtle-01)' }}>
                <Select
                  id="approval-status"
                  labelText={t('authgov.filter.status')}
                  size="sm"
                  value={approvalFilter}
                  onChange={(e) => setApprovalFilter(e.target.value)}
                >
                  <SelectItem value="pending" text={t('authgov.filter.pending_review')} />
                  <SelectItem value="approved" text={t('authgov.filter.approved')} />
                  <SelectItem value="rejected" text={t('authgov.filter.rejected')} />
                  <SelectItem value="all" text={t('authgov.filter.all_requests')} />
                </Select>
              </div>
              <Table size="sm">
                <TableHead>
                  <TableRow>
                    <TableHeader>{t('authgov.col.script')}</TableHeader>
                    <TableHeader>{t('authgov.col.requester')}</TableHeader>
                    <TableHeader>{t('authgov.col.targets')}</TableHeader>
                    <TableHeader>{t('common.status')}</TableHeader>
                    <TableHeader>{t('common.created')}</TableHeader>
                    <TableHeader>{t('authgov.col.review')}</TableHeader>
                  </TableRow>
                </TableHead>
                <TableBody>
                  {approvals.length === 0 ? (
                    <TableRow>
                      <TableCell colSpan={6}>{t('authgov.empty.approvals')}</TableCell>
                    </TableRow>
                  ) : (
                    approvals.map((ap) => (
                      <TableRow key={ap.id}>
                        <TableCell>
                          <div style={{ fontWeight: 600 }}>{ap.script_name}</div>
                          <div className="rmm-mono" style={{ fontSize: '0.75rem', color: 'var(--cds-text-secondary)' }}>
                            {ap.shell}/{ap.run_as} · sha256:{ap.script_sha256.slice(0, 12)}…
                          </div>
                        </TableCell>
                        <TableCell>{ap.requester_actor}</TableCell>
                        <TableCell>{ap.target_summary}</TableCell>
                        <TableCell>
                          <Tag size="sm" type={ap.status === 'approved' ? 'green' : ap.status === 'rejected' ? 'red' : 'warm-gray'}>
                            {ap.status}
                          </Tag>
                        </TableCell>
                        <TableCell>{formatRelativeTime(ap.created_at)}</TableCell>
                        <TableCell>
                          <Button kind="ghost" size="sm" onClick={() => { setReviewItem(ap); setReviewNote(''); }}>
                            {t('authgov.action.inspect')}
                            {ap.status === 'pending' ? ` / ${t('authgov.action.decide')}` : ''}
                          </Button>
                        </TableCell>
                      </TableRow>
                    ))
                  )}
                </TableBody>
              </Table>
            </TableContainer>
          </TabPanel>

          <TabPanel>
            <TableContainer title={t('authgov.audit.title')}>
              <div style={{ padding: '0.75rem 1rem', borderBottom: '1px solid var(--cds-border-subtle-01)' }}>
                <Search
                  id="audit-search"
                  size="sm"
                  labelText={t('authgov.filter.audit')}
                  placeholder={t('authgov.filter.audit_ph')}
                  value={auditQuery}
                  onChange={(e) => setAuditQuery(e.target.value)}
                />
              </div>
              <Table size="sm">
                <TableHead>
                  <TableRow>
                    <TableHeader>{t('common.time')}</TableHeader>
                    <TableHeader>{t('common.actor')}</TableHeader>
                    <TableHeader>{t('common.action')}</TableHeader>
                    <TableHeader>{t('authgov.col.target')}</TableHeader>
                    <TableHeader>{t('authgov.col.details')}</TableHeader>
                  </TableRow>
                </TableHead>
                <TableBody>
                  {auditLogs.map((a) => (
                    <TableRow key={a.id}>
                      <TableCell>{formatRelativeTime(a.created_at)}</TableCell>
                      <TableCell>{a.actor}</TableCell>
                      <TableCell>
                        <Tag size="sm" type="blue">{a.action}</Tag>
                      </TableCell>
                      <TableCell className="rmm-mono">
                        {a.target_type}: {a.target_id.slice(0, 14)}
                      </TableCell>
                      <TableCell className="rmm-mono" style={{ fontSize: '0.75rem', maxWidth: '380px', whiteSpace: 'normal' }}>
                        {typeof a.details === 'string' ? a.details : JSON.stringify(a.details || {})}
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </TableContainer>
          </TabPanel>
        </TabPanels>
      </Tabs>

      <Modal
        open={oidcModalOpen}
        modalHeading={editingOidcId ? t('authgov.modal.edit_provider') : t('authgov.action.add_provider')}
        primaryButtonText={t('authgov.modal.save_provider')}
        secondaryButtonText={t('common.cancel')}
        onRequestClose={() => setOidcModalOpen(false)}
        onRequestSubmit={() => void handleSaveOidc()}
      >
        <Stack gap={4}>
          <div className="rmm-grid-2">
            <TextInput id="oidc-name" labelText={t('common.display_name')} value={oidcForm.name} onChange={(e) => setOidcForm({ ...oidcForm, name: e.target.value })} />
            <TextInput id="oidc-slug" labelText={t('common.slug')} value={oidcForm.slug} onChange={(e) => setOidcForm({ ...oidcForm, slug: e.target.value })} />
          </div>
          <div className="rmm-row" style={{ alignItems: 'flex-end' }}>
            <div style={{ flex: 1 }}>
              <TextInput id="oidc-issuer" labelText={t('authgov.col.issuer_url')} value={oidcForm.issuer_url} onChange={(e) => setOidcForm({ ...oidcForm, issuer_url: e.target.value })} />
            </div>
            <Button kind="secondary" size="md" onClick={() => void handleProbeDiscovery()}>
              {t('authgov.oidc.test_discovery')}
            </Button>
          </div>
          {probeMsg && <InlineNotification kind="info" lowContrast hideCloseButton title={t('authgov.oidc.discovery')} subtitle={probeMsg} />}
          <div className="rmm-grid-2">
            <TextInput id="oidc-cid" labelText={t('authgov.form.client_id')} value={oidcForm.client_id} onChange={(e) => setOidcForm({ ...oidcForm, client_id: e.target.value })} />
            <TextInput id="oidc-csec" type="password" labelText={t('authgov.oidc.client_secret')} value={oidcForm.client_secret} onChange={(e) => setOidcForm({ ...oidcForm, client_secret: e.target.value })} />
          </div>
          <TextInput id="oidc-redir" labelText={t('authgov.oidc.redirect_url')} value={oidcForm.redirect_url} onChange={(e) => setOidcForm({ ...oidcForm, redirect_url: e.target.value })} />
          <div className="rmm-grid-2">
            <TextInput id="oidc-claim" labelText={t('authgov.oidc.group_claim')} value={oidcForm.group_claim} onChange={(e) => setOidcForm({ ...oidcForm, group_claim: e.target.value })} />
            <Select id="oidc-role" labelText={t('authgov.oidc.default_role')} value={oidcForm.default_role} onChange={(e) => setOidcForm({ ...oidcForm, default_role: e.target.value })}>
              <SelectItem value="deny" text={t('authgov.oidc.deny_role')} />
              <SelectItem value="viewer" text={t('common.role.viewer')} />
              <SelectItem value="operator" text={t('common.role.operator')} />
              <SelectItem value="admin" text={t('common.role.admin')} />
            </Select>
          </div>
          <TextInput id="oidc-adm" labelText={t('authgov.oidc.admin_groups')} value={oidcForm.admin_groups} onChange={(e) => setOidcForm({ ...oidcForm, admin_groups: e.target.value })} />
          <TextInput id="oidc-op" labelText={t('authgov.oidc.operator_groups')} value={oidcForm.operator_groups} onChange={(e) => setOidcForm({ ...oidcForm, operator_groups: e.target.value })} />
          <Toggle id="oidc-en" labelText={t('authgov.oidc.enabled')} toggled={oidcForm.enabled} onToggle={(v) => setOidcForm({ ...oidcForm, enabled: v })} />
        </Stack>
      </Modal>

      <Modal
        open={userModalOpen}
        modalHeading={editingUserId ? t('users.modal.edit_title') : t('users.modal.create_title')}
        primaryButtonText={t('users.modal.save')}
        secondaryButtonText={t('common.cancel')}
        onRequestClose={() => setUserModalOpen(false)}
        onRequestSubmit={() => void handleSaveUser()}
      >
        <Stack gap={4}>
          <TextInput id="usr-email" labelText={t('authgov.users.email')} disabled={Boolean(editingUserId)} value={userForm.email} onChange={(e) => setUserForm({ ...userForm, email: e.target.value })} />
          <TextInput id="usr-name" labelText={t('common.display_name')} value={userForm.display_name} onChange={(e) => setUserForm({ ...userForm, display_name: e.target.value })} />
          <Select id="usr-role" labelText={t('authgov.col.role')} value={userForm.role} onChange={(e) => setUserForm({ ...userForm, role: e.target.value })}>
            <SelectItem value="admin" text={t('common.role.admin')} />
            <SelectItem value="operator" text={t('common.role.operator')} />
            <SelectItem value="viewer" text={t('common.role.viewer')} />
          </Select>
          <TextInput id="usr-pass" type="password" labelText={editingUserId ? t('users.modal.reset_password') : t('users.modal.password')} value={userForm.password} onChange={(e) => setUserForm({ ...userForm, password: e.target.value })} />
          {editingUserId && (
            <Toggle id="usr-en" labelText={t('authgov.users.enabled')} toggled={userForm.enabled} onToggle={(v) => setUserForm({ ...userForm, enabled: v })} />
          )}
        </Stack>
      </Modal>

      <Modal
        open={Boolean(reviewItem)}
        passiveModal={reviewItem?.status !== 'pending'}
        modalHeading={t('authgov.approvals.heading', { name: reviewItem?.script_name || '' })}
        primaryButtonText={t('authgov.action.approve_dispatch')}
        secondaryButtonText={t('common.cancel')}
        onRequestClose={() => setReviewItem(null)}
        onRequestSubmit={() => void handleDecision('approve')}
      >
        {reviewItem && (
          <Stack gap={4}>
            <div>
              <strong>{t('authgov.label.requester')}</strong> {reviewItem.requester_actor} · <strong>{t('authgov.label.targets')}</strong> {reviewItem.target_summary}
            </div>
            <pre className="rmm-drawer-pre" style={{ background: '#161616', padding: '0.75rem', borderRadius: 2 }}>
              {reviewItem.script_body}
            </pre>
            {reviewItem.status === 'pending' && (
              <>
                <TextInput
                  id="approval-note"
                  labelText={t('authgov.approvals.decision_note')}
                  value={reviewNote}
                  onChange={(e) => setReviewNote(e.target.value)}
                />
                <div className="rmm-row">
                  <Button kind="danger" size="sm" renderIcon={Close} onClick={() => void handleDecision('reject')}>
                    {t('authgov.action.reject_request')}
                  </Button>
                  <Button kind="primary" size="sm" renderIcon={Checkmark} onClick={() => void handleDecision('approve')}>
                    {t('authgov.action.approve_dispatch')}
                  </Button>
                </div>
              </>
            )}
          </Stack>
        )}
      </Modal>
    </div>
  );
}
