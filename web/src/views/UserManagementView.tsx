import { Fragment, useCallback, useEffect, useMemo, useState } from 'react';
import {
  Button,
  FilterableMultiSelect,
  InlineNotification,
  Modal,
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
import {
  Add,
  ChevronDown,
  ChevronRight,
  DocumentPdf,
  Download,
  Edit,
  Power,
  Renew,
  Report,
  Reset,
  TrashCan,
} from '@carbon/icons-react';
import { apiJSON, formatRelativeTime } from '../api/client';
import { PageHelpLink } from '../components/PageHelpLink';
import { useConsole } from '../context/ConsoleContext';
import { useI18n } from '../i18n';

interface ConsoleUser {
  id: string;
  email: string;
  display_name: string;
  role: 'admin' | 'operator' | 'viewer' | string;
  auth_source: string;
  oidc_provider_name?: string;
  allowed_org_ids: string[];
  enabled: boolean;
  last_login_at?: string;
  created_at: string;
}

interface AuditLogEntry {
  id: string;
  org_id?: string;
  org_name?: string;
  actor: string;
  action: string;
  target_type: string;
  target_id: string;
  details: unknown;
  created_at: string;
}

interface LastExportMeta {
  format: 'csv' | 'pdf' | 'xlsx' | 'ods';
  reportId: string;
  sha256: string;
  recordCount: string;
  totalCount: string;
  fileName: string;
}

interface OrgOption {
  id: string;
  label: string;
}

function classifyControlClient(action: string): { ctrl: string; impact: 'high' | 'medium' | 'low' | 'info' } {
  const a = (action || '').toLowerCase().trim();
  if (a.includes('login_failed') || a.includes('auth.oidc.failed')) return { ctrl: 'A.5.15 / A.8.5', impact: 'high' };
  if (a.startsWith('auth.user.')) return { ctrl: 'A.5.16 / A.5.18', impact: a.includes('delete') ? 'high' : 'medium' };
  if (a.startsWith('auth.oidc_provider.') || a.startsWith('auth.settings.')) return { ctrl: 'A.5.15 / A.8.9', impact: 'high' };
  if (a.startsWith('auth.')) return { ctrl: 'A.5.15 / A.8.5', impact: 'info' };
  if (a.startsWith('script_approval.')) {
    return { ctrl: 'A.5.3 / A.8.2', impact: a.includes('approved') || a.includes('rejected') ? 'medium' : 'info' };
  }
  if (a.startsWith('jit_ad.') || a.startsWith('local_laps.') || a.startsWith('local_user.') || a.startsWith('ad.')) {
    const high = a.includes('reveal') || a.includes('delete') || a.includes('revoke') || a.includes('burn');
    return { ctrl: 'A.8.2 / A.5.18', impact: high ? 'high' : 'medium' };
  }
  if (a.startsWith('audit.')) return { ctrl: 'A.8.15 / A.8.16', impact: 'low' };
  if (a.startsWith('software.') || a.startsWith('package.') || a.startsWith('template.') || a.startsWith('deployment.')) {
    return { ctrl: 'A.8.19 / A.8.32', impact: 'low' };
  }
  if (a.startsWith('baseline.') || a.startsWith('registry.') || a.startsWith('admx.') || a.startsWith('update.') || a.startsWith('windows_update.')) {
    return { ctrl: 'A.8.8 / A.8.9', impact: 'medium' };
  }
  if (a.startsWith('script.') || a.startsWith('job.')) return { ctrl: 'A.8.9 / A.8.15', impact: 'low' };
  if (a.startsWith('token.') || a.startsWith('org.') || a.startsWith('group.')) {
    return { ctrl: 'A.5.15 / A.5.16', impact: a.includes('revoke') || a.includes('delete') ? 'medium' : 'low' };
  }
  if (a.startsWith('branding.') || a.startsWith('ui.')) return { ctrl: 'A.8.9', impact: 'info' };
  return { ctrl: 'A.8.15', impact: 'info' };
}

const SUPERFLUOUS_AUDIT_KEYS = new Set(['org_id', 'standard']);
const FALSE_DEFAULT_AUDIT_KEYS = new Set([
  'truncated',
  'is_file',
  'already_installed',
  'reboot_required',
  'scrub_triggered',
]);

function pruneAuditValue(value: unknown, targetType: string, targetId: string, isRoot: boolean): unknown {
  if (value === null || value === undefined) return undefined;
  if (typeof value === 'string') return value.trim() === '' ? undefined : value;
  if (Array.isArray(value)) {
    const arr = value
      .map((item) => pruneAuditValue(item, '', '', false))
      .filter((item) => item !== undefined);
    return arr.length > 0 ? arr : undefined;
  }
  if (typeof value === 'object') {
    const out: Record<string, unknown> = {};
    for (const [k, v] of Object.entries(value as Record<string, unknown>).sort(([a], [b]) => a.localeCompare(b))) {
      if (isRoot) {
        if (SUPERFLUOUS_AUDIT_KEYS.has(k)) continue;
        if (k === 'agent_id' && targetType.toLowerCase() === 'agent' && v === targetId) continue;
        if (k === 'id' && v === targetId) continue;
        if (v === false && FALSE_DEFAULT_AUDIT_KEYS.has(k)) continue;
      }
      const cleaned = pruneAuditValue(v, '', '', false);
      if (cleaned !== undefined) out[k] = cleaned;
    }
    return Object.keys(out).length > 0 ? out : undefined;
  }
  return value;
}

function formatAuditDetails(
  details: unknown,
  targetType: string,
  targetId: string,
): { compact: string; pretty: string; empty: boolean } {
  let parsed: unknown = details;
  if (typeof details === 'string') {
    const trimmed = details.trim();
    if (!trimmed || trimmed === 'null' || trimmed === '{}') {
      return { compact: '', pretty: '', empty: true };
    }
    try {
      parsed = JSON.parse(trimmed);
    } catch {
      return { compact: trimmed, pretty: trimmed, empty: false };
    }
  }
  const cleaned = pruneAuditValue(parsed, targetType, targetId, true);
  if (cleaned === undefined) {
    return { compact: '', pretty: '', empty: true };
  }
  return {
    compact: JSON.stringify(cleaned),
    pretty: JSON.stringify(cleaned, null, 2),
    empty: false,
  };
}

function isoDateDaysAgo(days: number): string {
  const d = new Date(Date.now() - days * 86400 * 1000);
  return d.toISOString().slice(0, 10);
}

function impactTagType(impact: 'high' | 'medium' | 'low' | 'info'): 'red' | 'warm-gray' | 'blue' | 'cool-gray' {
  switch (impact) {
    case 'high':
      return 'red';
    case 'medium':
      return 'warm-gray';
    case 'low':
      return 'blue';
    default:
      return 'cool-gray';
  }
}

export function UserManagementView() {
  const { orgs, authStatus, notify } = useConsole();
  const { locale, t } = useI18n();

  const [activeTab, setActiveTab] = useState(0);
  const [users, setUsers] = useState<ConsoleUser[]>([]);
  const [auditLogs, setAuditLogs] = useState<AuditLogEntry[]>([]);
  const [busy, setBusy] = useState(false);
  const [exporting, setExporting] = useState<'csv' | 'pdf' | 'xlsx' | 'ods' | null>(null);
  const [lastExport, setLastExport] = useState<LastExportMeta | null>(null);
  const [expandedAuditIds, setExpandedAuditIds] = useState<Set<string>>(() => new Set());

  const toggleAuditExpanded = (id: string) => {
    setExpandedAuditIds((prev) => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  };

  // User filters
  const [userSearch, setUserSearch] = useState('');
  const [roleFilter, setRoleFilter] = useState('all');
  const [statusFilter, setStatusFilter] = useState('all');

  // User modal state
  const [userModalOpen, setUserModalOpen] = useState(false);
  const [editingUserId, setEditingUserId] = useState<string | null>(null);
  const [userForm, setUserForm] = useState({
    email: '',
    display_name: '',
    role: 'operator',
    password: '',
    enabled: true,
    allowed_org_ids: [] as string[],
  });

  // ISO 27001 Audit Report filters
  const [auditUserId, setAuditUserId] = useState('');
  const [auditFrom, setAuditFrom] = useState('');
  const [auditTo, setAuditTo] = useState('');
  const [auditOrgId, setAuditOrgId] = useState('');
  const [auditActor, setAuditActor] = useState('');
  const [auditAction, setAuditAction] = useState('');
  const [auditTargetType, setAuditTargetType] = useState('');
  const [auditQuery, setAuditQuery] = useState('');
  const [reportLang, setReportLang] = useState<'en' | 'es'>(locale === 'es' ? 'es' : 'en');
  const [includeUsersInPdf, setIncludeUsersInPdf] = useState(true);

  useEffect(() => {
    setReportLang(locale === 'es' ? 'es' : 'en');
  }, [locale]);

  const orgOptions = useMemo<OrgOption[]>(
    () => orgs.map((o) => ({ id: o.id, label: o.name })),
    [orgs],
  );
  const orgNameById = useMemo(() => {
    const m = new Map<string, string>();
    for (const o of orgs) m.set(o.id, o.name);
    return m;
  }, [orgs]);

  const buildAuditParams = useCallback(
    (forExport: boolean) => {
      const qs = new URLSearchParams();
      if (!forExport) qs.set('limit', '200');
      if (auditUserId.trim()) qs.set('user_id', auditUserId.trim());
      if (auditFrom.trim()) qs.set('from', auditFrom.trim());
      if (auditTo.trim()) qs.set('to', auditTo.trim());
      if (auditOrgId.trim()) qs.set('org_id', auditOrgId.trim());
      if (auditActor.trim()) qs.set('actor', auditActor.trim());
      if (auditAction.trim()) qs.set('action', auditAction.trim());
      if (auditTargetType.trim()) qs.set('target_type', auditTargetType.trim());
      if (auditQuery.trim()) qs.set('q', auditQuery.trim());
      if (forExport) {
        qs.set('lang', reportLang);
        qs.set('include_users', includeUsersInPdf ? 'true' : 'false');
      }
      return qs;
    },
    [auditUserId, auditFrom, auditTo, auditOrgId, auditActor, auditAction, auditTargetType, auditQuery, reportLang, includeUsersInPdf],
  );

  const loadData = useCallback(async () => {
    setBusy(true);
    try {
      const aqs = buildAuditParams(false);
      const [us, au] = await Promise.all([
        apiJSON<ConsoleUser[]>('/api/v1/auth/users').catch(() => []),
        apiJSON<AuditLogEntry[]>(`/api/v1/audit-logs?${aqs.toString()}`).catch(() => []),
      ]);
      setUsers(us || []);
      setAuditLogs(au || []);
    } finally {
      setBusy(false);
    }
  }, [buildAuditParams]);

  useEffect(() => {
    void loadData();
  }, [loadData]);

  const filteredUsers = useMemo(() => {
    const q = userSearch.trim().toLowerCase();
    return users.filter((u) => {
      if (roleFilter !== 'all' && u.role !== roleFilter) return false;
      if (statusFilter === 'enabled' && !u.enabled) return false;
      if (statusFilter === 'disabled' && u.enabled) return false;
      if (!q) return true;
      return (
        u.email.toLowerCase().includes(q) ||
        (u.display_name || '').toLowerCase().includes(q) ||
        (u.oidc_provider_name || '').toLowerCase().includes(q) ||
        u.auth_source.toLowerCase().includes(q)
      );
    });
  }, [users, userSearch, roleFilter, statusFilter]);

  const enabledCount = users.filter((u) => u.enabled).length;
  const adminCount = users.filter((u) => u.role === 'admin').length;

  const openCreateUser = () => {
    setEditingUserId(null);
    setUserForm({
      email: '',
      display_name: '',
      role: 'operator',
      password: '',
      enabled: true,
      allowed_org_ids: [],
    });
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
      allowed_org_ids: u.allowed_org_ids || [],
    });
    setUserModalOpen(true);
  };

  const handleSaveUser = async () => {
    try {
      if (editingUserId) {
        await apiJSON(`/api/v1/auth/users/${encodeURIComponent(editingUserId)}`, {
          method: 'PUT',
          body: JSON.stringify({
            display_name: userForm.display_name.trim(),
            role: userForm.role,
            enabled: userForm.enabled,
            allowed_org_ids: userForm.allowed_org_ids,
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
            allowed_org_ids: userForm.allowed_org_ids,
          }),
        });
        notify('success', t('authgov.notify.user_created'), userForm.email);
      }
      setUserModalOpen(false);
      await loadData();
    } catch (ex) {
      notify('error', t('authgov.notify.save_user_failed'), ex instanceof Error ? ex.message : String(ex));
    }
  };

  const handleToggleUserEnabled = async (u: ConsoleUser) => {
    try {
      await apiJSON(`/api/v1/auth/users/${encodeURIComponent(u.id)}`, {
        method: 'PUT',
        body: JSON.stringify({
          display_name: u.display_name,
          role: u.role,
          enabled: !u.enabled,
          allowed_org_ids: u.allowed_org_ids || [],
        }),
      });
      notify('success', t('authgov.notify.user_updated'), `${u.email} (${!u.enabled ? t('users.status.enabled') : t('users.status.disabled')})`);
      await loadData();
    } catch (ex) {
      notify('error', t('authgov.notify.save_user_failed'), ex instanceof Error ? ex.message : String(ex));
    }
  };

  const handleDeleteUser = async (u: ConsoleUser) => {
    if (!window.confirm(t('users.confirm.delete', { email: u.email }))) return;
    try {
      await apiJSON(`/api/v1/auth/users/${encodeURIComponent(u.id)}`, { method: 'DELETE' });
      notify('success', t('authgov.notify.user_deleted'), u.email);
      await loadData();
    } catch (ex) {
      notify('error', t('authgov.notify.delete_user_failed'), ex instanceof Error ? ex.message : String(ex));
    }
  };

  const applyDatePreset = (days: number | null) => {
    if (days === null) {
      setAuditFrom('');
      setAuditTo('');
      return;
    }
    setAuditFrom(isoDateDaysAgo(days));
    setAuditTo(isoDateDaysAgo(0));
  };

  const resetAuditFilters = () => {
    setAuditUserId('');
    setAuditFrom('');
    setAuditTo('');
    setAuditOrgId('');
    setAuditActor('');
    setAuditAction('');
    setAuditTargetType('');
    setAuditQuery('');
  };

  const selectedAuditUser = useMemo(
    () => users.find((u) => u.id === auditUserId) || null,
    [users, auditUserId],
  );

  const openAuditForUser = (u: ConsoleUser) => {
    setAuditUserId(u.id);
    setAuditActor('');
    setActiveTab(1);
  };

  const handleExport = async (format: 'csv' | 'pdf' | 'xlsx' | 'ods') => {
    setExporting(format);
    try {
      const qs = buildAuditParams(true);
      qs.set('format', format);
      const res = await fetch(`/api/v1/audit-logs/export?${qs.toString()}`, {
        method: 'GET',
        credentials: 'same-origin',
      });
      if (!res.ok) {
        let msg = `HTTP ${res.status}`;
        try {
          const data = (await res.json()) as { error?: string };
          if (data?.error) msg = data.error;
        } catch {
          // ignore JSON parse errors
        }
        throw new Error(msg);
      }

      const blob = await res.blob();
      const cd = res.headers.get('Content-Disposition') || '';
      const fnMatch = cd.match(/filename="?([^"]+)"?/i);
      const fileName = fnMatch?.[1] || `rmm-iso27001-audit.${format}`;
      const reportId = res.headers.get('X-Report-ID') || '';
      const sha256 = res.headers.get('X-Audit-Payload-SHA256') || '';
      const recordCount = res.headers.get('X-Audit-Record-Count') || '0';
      const totalCount = res.headers.get('X-Audit-Total-Count') || recordCount;

      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = fileName;
      document.body.appendChild(a);
      a.click();
      a.remove();
      setTimeout(() => URL.revokeObjectURL(url), 5000);

      setLastExport({ format, reportId, sha256, recordCount, totalCount, fileName });
      notify(
        'success',
        t('users.audit.exported', { format: format.toUpperCase() }),
        `${recordCount} / ${totalCount} · SHA-256: ${sha256.slice(0, 16)}…`,
      );
      await loadData();
    } catch (ex) {
      notify('error', t('users.audit.export_failed'), ex instanceof Error ? ex.message : String(ex));
    } finally {
      setExporting(null);
    }
  };

  const controlCoverage = useMemo(() => {
    const counts = new Map<string, number>();
    for (const entry of auditLogs) {
      const { ctrl } = classifyControlClient(entry.action);
      counts.set(ctrl, (counts.get(ctrl) || 0) + 1);
    }
    return Array.from(counts.entries()).sort((a, b) => b[1] - a[1]);
  }, [auditLogs]);

  const currentUserId = authStatus?.user?.user_id || '';
  const canExportReports = !authStatus?.authenticated || authStatus?.user?.role === 'admin';

  return (
    <div>
      <div className="rmm-page-header">
        <div>
          <div style={{ display: 'flex', alignItems: 'center', gap: '0.5rem', flexWrap: 'wrap' }}>
            <h1 className="rmm-page-title">{t('users.title')}</h1>
            <PageHelpLink viewId="users" />
          </div>
          <p className="rmm-page-subtitle">{t('users.subtitle')}</p>
        </div>
        <div className="rmm-row" style={{ gap: '0.5rem' }}>
          <Button kind="primary" size="md" renderIcon={Add} onClick={openCreateUser}>
            {t('users.btn.create')}
          </Button>
          <Button kind="ghost" size="md" renderIcon={Renew} disabled={busy} onClick={() => void loadData()}>
            {t('common.refresh')}
          </Button>
        </div>
      </div>

      <div className="rmm-kpi-grid" style={{ marginBottom: '1rem' }}>
        <Tile className="rmm-kpi-tile rmm-kpi-blue">
          <div className="rmm-kpi-label">{t('users.kpi.total')}</div>
          <div className="rmm-kpi-value">{users.length}</div>
          <div className="rmm-kpi-sub">{t('users.kpi.total_sub')}</div>
        </Tile>
        <Tile className="rmm-kpi-tile rmm-kpi-green">
          <div className="rmm-kpi-label">{t('users.kpi.active')}</div>
          <div className="rmm-kpi-value">{enabledCount}</div>
          <div className="rmm-kpi-sub">{t('users.kpi.disabled_count', { count: users.length - enabledCount })}</div>
        </Tile>
        <Tile className="rmm-kpi-tile rmm-kpi-purple">
          <div className="rmm-kpi-label">{t('users.kpi.admins')}</div>
          <div className="rmm-kpi-value">{adminCount}</div>
          <div className="rmm-kpi-sub">{t('users.kpi.admins_sub')}</div>
        </Tile>
        <Tile className="rmm-kpi-tile rmm-kpi-cyan">
          <div className="rmm-kpi-label">{t('users.kpi.audit_events')}</div>
          <div className="rmm-kpi-value">{auditLogs.length}</div>
          <div className="rmm-kpi-sub">{t('users.kpi.audit_sub')}</div>
        </Tile>
      </div>

      <Tabs selectedIndex={activeTab} onChange={({ selectedIndex }) => setActiveTab(selectedIndex)}>
        <TabList aria-label={t('users.aria.tabs')}>
          <Tab>{t('users.tab.users', { count: users.length })}</Tab>
          <Tab>{t('users.tab.audit', { count: auditLogs.length })}</Tab>
        </TabList>

        <TabPanels>
          <TabPanel>
            <TableContainer title={t('users.table.title')}>
              <div
                style={{
                  padding: '0.75rem 1rem',
                  borderBottom: '1px solid var(--cds-border-subtle-01)',
                  display: 'grid',
                  gridTemplateColumns: 'minmax(220px, 1fr) 180px 180px',
                  gap: '0.75rem',
                  alignItems: 'end',
                }}
              >
                <Search
                  id="users-search"
                  size="sm"
                  labelText={t('users.filter.search')}
                  placeholder={t('users.filter.search_ph')}
                  value={userSearch}
                  onChange={(e) => setUserSearch(e.target.value)}
                />
                <Select
                  id="users-role-filter"
                  size="sm"
                  labelText={t('authgov.col.role')}
                  value={roleFilter}
                  onChange={(e) => setRoleFilter(e.target.value)}
                >
                  <SelectItem value="all" text={t('users.filter.all_roles')} />
                  <SelectItem value="admin" text={t('common.role.admin')} />
                  <SelectItem value="operator" text={t('common.role.operator')} />
                  <SelectItem value="viewer" text={t('common.role.viewer')} />
                </Select>
                <Select
                  id="users-status-filter"
                  size="sm"
                  labelText={t('common.status')}
                  value={statusFilter}
                  onChange={(e) => setStatusFilter(e.target.value)}
                >
                  <SelectItem value="all" text={t('users.filter.all_statuses')} />
                  <SelectItem value="enabled" text={t('users.status.enabled')} />
                  <SelectItem value="disabled" text={t('users.status.disabled')} />
                </Select>
              </div>
              <Table size="sm">
                <TableHead>
                  <TableRow>
                    <TableHeader>{t('authgov.col.email_name')}</TableHeader>
                    <TableHeader>{t('authgov.col.role')}</TableHeader>
                    <TableHeader>{t('common.source')}</TableHeader>
                    <TableHeader>{t('users.col.org_scope')}</TableHeader>
                    <TableHeader>{t('common.status')}</TableHeader>
                    <TableHeader>{t('authgov.col.last_login')}</TableHeader>
                    <TableHeader>{t('common.actions')}</TableHeader>
                  </TableRow>
                </TableHead>
                <TableBody>
                  {filteredUsers.length === 0 ? (
                    <TableRow>
                      <TableCell colSpan={7}>{t('users.empty')}</TableCell>
                    </TableRow>
                  ) : (
                    filteredUsers.map((u) => {
                      const isSelf = currentUserId !== '' && currentUserId === u.id;
                      const scopedOrgs = u.allowed_org_ids || [];
                      return (
                        <TableRow key={u.id}>
                          <TableCell>
                            <div style={{ fontWeight: 600 }}>{u.email}</div>
                            <div style={{ fontSize: '0.75rem', color: 'var(--cds-text-secondary)' }}>
                              {u.display_name || '-'}
                            </div>
                          </TableCell>
                          <TableCell style={{ whiteSpace: 'nowrap' }}>
                            <Tag
                              size="sm"
                              type={u.role === 'admin' ? 'purple' : u.role === 'operator' ? 'blue' : 'cool-gray'}
                            >
                              {u.role}
                            </Tag>
                          </TableCell>
                          <TableCell style={{ whiteSpace: 'nowrap' }}>
                            {u.auth_source}
                            {u.oidc_provider_name ? ` (${u.oidc_provider_name})` : ''}
                          </TableCell>
                          <TableCell>
                            {scopedOrgs.length === 0 ? (
                              <Tag size="sm" type="teal">{t('users.scope.all_orgs')}</Tag>
                            ) : (
                              <div style={{ display: 'flex', flexWrap: 'wrap', gap: '0.25rem' }}>
                                {scopedOrgs.map((oid) => (
                                  <Tag key={oid} size="sm" type="cyan">
                                    {orgNameById.get(oid) || oid.slice(0, 8)}
                                  </Tag>
                                ))}
                              </div>
                            )}
                          </TableCell>
                          <TableCell style={{ whiteSpace: 'nowrap' }}>
                            <Tag size="sm" type={u.enabled ? 'green' : 'red'}>
                              {u.enabled ? t('users.status.enabled') : t('users.status.disabled')}
                            </Tag>
                          </TableCell>
                          <TableCell style={{ whiteSpace: 'nowrap' }} title={u.last_login_at || ''}>
                            {u.last_login_at ? formatRelativeTime(u.last_login_at) : t('users.never_logged_in')}
                          </TableCell>
                          <TableCell style={{ whiteSpace: 'nowrap' }}>
                            <div className="rmm-row" style={{ gap: '0.25rem' }}>
                              <Button kind="ghost" size="sm" renderIcon={Report} onClick={() => openAuditForUser(u)}>
                                {t('users.btn.audit')}
                              </Button>
                              <Button kind="ghost" size="sm" renderIcon={Edit} onClick={() => openEditUser(u)}>
                                {t('users.btn.edit')}
                              </Button>
                              <Button
                                kind="ghost"
                                size="sm"
                                renderIcon={Power}
                                disabled={isSelf}
                                onClick={() => void handleToggleUserEnabled(u)}
                              >
                                {u.enabled ? t('users.btn.disable') : t('users.btn.enable')}
                              </Button>
                              <Button
                                kind="danger--ghost"
                                size="sm"
                                renderIcon={TrashCan}
                                disabled={isSelf}
                                onClick={() => void handleDeleteUser(u)}
                              >
                                {t('common.delete')}
                              </Button>
                            </div>
                          </TableCell>
                        </TableRow>
                      );
                    })
                  )}
                </TableBody>
              </Table>
            </TableContainer>
          </TabPanel>

          <TabPanel>
            <Stack gap={4}>
              <Tile>
                <Stack gap={4}>
                  <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start', flexWrap: 'wrap', gap: '0.75rem' }}>
                    <div>
                      <div style={{ display: 'flex', alignItems: 'center', gap: '0.5rem', flexWrap: 'wrap' }}>
                        <h2 className="rmm-section-title" style={{ margin: 0 }}>
                          {t('users.audit.report_title')}
                        </h2>
                        <Tag size="sm" type="purple">ISO/IEC 27001:2022</Tag>
                      </div>
                      <p style={{ fontSize: '0.8125rem', color: 'var(--cds-text-secondary)', marginTop: '0.25rem' }}>
                        {t('users.audit.report_desc')}
                      </p>
                    </div>
                    <div className="rmm-row" style={{ gap: '0.35rem', flexWrap: 'wrap' }}>
                      <Button kind="tertiary" size="sm" onClick={() => applyDatePreset(1)}>24h</Button>
                      <Button kind="tertiary" size="sm" onClick={() => applyDatePreset(7)}>7d</Button>
                      <Button kind="tertiary" size="sm" onClick={() => applyDatePreset(30)}>30d</Button>
                      <Button kind="tertiary" size="sm" onClick={() => applyDatePreset(90)}>90d</Button>
                      <Button kind="ghost" size="sm" onClick={() => applyDatePreset(null)}>{t('users.audit.preset_all')}</Button>
                    </div>
                  </div>

                  {!canExportReports && (
                    <InlineNotification
                      kind="warning"
                      lowContrast
                      hideCloseButton
                      title={t('users.audit.admin_only_title')}
                      subtitle={t('users.audit.admin_only_sub')}
                    />
                  )}

                  <div
                    style={{
                      display: 'grid',
                      gridTemplateColumns: 'repeat(3, minmax(0, 1fr))',
                      gap: '0.75rem',
                    }}
                  >
                    <Select
                      id="audit-user-select"
                      size="sm"
                      labelText={t('users.audit.user')}
                      value={auditUserId}
                      onChange={(e) => setAuditUserId(e.target.value)}
                    >
                      <SelectItem value="" text={t('users.audit.all_users')} />
                      {users.map((u) => (
                        <SelectItem
                          key={u.id}
                          value={u.id}
                          text={`${u.display_name || u.email} (${u.email}) — ${u.role}`}
                        />
                      ))}
                    </Select>
                    <TextInput
                      id="audit-from"
                      type="date"
                      size="sm"
                      labelText={t('users.audit.from')}
                      value={auditFrom}
                      onChange={(e) => setAuditFrom(e.target.value)}
                    />
                    <TextInput
                      id="audit-to"
                      type="date"
                      size="sm"
                      labelText={t('users.audit.to')}
                      value={auditTo}
                      onChange={(e) => setAuditTo(e.target.value)}
                    />
                    <Select
                      id="audit-org"
                      size="sm"
                      labelText={t('common.organization')}
                      value={auditOrgId}
                      onChange={(e) => setAuditOrgId(e.target.value)}
                    >
                      <SelectItem value="" text={t('common.all_orgs')} />
                      {orgs.map((o) => (
                        <SelectItem key={o.id} value={o.id} text={o.name} />
                      ))}
                    </Select>
                    <Select
                      id="audit-report-lang"
                      size="sm"
                      labelText={t('users.audit.report_lang')}
                      value={reportLang}
                      onChange={(e) => setReportLang(e.target.value === 'es' ? 'es' : 'en')}
                    >
                      <SelectItem value="en" text="English (EN)" />
                      <SelectItem value="es" text="Español (ES)" />
                    </Select>

                    <TextInput
                      id="audit-actor"
                      size="sm"
                      labelText={t('users.audit.actor')}
                      placeholder="admin@... / agent:..."
                      value={auditActor}
                      onChange={(e) => setAuditActor(e.target.value)}
                    />
                    <TextInput
                      id="audit-action"
                      size="sm"
                      labelText={t('common.action')}
                      placeholder="auth.user."
                      value={auditAction}
                      onChange={(e) => setAuditAction(e.target.value)}
                    />
                    <Select
                      id="audit-target-type"
                      size="sm"
                      labelText={t('users.audit.target_type')}
                      value={auditTargetType}
                      onChange={(e) => setAuditTargetType(e.target.value)}
                    >
                      <SelectItem value="" text={t('common.all')} />
                      <SelectItem value="user" text="user" />
                      <SelectItem value="oidc_provider" text="oidc_provider" />
                      <SelectItem value="auth_settings" text="auth_settings" />
                      <SelectItem value="script_approval" text="script_approval" />
                      <SelectItem value="audit_report" text="audit_report" />
                      <SelectItem value="agent" text="agent" />
                      <SelectItem value="organization" text="organization" />
                      <SelectItem value="token" text="token" />
                    </Select>
                    <TextInput
                      id="audit-free-search"
                      size="sm"
                      labelText={t('common.search')}
                      placeholder={t('authgov.filter.audit_ph')}
                      value={auditQuery}
                      onChange={(e) => setAuditQuery(e.target.value)}
                    />
                  </div>

                  {selectedAuditUser && (
                    <InlineNotification
                      kind="info"
                      lowContrast
                      title={t('users.audit.user_scope_note', { email: selectedAuditUser.email })}
                      onCloseButtonClick={() => setAuditUserId('')}
                    />
                  )}

                  <div
                    style={{
                      display: 'flex',
                      justifyContent: 'space-between',
                      alignItems: 'center',
                      flexWrap: 'wrap',
                      gap: '1rem',
                      paddingTop: '0.25rem',
                    }}
                  >
                    <Toggle
                      id="audit-include-users"
                      labelText={t('users.audit.include_users')}
                      toggled={includeUsersInPdf}
                      onToggle={(v) => setIncludeUsersInPdf(v)}
                    />
                    <div className="rmm-row" style={{ gap: '0.5rem', flexWrap: 'wrap' }}>
                      <Button kind="ghost" size="md" renderIcon={Reset} onClick={resetAuditFilters}>
                        {t('users.audit.reset_filters')}
                      </Button>
                      <Button
                        id="audit-export-csv"
                        kind="tertiary"
                        size="md"
                        renderIcon={Download}
                        disabled={exporting !== null || !canExportReports}
                        onClick={() => void handleExport('csv')}
                      >
                        {exporting === 'csv' ? t('users.audit.exporting') : t('users.audit.download_csv')}
                      </Button>
                      <Button
                        id="audit-export-ods"
                        kind="secondary"
                        size="md"
                        renderIcon={Download}
                        disabled={exporting !== null || !canExportReports}
                        onClick={() => void handleExport('ods')}
                      >
                        {exporting === 'ods' ? t('users.audit.exporting') : t('users.audit.download_ods')}
                      </Button>
                      <Button
                        id="audit-export-xlsx"
                        kind="secondary"
                        size="md"
                        renderIcon={Download}
                        disabled={exporting !== null || !canExportReports}
                        onClick={() => void handleExport('xlsx')}
                      >
                        {exporting === 'xlsx' ? t('users.audit.exporting') : t('users.audit.download_xlsx')}
                      </Button>
                      <Button
                        id="audit-export-pdf"
                        kind="primary"
                        size="md"
                        renderIcon={DocumentPdf}
                        disabled={exporting !== null || !canExportReports}
                        onClick={() => void handleExport('pdf')}
                      >
                        {exporting === 'pdf' ? t('users.audit.exporting') : t('users.audit.download_pdf')}
                      </Button>
                    </div>
                  </div>

                  {lastExport && (
                    <InlineNotification
                      kind="success"
                      lowContrast
                      title={t('users.audit.last_export_title', {
                        format: lastExport.format.toUpperCase(),
                        file: lastExport.fileName,
                      })}
                      subtitle={t('users.audit.last_export_meta', {
                        id: lastExport.reportId,
                        records: lastExport.recordCount,
                        total: lastExport.totalCount,
                        sha: lastExport.sha256,
                      })}
                      onCloseButtonClick={() => setLastExport(null)}
                    />
                  )}
                </Stack>
              </Tile>

              {controlCoverage.length > 0 && (
                <Tile>
                  <div style={{ fontSize: '0.75rem', fontWeight: 600, marginBottom: '0.5rem', color: 'var(--cds-text-secondary)' }}>
                    {t('users.audit.coverage_title')}
                  </div>
                  <div style={{ display: 'flex', flexWrap: 'wrap', gap: '0.35rem' }}>
                    {controlCoverage.map(([ctrl, cnt]) => (
                      <Tag key={ctrl} size="sm" type="blue">
                        {ctrl} ({cnt})
                      </Tag>
                    ))}
                  </div>
                </Tile>
              )}

              <TableContainer title={t('users.audit.preview_title', { count: auditLogs.length })}>
                <Table size="sm">
                  <TableHead>
                    <TableRow>
                      <TableHeader>{t('common.time')}</TableHeader>
                      <TableHeader>{t('users.audit.col_control')}</TableHeader>
                      <TableHeader>{t('users.audit.col_impact')}</TableHeader>
                      <TableHeader>{t('common.actor')}</TableHeader>
                      <TableHeader>{t('common.action')}</TableHeader>
                      <TableHeader>{t('authgov.col.target')}</TableHeader>
                      <TableHeader>{t('authgov.col.details')}</TableHeader>
                    </TableRow>
                  </TableHead>
                  <TableBody>
                    {auditLogs.length === 0 ? (
                      <TableRow>
                        <TableCell colSpan={7}>{t('users.audit.empty')}</TableCell>
                      </TableRow>
                    ) : (
                      auditLogs.map((a) => {
                        const meta = classifyControlClient(a.action);
                        const detail = formatAuditDetails(a.details, a.target_type, a.target_id);
                        const isExpanded = !detail.empty && expandedAuditIds.has(a.id);
                        return (
                          <Fragment key={a.id}>
                            <TableRow
                              onClick={detail.empty ? undefined : () => toggleAuditExpanded(a.id)}
                              style={detail.empty ? undefined : { cursor: 'pointer' }}
                            >
                              <TableCell className="rmm-tabular" style={{ whiteSpace: 'nowrap' }} title={a.created_at}>
                                {new Date(a.created_at).toISOString().replace('T', ' ').slice(0, 19)} UTC
                              </TableCell>
                              <TableCell className="rmm-mono" style={{ whiteSpace: 'nowrap', fontSize: '0.75rem' }}>
                                {meta.ctrl}
                              </TableCell>
                              <TableCell style={{ whiteSpace: 'nowrap' }}>
                                <Tag size="sm" type={impactTagType(meta.impact)}>
                                  {meta.impact.toUpperCase()}
                                </Tag>
                              </TableCell>
                              <TableCell style={{ whiteSpace: 'nowrap' }}>{a.actor}</TableCell>
                              <TableCell style={{ whiteSpace: 'nowrap' }}>
                                <Tag size="sm" type="blue">{a.action}</Tag>
                              </TableCell>
                              <TableCell className="rmm-mono" style={{ whiteSpace: 'nowrap', fontSize: '0.75rem' }}>
                                {a.target_type}: {a.target_id.slice(0, 14)}
                              </TableCell>
                              <TableCell style={{ maxWidth: '420px', width: '38%' }}>
                                {detail.empty ? (
                                  <span className="rmm-mono" style={{ fontSize: '0.75rem', color: 'var(--cds-text-helper)' }}>
                                    -
                                  </span>
                                ) : (
                                  <button
                                    type="button"
                                    aria-expanded={isExpanded}
                                    data-testid="audit-detail-toggle"
                                    title={isExpanded ? t('users.audit.collapse_json') : detail.compact}
                                    onClick={(e) => {
                                      e.stopPropagation();
                                      toggleAuditExpanded(a.id);
                                    }}
                                    style={{
                                      display: 'flex',
                                      alignItems: 'center',
                                      gap: '0.35rem',
                                      width: '100%',
                                      maxWidth: '400px',
                                      padding: 0,
                                      border: 'none',
                                      background: 'transparent',
                                      color: 'var(--cds-text-primary)',
                                      textAlign: 'left',
                                      cursor: 'pointer',
                                      fontSize: '0.75rem',
                                    }}
                                  >
                                    {isExpanded ? (
                                      <ChevronDown size={14} style={{ flexShrink: 0, color: 'var(--cds-icon-secondary)' }} />
                                    ) : (
                                      <ChevronRight size={14} style={{ flexShrink: 0, color: 'var(--cds-icon-secondary)' }} />
                                    )}
                                    <span
                                      className="rmm-mono"
                                      style={{
                                        overflow: 'hidden',
                                        textOverflow: 'ellipsis',
                                        whiteSpace: 'nowrap',
                                        minWidth: 0,
                                        flex: 1,
                                      }}
                                    >
                                      {detail.compact}
                                    </span>
                                  </button>
                                )}
                              </TableCell>
                            </TableRow>
                            {isExpanded && (
                              <TableRow>
                                <TableCell
                                  colSpan={7}
                                  style={{
                                    padding: '0.5rem 1rem 0.75rem 1.5rem',
                                    background: 'var(--cds-layer-02)',
                                  }}
                                >
                                  <pre
                                    className="rmm-mono"
                                    data-testid="audit-detail-pretty"
                                    style={{
                                      margin: 0,
                                      padding: '0.75rem 0.9rem',
                                      background: 'var(--cds-layer-01)',
                                      border: '1px solid var(--cds-border-subtle-01)',
                                      borderLeft: '3px solid var(--cds-interactive)',
                                      fontSize: '0.75rem',
                                      lineHeight: 1.5,
                                      whiteSpace: 'pre',
                                      overflowX: 'auto',
                                    }}
                                  >
                                    {detail.pretty}
                                  </pre>
                                </TableCell>
                              </TableRow>
                            )}
                          </Fragment>
                        );
                      })
                    )}
                  </TableBody>
                </Table>
              </TableContainer>
            </Stack>
          </TabPanel>
        </TabPanels>
      </Tabs>

      <Modal
        open={userModalOpen}
        modalHeading={editingUserId ? t('users.modal.edit_title') : t('users.modal.create_title')}
        primaryButtonText={t('users.modal.save')}
        secondaryButtonText={t('common.cancel')}
        onRequestClose={() => setUserModalOpen(false)}
        onRequestSubmit={() => void handleSaveUser()}
      >
        <Stack gap={4}>
          <TextInput
            id="um-email"
            labelText={t('authgov.users.email')}
            disabled={Boolean(editingUserId)}
            value={userForm.email}
            onChange={(e) => setUserForm({ ...userForm, email: e.target.value })}
          />
          <TextInput
            id="um-name"
            labelText={t('common.display_name')}
            value={userForm.display_name}
            onChange={(e) => setUserForm({ ...userForm, display_name: e.target.value })}
          />
          <Select
            id="um-role"
            labelText={t('authgov.col.role')}
            helperText={
              userForm.role === 'admin'
                ? t('users.role_help.admin')
                : userForm.role === 'operator'
                  ? t('users.role_help.operator')
                  : t('users.role_help.viewer')
            }
            value={userForm.role}
            onChange={(e) => setUserForm({ ...userForm, role: e.target.value })}
          >
            <SelectItem value="admin" text={t('common.role.admin')} />
            <SelectItem value="operator" text={t('common.role.operator')} />
            <SelectItem value="viewer" text={t('common.role.viewer')} />
          </Select>
          <FilterableMultiSelect
            id="um-allowed-orgs"
            titleText={t('users.col.org_scope')}
            placeholder={t('users.scope.placeholder')}
            items={orgOptions}
            itemToString={(item) => (item ? item.label : '')}
            selectedItems={orgOptions.filter((o) => userForm.allowed_org_ids.includes(o.id))}
            onChange={({ selectedItems }) =>
              setUserForm({ ...userForm, allowed_org_ids: selectedItems.map((x) => x.id) })
            }
          />
          <TextInput
            id="um-pass"
            type="password"
            labelText={editingUserId ? t('users.modal.reset_password') : t('users.modal.password')}
            value={userForm.password}
            onChange={(e) => setUserForm({ ...userForm, password: e.target.value })}
          />
          {editingUserId && (
            <Toggle
              id="um-enabled"
              labelText={t('authgov.users.enabled')}
              toggled={userForm.enabled}
              onToggle={(v) => setUserForm({ ...userForm, enabled: v })}
            />
          )}
        </Stack>
      </Modal>
    </div>
  );
}
