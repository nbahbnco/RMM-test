import { Button, Tag } from '@carbon/react';
import { ChevronDown, ChevronUp, Terminal, TrashCan } from '@carbon/icons-react';
import { useConsole } from '../context/ConsoleContext';

export function statusTagType(
  status: string,
): 'green' | 'red' | 'blue' | 'warm-gray' | 'cool-gray' | 'purple' | 'magenta' | 'teal' {
  switch (status) {
    case 'succeeded':
    case 'completed':
    case 'installed':
    case 'applied':
    case 'compliant':
      return 'green';
    case 'failed':
    case 'timed_out':
    case 'error':
      return 'red';
    case 'running':
    case 'in_progress':
      return 'blue';
    case 'queued':
    case 'pending':
      return 'warm-gray';
    default:
      return 'cool-gray';
  }
}

export function LiveOutputDrawer() {
  const { drawerOpen, setDrawerOpen, drawerJob, drawerOutput, drawerStreaming, clearDrawer } =
    useConsole();

  return (
    <div className="rmm-drawer" role="region" aria-label="Live Job Output Drawer">
      <div className="rmm-drawer-bar" onClick={() => setDrawerOpen(!drawerOpen)}>
        <div style={{ display: 'flex', alignItems: 'center', gap: '0.625rem', minWidth: 0 }}>
          <Terminal size={16} />
          <strong style={{ fontSize: '0.8125rem' }}>Live Job Output</strong>
          {drawerJob ? (
            <>
              <Tag size="sm" type={statusTagType(drawerJob.status)}>
                {drawerStreaming ? 'streaming' : drawerJob.status}
              </Tag>
              <span
                className="rmm-mono"
                style={{
                  fontSize: '0.75rem',
                  color: '#c6c6c6',
                  overflow: 'hidden',
                  textOverflow: 'ellipsis',
                  whiteSpace: 'nowrap',
                }}
              >
                {drawerJob.agent_hostname || drawerJob.agent_id.slice(0, 8)} ·{' '}
                {drawerJob.summary || drawerJob.kind}
                {drawerJob.exit_code !== undefined ? ` · exit ${drawerJob.exit_code}` : ''}
              </span>
            </>
          ) : (
            <span style={{ fontSize: '0.75rem', color: '#8d8d8d' }}>
              Select a job or run a script to stream real-time output
            </span>
          )}
        </div>
        <div
          style={{ display: 'flex', alignItems: 'center', gap: '0.375rem' }}
          onClick={(e) => e.stopPropagation()}
        >
          {drawerJob && (
            <Button
              kind="ghost"
              size="sm"
              hasIconOnly
              renderIcon={TrashCan}
              iconDescription="Clear output"
              onClick={clearDrawer}
            />
          )}
          <Button
            kind="ghost"
            size="sm"
            hasIconOnly
            renderIcon={drawerOpen ? ChevronDown : ChevronUp}
            iconDescription={drawerOpen ? 'Collapse drawer' : 'Expand drawer'}
            onClick={() => setDrawerOpen(!drawerOpen)}
          />
        </div>
      </div>

      {drawerOpen && (
        <div className="rmm-drawer-body">
          <pre className="rmm-drawer-pre rmm-mono">
            {drawerOutput || (drawerStreaming ? 'Waiting for endpoint output…' : 'No job selected.')}
          </pre>
        </div>
      )}
    </div>
  );
}
