import {
  Button,
  InlineNotification,
  Stack,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableHeader,
  TableRow,
  Tag,
  TextInput,
  Tile,
} from '@carbon/react';
import { Copy, Download, Light, Moon } from '@carbon/icons-react';
import { formatBytes } from '../api/client';
import { useConsole } from '../context/ConsoleContext';

export function SettingsView() {
  const {
    mode,
    setMode,
    orgs,
    tokens,
    authStatus,
    builtinAgentMeta,
    setActiveView,
    notify,
  } = useConsole();

  const activeToken = tokens.find((t) => !t.revoked) || tokens[0];
  const releases = builtinAgentMeta?.releases ?? [];

  return (
    <div>
      <div className="rmm-page-header">
        <div>
          <h1 className="rmm-page-title">Console &amp; Server Settings</h1>
          <p className="rmm-page-subtitle">
            IBM Carbon v11 appearance, authentication summary, PKI enrollment, and embedded agent binaries
          </p>
        </div>
      </div>

      <div className="rmm-grid-2" style={{ marginBottom: '1rem' }}>
        <Tile>
          <Stack gap={4}>
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
              <h2 className="rmm-section-title" style={{ margin: 0 }}>
                Console Appearance
              </h2>
              <Tag size="sm" type="blue">
                IBM Carbon v11
              </Tag>
            </div>

            <div className="rmm-row">
              <Button
                kind={mode === 'light' ? 'primary' : 'secondary'}
                renderIcon={Light}
                onClick={() => setMode('light')}
              >
                Gray 10 (Light)
              </Button>
              <Button
                kind={mode === 'dark' ? 'primary' : 'secondary'}
                renderIcon={Moon}
                onClick={() => setMode('dark')}
              >
                Gray 100 (Dark)
              </Button>
            </div>

            <InlineNotification
              kind="info"
              lowContrast
              hideCloseButton
              title="IBM Carbon Design System (@carbon/react)"
              subtitle="Powered by official Carbon v11 components, self-hosted IBM Plex fonts, and @xterm/xterm ConPTY."
            />
          </Stack>
        </Tile>

        <Tile>
          <Stack gap={4}>
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
              <h2 className="rmm-section-title" style={{ margin: 0 }}>
                Authentication &amp; Governance
              </h2>
              <Button kind="ghost" size="sm" onClick={() => setActiveView('auth')}>
                Open OIDC &amp; Auth
              </Button>
            </div>

            <div>
              <Tag size="sm" type={authStatus?.enforce_auth ? 'green' : 'warm-gray'}>
                {authStatus?.enforce_auth ? 'Strict RBAC Enforced' : 'Open Mode'}
              </Tag>{' '}
              <Tag size="sm" type="blue">
                {authStatus?.enabled_providers?.length ?? 0} OIDC Provider(s)
              </Tag>
            </div>

            <div style={{ fontSize: '0.875rem', color: 'var(--cds-text-secondary)' }}>
              {authStatus?.authenticated && authStatus.user
                ? `Signed in as ${authStatus.user.email} (${authStatus.user.role})`
                : 'Not currently signed in.'}
            </div>
          </Stack>
        </Tile>
      </div>

      <div className="rmm-grid-2">
        <Tile>
          <Stack gap={4}>
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
              <h2 className="rmm-section-title" style={{ margin: 0 }}>
                Server PKI &amp; Enrollment
              </h2>
              <Button kind="ghost" size="sm" onClick={() => setActiveView('orgs')}>
                Manage Tokens
              </Button>
            </div>

            <div className="rmm-row" style={{ alignItems: 'flex-end' }}>
              <div style={{ flex: 1 }}>
                <TextInput
                  id="settings-default-token"
                  labelText="Default Active Enrollment Token"
                  readOnly
                  value={activeToken?.token || 'No active enrollment token'}
                  className="rmm-mono"
                />
              </div>
              <Button
                kind="secondary"
                size="md"
                renderIcon={Copy}
                disabled={!activeToken}
                onClick={() => {
                  if (activeToken) {
                    void navigator.clipboard.writeText(activeToken.token);
                    notify('success', 'Enrollment token copied');
                  }
                }}
              >
                Copy
              </Button>
            </div>

            <div className="rmm-row">
              <Button
                as="a"
                href="/api/v1/ca.pem"
                download="rmm-ca.pem"
                kind="tertiary"
                size="sm"
                renderIcon={Download}
              >
                Download Root CA (ca.pem)
              </Button>
              <span style={{ fontSize: '0.75rem', color: 'var(--cds-text-secondary)' }}>
                {orgs.length} organization(s) · {tokens.filter((t) => !t.revoked).length} active token(s)
              </span>
            </div>
          </Stack>
        </Tile>

        <TableContainer
          title={`Built-in Server Agent Binaries${builtinAgentMeta?.server_version ? ` (v${builtinAgentMeta.server_version})` : ''}`}
        >
          <Table size="sm">
            <TableHead>
              <TableRow>
                <TableHeader>Platform</TableHeader>
                <TableHeader>SHA-256 / Size</TableHeader>
                <TableHeader>Download</TableHeader>
              </TableRow>
            </TableHead>
            <TableBody>
              {releases.length === 0 ? (
                <TableRow>
                  <TableCell colSpan={3}>No bundled agent binaries detected.</TableCell>
                </TableRow>
              ) : (
                releases.map((b) => (
                  <TableRow key={`${b.os}-${b.arch}`}>
                    <TableCell>
                      <strong>
                        {b.os}/{b.arch}
                      </strong>{' '}
                      <Tag size="sm" type="blue">
                        v{b.version}
                      </Tag>
                    </TableCell>
                    <TableCell className="rmm-mono">
                      {b.sha256.slice(0, 14)}… · {formatBytes(b.size_bytes)}
                    </TableCell>
                    <TableCell>
                      <Button
                        as="a"
                        href={b.download_url || `/api/v1/agent-binary/${b.os}/${b.arch}`}
                        download={b.filename}
                        kind="ghost"
                        size="sm"
                        renderIcon={Download}
                      >
                        Download
                      </Button>
                    </TableCell>
                  </TableRow>
                ))
              )}
            </TableBody>
          </Table>
        </TableContainer>
      </div>
    </div>
  );
}
