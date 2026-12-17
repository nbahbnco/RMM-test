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
import { useConsole } from '../context/ConsoleContext';

const HEADERS = [
  { key: 'created', header: 'Dispatched' },
  { key: 'agent', header: 'Endpoint' },
  { key: 'kind', header: 'Kind' },
  { key: 'summary', header: 'Summary' },
  { key: 'status', header: 'Status' },
  { key: 'exit', header: 'Exit / Duration' },
  { key: 'actions', header: 'Output' },
];

export function JobsView() {
  const { jobs, openJobInDrawer } = useConsole();
  const [search, setSearch] = useState('');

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
          <h1 className="rmm-page-title">Jobs &amp; Activity</h1>
          <p className="rmm-page-subtitle">
            Fleet execution ledger across scripts, deployments, updates, ADMX policies, and scans
          </p>
        </div>
      </div>

      <DataTable rows={rows} headers={HEADERS} isSortable>
        {({
          rows: tableRows,
          headers,
          getHeaderProps,
          getRowProps,
          getTableProps,
          getTableContainerProps,
        }) => (
          <TableContainer title={`Recent Jobs (${filtered.length})`} {...getTableContainerProps()}>
            <TableToolbar>
              <TableToolbarContent>
                <TableToolbarSearch
                  persistent
                  placeholder="Filter by endpoint, job kind, status, or summary..."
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
                    <TableCell colSpan={headers.length}>No jobs recorded yet.</TableCell>
                  </TableRow>
                ) : (
                  tableRows.map((row) => {
                    const j = jobMap.get(row.id);
                    const { key: rowKey, ...rowProps } = getRowProps({ row });
                    return (
                      <TableRow key={rowKey} {...rowProps}>
                        <TableCell className="rmm-tabular">
                          {formatRelativeTime(j?.created_at)}
                        </TableCell>
                        <TableCell style={{ fontWeight: 600 }}>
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
                            {j?.status}
                          </Tag>
                        </TableCell>
                        <TableCell className="rmm-mono">
                          {j?.exit_code !== undefined ? `exit ${j.exit_code}` : '-'}
                          {j?.duration_ms ? ` · ${(j.duration_ms / 1000).toFixed(1)}s` : ''}
                        </TableCell>
                        <TableCell>
                          <Button
                            kind="ghost"
                            size="sm"
                            renderIcon={Terminal}
                            onClick={() => j && openJobInDrawer(j)}
                          >
                            View Output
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
