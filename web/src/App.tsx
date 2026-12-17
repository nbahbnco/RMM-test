import { CarbonShell } from './components/CarbonShell';
import { ConsoleProvider, useConsole } from './context/ConsoleContext';
import { EndpointsView } from './views/EndpointsView';
import { JobsView } from './views/JobsView';
import { LegacyBridgeView } from './views/LegacyBridgeView';
import { LiveTroubleshootingView } from './views/LiveTroubleshootingView';
import { OrgsGroupsView } from './views/OrgsGroupsView';
import { ScriptsView } from './views/ScriptsView';
import { SettingsView } from './views/SettingsView';
import type { ViewId } from './api/types';

const NATIVE_VIEWS = new Set<ViewId>([
  'endpoints',
  'orgs',
  'scripts',
  'live',
  'jobs',
  'settings',
]);

function ConsoleRouter() {
  const { activeView } = useConsole();
  const isNative = NATIVE_VIEWS.has(activeView);

  return (
    <CarbonShell flushContent={!isNative}>
      {activeView === 'endpoints' && <EndpointsView />}
      {activeView === 'orgs' && <OrgsGroupsView />}
      {activeView === 'scripts' && <ScriptsView />}
      {activeView === 'live' && <LiveTroubleshootingView />}
      {activeView === 'jobs' && <JobsView />}
      {activeView === 'settings' && <SettingsView />}
      {!isNative && <LegacyBridgeView view={activeView} />}
    </CarbonShell>
  );
}

export function App() {
  return (
    <ConsoleProvider>
      <ConsoleRouter />
    </ConsoleProvider>
  );
}
