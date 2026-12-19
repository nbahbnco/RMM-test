import { useMemo, useState } from 'react';
import {
  Button,
  Checkbox,
  ComposedModal,
  DataTable,
  Dropdown,
  ModalBody,
  ModalFooter,
  ModalHeader,
  Select,
  SelectItem,
  Stack,
  Table,
  TableBatchAction,
  TableBatchActions,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableHeader,
  TableRow,
  TableSelectAll,
  TableSelectRow,
  TableToolbar,
  TableToolbarContent,
  TableToolbarSearch,
  Tag,
  Tile,
} from '@carbon/react';
import {
  Application,
  ChartColumn,
  Code,
  Edit,
  Terminal,
  UpdateNow,
} from '@carbon/icons-react';
import { apiJSON, formatRelativeTime } from '../api/client';
import type { Agent } from '../api/types';
import { PageHelpLink } from '../components/PageHelpLink';
import { useConsole } from '../context/ConsoleContext';
import { useI18n } from '../i18n';

const HEADER_KEYS = [
  { key: 'hostname', headerKey: 'common.endpoint' },
  { key: 'status', headerKey: 'common.status' },
  { key: 'org', headerKey: 'endpoints.col.org_groups' },
  { key: 'os', headerKey: 'endpoints.col.os_agent' },
  { key: 'user', headerKey: 'endpoints.col.active_user' },
  { key: 'last_seen', headerKey: 'monitor.col.last_seen' },
  { key: 'actions', headerKey: 'common.actions' },
] as const;

export function EndpointsView() {
  const {
    agents,
    orgs,
    groups,
    orgGroups,
    selectedAgentIds,
    setSelectedAgentIds,
    setActiveView,
    openLiveForAgent,
    refreshAll,
    notify,
  } = useConsole();
  const { t } = useI18n();

  const [orgFilter, setOrgFilter] = useState<string>('all');
  const [statusFilter, setStatusFilter] = useState<string>('all');
  const [search, setSearch] = useState<string>('');

  // Endpoint classification modal state
  const [editingAgent, setEditingAgent] = useState<Agent | null>(null);
  const [editOrgId, setEditOrgId] = useState<string>('');
  const [editGroupIds, setEditGroupIds] = useState<string[]>([]);
  const [editOrgGroupIds, setEditOrgGroupIds] = useState<string[]>([]);
  const [saving, setSaving] = useState(false);

  const onlineCount = useMemo(() => agents.filter((a) => a.online).length, [agents]);

  const HEADERS = useMemo(
    () => HEADER_KEYS.map((h) => ({ key: h.key, header: t(h.headerKey) })),
    [t],
  );

  const filteredAgents = useMemo(() => {
    const q = search.trim().toLowerCase();
    return agents.filter((a) => {
      if (orgFilter !== 'all' && a.org_id !== orgFilter) return false;
      if (statusFilter === 'online' && !a.online) return false;
      if (statusFilter === 'offline' && a.online) return false;
      if (!q) return true;
      return (
        a.hostname.toLowerCase().includes(q) ||
        (a.org_name || '').toLowerCase().includes(q) ||
        (a.os_version || '').toLowerCase().includes(q) ||
        (a.active_user || '').toLowerCase().includes(q) ||
        a.id.toLowerCase().includes(q)
      );
    });
  }, [agents, orgFilter, statusFilter, search]);

  const rows = useMemo(
    () =>
      filteredAgents.map((a) => ({
        id: a.id,
        hostname: a.hostname,
        status: a.online ? t('common.online') : t('common.offline'),
        org: a.org_name || t('endpoints.org.default'),
        os: `${a.os}/${a.arch} ${a.os_version || ''}`,
        user: a.active_user || '-',
        last_seen: formatRelativeTime(a.last_seen_at),
        actions: '',
      })),
    [filteredAgents, t],
  );

  const agentMap = useMemo(() => new Map(agents.map((a) => [a.id, a])), [agents]);

  const openClassifyModal = (ag: Agent) => {
    setEditingAgent(ag);
    setEditOrgId(ag.org_id);
    setEditGroupIds((ag.groups || []).map((g) => g.id));
    setEditOrgGroupIds((ag.org_groups || []).map((g) => g.id));
  };

  const handleSaveClassify = async () => {
    if (!editingAgent) return;
    setSaving(true);
    try {
      await apiJSON(`/api/v1/agents/${encodeURIComponent(editingAgent.id)}`, {
        method: 'PATCH',
        body: JSON.stringify({
          org_id: editOrgId,
          group_ids: editGroupIds,
          org_group_ids: editOrgGroupIds,
        }),
      });
      notify('success', t('endpoints.notify.updated'), t('endpoints.notify.classify_saved_detail', { hostname: editingAgent.hostname }));
      setEditingAgent(null);
      await refreshAll();
    } catch (ex) {
      notify('error', t('endpoints.notify.update_failed'), ex instanceof Error ? ex.message : String(ex));
    } finally {
      setSaving(false);
    }
  };

  const triggerBatchScan = async (kind: 'inventory' | 'updates', ids: string[]) => {
    const endpoint = kind === 'inventory' ? '/api/v1/inventory/scan' : '/api/v1/windows-updates/scan';
    try {
      await apiJSON(endpoint, {
        method: 'POST',
        body: JSON.stringify({ agent_ids: ids }),
      });
      notify(
        'success',
        kind === 'inventory' ? t('endpoints.notify.inventory_scan_queued') : t('endpoints.notify.updates_scan_queued'),
        t('endpoints.notify.dispatched_detail', { count: ids.length }),
      );
      await refreshAll();
    } catch (ex) {
      notify('error', t('endpoints.notify.scan_failed'), ex instanceof Error ? ex.message : String(ex));
    }
  };

  const orgSpecificGroups = useMemo(
    () => orgGroups.filter((og) => og.org_id === editOrgId),
    [orgGroups, editOrgId],
  );

  return (
    <div>
      <div className="rmm-page-header">
        <div>
          <div style={{ display: 'flex', alignItems: 'center', gap: '0.5rem', flexWrap: 'wrap' }}>
            <h1 className="rmm-page-title">{t('endpoints.title')}</h1>
            <PageHelpLink viewId="endpoints" />
          </div>
          <p className="rmm-page-subtitle">{t('endpoints.subtitle')}</p>
        </div>
        <div className="rmm-row">
          <Select
            id="fleet-org-filter"
            labelText=""
            hideLabel
            size="sm"
            value={orgFilter}
            onChange={(e) => setOrgFilter(e.target.value)}
            style={{ minWidth: '180px' }}
          >
            <SelectItem value="all" text={t('common.all_orgs')} />
            {orgs.map((o) => (
              <SelectItem key={o.id} value={o.id} text={o.name} />
            ))}
          </Select>
          <Dropdown
            id="fleet-status-filter"
            titleText=""
            hideLabel
            size="sm"
            label={t('common.status')}
            items={[
              { id: 'all', label: t('endpoints.filter.all_status') },
              { id: 'online', label: t('common.online') },
              { id: 'offline', label: t('common.offline') },
            ]}
            selectedItem={
              statusFilter === 'online'
                ? { id: 'online', label: t('common.online') }
                : statusFilter === 'offline'
                  ? { id: 'offline', label: t('common.offline') }
                  : { id: 'all', label: t('endpoints.filter.all_status') }
            }
            onChange={({ selectedItem }) => setStatusFilter(selectedItem?.id || 'all')}
            style={{ minWidth: '150px' }}
          />
        </div>
      </div>

      <div className="rmm-kpi-grid">
        <Tile className="rmm-kpi-tile rmm-kpi-tile--accent">
          <div className="rmm-kpi-label">{t('endpoints.stat.total')}</div>
          <div className="rmm-kpi-value">{agents.length}</div>
          <div className="rmm-kpi-sub">{t('common.all_orgs')}</div>
        </Tile>
        <Tile className="rmm-kpi-tile rmm-kpi-tile--success">
          <div className="rmm-kpi-label">{t('endpoints.stat.online')}</div>
          <div className="rmm-kpi-value">{onlineCount}</div>
          <div className="rmm-kpi-sub">mTLS WebSocket</div>
        </Tile>
        <Tile className="rmm-kpi-tile">
          <div className="rmm-kpi-label">{t('endpoints.filter.orgs')}</div>
          <div className="rmm-kpi-value">{orgs.length}</div>
          <div className="rmm-kpi-sub">
            {t('endpoints.stat.groups_sub', { global: groups.length, orgs: orgGroups.length })}
          </div>
        </Tile>
        <Tile className="rmm-kpi-tile">
          <div className="rmm-kpi-label">{t('endpoints.selection.targeted')}</div>
          <div className="rmm-kpi-value">{selectedAgentIds.length}</div>
          <div className="rmm-kpi-sub">{t('endpoints.selection.shared_hint')}</div>
        </Tile>
      </div>

      <DataTable rows={rows} headers={HEADERS} isSortable>
        {({
          rows: tableRows,
          headers,
          getHeaderProps,
          getRowProps,
          getSelectionProps,
          getBatchActionProps,
          getTableProps,
          getTableContainerProps,
          selectedRows,
        }) => {
          const batchProps = getBatchActionProps();
          const selectedIds = selectedRows.map((r) => r.id);

          return (
            <TableContainer
              title={t('endpoints.selection.managed')}
              description={t('endpoints.selection.description')}
              {...getTableContainerProps()}
            >
              <TableToolbar>
                <TableBatchActions
                  {...batchProps}
                  onCancel={() => {
                    batchProps.onCancel();
                    setSelectedAgentIds([]);
                  }}
                >
                  <TableBatchAction
                    tabIndex={batchProps.shouldShowBatchActions ? 0 : -1}
                    renderIcon={Code}
                    onClick={() => {
                      setSelectedAgentIds(selectedIds);
                      setActiveView('scripts');
                    }}
                  >
                    {t('endpoints.batch.run_script')}
                  </TableBatchAction>
                  <TableBatchAction
                    tabIndex={batchProps.shouldShowBatchActions ? 0 : -1}
                    renderIcon={Application}
                    onClick={() => {
                      setSelectedAgentIds(selectedIds);
                      setActiveView('apps');
                    }}
                  >
                    {t('endpoints.batch.deploy_software')}
                  </TableBatchAction>
                  <TableBatchAction
                    tabIndex={batchProps.shouldShowBatchActions ? 0 : -1}
                    renderIcon={ChartColumn}
                    onClick={() => void triggerBatchScan('inventory', selectedIds)}
                  >
                    {t('endpoints.batch.scan_inventory')}
                  </TableBatchAction>
                  <TableBatchAction
                    tabIndex={batchProps.shouldShowBatchActions ? 0 : -1}
                    renderIcon={UpdateNow}
                    onClick={() => void triggerBatchScan('updates', selectedIds)}
                  >
                    {t('endpoints.batch.scan_updates')}
                  </TableBatchAction>
                </TableBatchActions>

                <TableToolbarContent aria-hidden={batchProps.shouldShowBatchActions}>
                  <TableToolbarSearch
                    persistent
                    placeholder={t('endpoints.filter.ph')}
                    value={search}
                    onChange={(e) => setSearch(typeof e === 'string' ? e : e.target.value)}
                  />
                  <Button
                    kind="primary"
                    size="sm"
                    onClick={() => setActiveView('orgs')}
                  >
                    {t('endpoints.action.enrollment_tokens')}
                  </Button>
                </TableToolbarContent>
              </TableToolbar>

              <Table {...getTableProps()} size="md">
                <TableHead>
                  <TableRow>
                    <TableSelectAll
                      {...getSelectionProps()}
                      onSelect={(e) => {
                        getSelectionProps().onSelect(e);
                        if (selectedRows.length === filteredAgents.length) {
                          setSelectedAgentIds([]);
                        } else {
                          setSelectedAgentIds(filteredAgents.map((a) => a.id));
                        }
                      }}
                    />
                    {headers.map((header) => {
                      const { key, ...rest } = getHeaderProps({ header });
                      return (
                        <TableHeader key={key} {...rest}>
                          {header.header}
                        </TableHeader>
                      );
                    })}
                  </TableRow>
                </TableHead>
                <TableBody>
                  {tableRows.length === 0 ? (
                    <TableRow>
                      <TableCell colSpan={headers.length + 1}>
                        <div style={{ padding: '1.5rem 0', color: 'var(--cds-text-secondary)' }}>
                          {t('endpoints.empty.no_match')}
                        </div>
                      </TableCell>
                    </TableRow>
                  ) : (
                    tableRows.map((row) => {
                      const ag = agentMap.get(row.id);
                      const { key: rowKey, ...rowProps } = getRowProps({ row });
                      const selProps = getSelectionProps({ row });
                      return (
                        <TableRow key={rowKey} {...rowProps}>
                          <TableSelectRow
                            {...selProps}
                            onSelect={(e) => {
                              selProps.onSelect(e);
                              setSelectedAgentIds((prev) =>
                                prev.includes(row.id)
                                  ? prev.filter((id) => id !== row.id)
                                  : [...prev, row.id],
                              );
                            }}
                          />
                          <TableCell>
                            <div style={{ fontWeight: 600 }}>{ag?.hostname || row.id}</div>
                            <div className="rmm-mono" style={{ fontSize: '0.75rem', color: 'var(--cds-text-secondary)' }}>
                              {row.id.slice(0, 8)}
                              {ag?.cpu_count ? ` · ${ag.cpu_count}c` : ''}
                              {ag?.total_ram_mb ? ` · ${(ag.total_ram_mb / 1024).toFixed(0)} GB` : ''}
                            </div>
                          </TableCell>
                          <TableCell>
                            <Tag size="sm" type={ag?.online ? 'green' : 'red'}>
                              {ag?.online ? t('common.online') : t('common.offline')}
                            </Tag>
                          </TableCell>
                          <TableCell>
                            <div style={{ fontWeight: 500, marginBottom: '0.25rem' }}>
                              {ag?.org_name || t('endpoints.org.default')}
                            </div>
                            <div style={{ display: 'flex', flexWrap: 'wrap', gap: '0.25rem' }}>
                              {(ag?.groups || []).map((g) => (
                                <Tag key={g.id} size="sm" type="blue">
                                  {g.name}
                                </Tag>
                              ))}
                              {(ag?.org_groups || []).map((g) => (
                                <Tag key={g.id} size="sm" type="purple">
                                  {g.name}
                                </Tag>
                              ))}
                            </div>
                          </TableCell>
                          <TableCell>
                            <div>{ag?.os_version || `${ag?.os}/${ag?.arch}`}</div>
                            <div className="rmm-mono" style={{ fontSize: '0.75rem', color: 'var(--cds-text-secondary)' }}>
                              v{ag?.agent_version || '?'} · {ag?.os}/{ag?.arch}
                            </div>
                          </TableCell>
                          <TableCell className="rmm-mono">{ag?.active_user || '-'}</TableCell>
                          <TableCell className="rmm-tabular">
                            {formatRelativeTime(ag?.last_seen_at)}
                          </TableCell>
                          <TableCell>
                            <div style={{ display: 'flex', gap: '0.25rem' }}>
                              <Button
                                kind="ghost"
                                size="sm"
                                hasIconOnly
                                renderIcon={Terminal}
                                iconDescription={t('endpoints.icon.terminal')}
                                disabled={!ag?.online}
                                onClick={() => openLiveForAgent(row.id)}
                              />
                              <Button
                                kind="ghost"
                                size="sm"
                                hasIconOnly
                                renderIcon={Edit}
                                iconDescription={t('endpoints.icon.classify')}
                                onClick={() => ag && openClassifyModal(ag)}
                              />
                            </div>
                          </TableCell>
                        </TableRow>
                      );
                    })
                  )}
                </TableBody>
              </Table>
            </TableContainer>
          );
        }}
      </DataTable>

      <ComposedModal open={Boolean(editingAgent)} onClose={() => setEditingAgent(null)} size="sm">
        <ModalHeader
          label={t('endpoints.classify.title')}
          title={editingAgent ? t('endpoints.classify.configure', { hostname: editingAgent.hostname }) : ''}
        />
        <ModalBody>
          <Stack gap={5}>
            <Select
              id="classify-org"
              labelText={t('common.organization')}
              value={editOrgId}
              onChange={(e) => {
                setEditOrgId(e.target.value);
                setEditOrgGroupIds([]);
              }}
            >
              {orgs.map((o) => (
                <SelectItem key={o.id} value={o.id} text={o.name} />
              ))}
            </Select>

            <div>
              <div style={{ fontSize: '0.75rem', color: 'var(--cds-text-secondary)', marginBottom: '0.5rem' }}>
                {t('orgs.tab.global_groups')}
              </div>
              {groups.map((g) => (
                <Checkbox
                  key={g.id}
                  id={`cg-${g.id}`}
                  labelText={g.name}
                  checked={editGroupIds.includes(g.id)}
                  onChange={(_, { checked }) =>
                    setEditGroupIds((prev) =>
                      checked ? [...prev, g.id] : prev.filter((x) => x !== g.id),
                    )
                  }
                />
              ))}
            </div>

            {orgSpecificGroups.length > 0 && (
              <div>
                <div style={{ fontSize: '0.75rem', color: 'var(--cds-text-secondary)', marginBottom: '0.5rem' }}>
                  {t('endpoints.classify.org_groups')}
                </div>
                {orgSpecificGroups.map((og) => (
                  <Checkbox
                    key={og.id}
                    id={`og-${og.id}`}
                    labelText={og.name}
                    checked={editOrgGroupIds.includes(og.id)}
                    onChange={(_, { checked }) =>
                      setEditOrgGroupIds((prev) =>
                        checked ? [...prev, og.id] : prev.filter((x) => x !== og.id),
                      )
                    }
                  />
                ))}
              </div>
            )}
          </Stack>
        </ModalBody>
        <ModalFooter>
          <Button kind="secondary" onClick={() => setEditingAgent(null)}>
            {t('common.cancel')}
          </Button>
          <Button kind="primary" disabled={saving} onClick={() => void handleSaveClassify()}>
            {saving ? t('endpoints.classify.saving') : t('endpoints.classify.save')}
          </Button>
        </ModalFooter>
      </ComposedModal>
    </div>
  );
}
