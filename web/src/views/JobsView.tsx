import { useMemo, useState } from 'react';
import {
  Button,
  DataTable,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableHeader,
  TableRow,
  TableToolbar,
  TableToolbarContent,
  TableToolbarSearch,
  Tag,
} from '@carbon/react';
import { Terminal } from '@carbon/icons-react';
import { formatRelativeTime } from '../api/client';
import { statusTagType } from '../components/LiveOutputDrawer';
import { PageHelpLink } from '../components/PageHelpLink';
import { useConsole } from '../context/ConsoleContext';
import { useI18n } from '../i18n';

export function JobsView() {
  const { jobs, openJobInDrawer } = useConsole();
  const { t, tStatus } = useI18n();
  const [search, setSearch] = useState('');

  const headersDef = useMemo(
    () => [
      { key: 'created', header: t('jobs.col.created') },
      { key: 'agent', header: t('jobs.col.endpoint') },
      { key: 'kind', header: t('jobs.col.kind') },
      { key: 'summary', header: t('jobs.col.summary') },
      { key: 'status', header: t('jobs.col.status') },
      { key: 'exit', header: `${t('jobs.col.exit')} / ${t('jobs.col.duration')}` },
      { key: 'actions', header: t('common.actions') },
    ],
    [t],
  );

  const filtered = useMemo(() => {
    const q = search.trim().toLowerCase();
    if (!q) return jobs;
    return jobs.filter(
      (j) =>
        (j.agent_hostname || '').toLowerCase().includes(q) ||
        j.kind.toLowerCase().includes(q) ||
        (j.summary || '').toLowerCase().includes(q) ||
        j.status.toLowerCase().includes(q) ||
        j.id.toLowerCase().includes(q),
    );
  }, [jobs, search]);

  const jobMap = useMemo(() => new Map(jobs.map((j) => [j.id, j])), [jobs]);

  const rows = useMemo(
    () =>
      filtered.map((j) => ({
        id: j.id,
        created: formatRelativeTime(j.created_at),
        agent: j.agent_hostname || j.agent_id.slice(0, 8),
        kind: j.kind,
        summary: j.summary || '-',
        status: j.status,
        exit: j.exit_code !== undefined ? `${j.exit_code}` : '-',
        actions: '',
      })),
    [filtered],
  );

  return (
    <div>
      <div className="rmm-page-header">
        <div>
          <div style={{ display: 'flex', alignItems: 'center', gap: '0.5rem', flexWrap: 'wrap' }}>
            <h1 className="rmm-page-title">{t('jobs.title')}</h1>
            <PageHelpLink viewId="jobs" />
          </div>
          <p className="rmm-page-subtitle">{t('jobs.subtitle')}</p>
        </div>
      </div>

      <DataTable rows={rows} headers={headersDef} isSortable>
        {({
          rows: tableRows,
          headers,
          getHeaderProps,
          getRowProps,
          getTableProps,
          getTableContainerProps,
        }) => (
          <TableContainer title={`${t('jobs.title')} (${filtered.length})`} {...getTableContainerProps()}>
            <TableToolbar>
              <TableToolbarContent>
                <TableToolbarSearch
                  persistent
                  placeholder={t('jobs.search_placeholder')}
                  value={search}
                  onChange={(e) => setSearch(typeof e === 'string' ? e : e.target.value)}
                />
              </TableToolbarContent>
            </TableToolbar>

            <Table {...getTableProps()} size="md">
              <TableHead>
                <TableRow>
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
                    <TableCell colSpan={headers.length}>{t('drawer.no_job')}</TableCell>
                  </TableRow>
                ) : (
                  tableRows.map((row) => {
                    const j = jobMap.get(row.id);
                    const { key: rowKey, ...rowProps } = getRowProps({ row });
                    return (
                      <TableRow key={rowKey} {...rowProps}>
                        <TableCell className="rmm-tabular" style={{ whiteSpace: 'nowrap' }}>
                          {formatRelativeTime(j?.created_at)}
                        </TableCell>
                        <TableCell style={{ fontWeight: 600, whiteSpace: 'nowrap' }}>
                          {j?.agent_hostname || j?.agent_id.slice(0, 8)}
                        </TableCell>
                        <TableCell>
                          <Tag size="sm" type="cool-gray">
                            {j?.kind}
                          </Tag>
                        </TableCell>
                        <TableCell>{j?.summary || '-'}</TableCell>
                        <TableCell>
                          <Tag size="sm" type={statusTagType(j?.status || '')}>
                            {tStatus(j?.status || '')}
                          </Tag>
                        </TableCell>
                        <TableCell className="rmm-mono" style={{ whiteSpace: 'nowrap' }}>
                          {j?.exit_code !== undefined
                            ? t('drawer.exit_code', { code: j.exit_code })
                            : '-'}
                          {j?.duration_ms ? ` · ${(j.duration_ms / 1000).toFixed(1)}s` : ''}
                        </TableCell>
                        <TableCell>
                          <Button
                            kind="ghost"
                            size="sm"
                            renderIcon={Terminal}
                            onClick={() => j && openJobInDrawer(j)}
                          >
                            {t('jobs.action.view_output')}
                          </Button>
                        </TableCell>
                      </TableRow>
                    );
                  })
                )}
              </TableBody>
            </Table>
          </TableContainer>
        )}
      </DataTable>
    </div>
  );
}
