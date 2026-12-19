import { CarbonShell } from './components/CarbonShell';
import { ConsoleProvider, useConsole } from './context/ConsoleContext';
import { I18nProvider } from './i18n';
import { AdmxTemplatesView } from './views/AdmxTemplatesView';
import { AuthGovernanceView } from './views/AuthGovernanceView';
import { DocsView } from './views/DocsView';
import { EndpointSecurityAdView } from './views/EndpointSecurityAdView';
import { EndpointsView } from './views/EndpointsView';
import { InventoryMonitoringView } from './views/InventoryMonitoringView';
import { JitAdView } from './views/JitAdView';
import { JobsView } from './views/JobsView';
import { LiveTroubleshootingView } from './views/LiveTroubleshootingView';
import { OrgsGroupsView } from './views/OrgsGroupsView';
import { RegistryEditorView } from './views/RegistryEditorView';
import { ScriptsView } from './views/ScriptsView';
import { SecurityBaselinesView } from './views/SecurityBaselinesView';
import { SettingsView } from './views/SettingsView';
import { SoftwareDeploymentsView } from './views/SoftwareDeploymentsView';
import { TemplateStudioView } from './views/TemplateStudioView';
import { UserManagementView } from './views/UserManagementView';
import { WindowsUpdatesView } from './views/WindowsUpdatesView';

function ConsoleRouter() {
  const { activeView } = useConsole();

  return (
    <CarbonShell>
      {activeView === 'endpoints' && <EndpointsView />}
      {activeView === 'orgs' && <OrgsGroupsView />}
      {activeView === 'scripts' && <ScriptsView />}
      {activeView === 'apps' && <SoftwareDeploymentsView />}
      {activeView === 'studio' && <TemplateStudioView />}
      {activeView === 'admx' && <AdmxTemplatesView />}
      {activeView === 'registry' && <RegistryEditorView />}
      {activeView === 'baselines' && <SecurityBaselinesView />}
      {activeView === 'updates' && <WindowsUpdatesView />}
      {activeView === 'jitad' && <JitAdView />}
      {activeView === 'secad' && <EndpointSecurityAdView />}
      {activeView === 'live' && <LiveTroubleshootingView />}
      {activeView === 'monitor' && <InventoryMonitoringView />}
      {activeView === 'jobs' && <JobsView />}
      {activeView === 'users' && <UserManagementView />}
      {activeView === 'auth' && <AuthGovernanceView />}
      {activeView === 'settings' && <SettingsView />}
      {activeView === 'docs' && <DocsView />}
    </CarbonShell>
  );
}

export function App() {
  return (
    <I18nProvider>
      <ConsoleProvider>
        <ConsoleRouter />
      </ConsoleProvider>
    </I18nProvider>
  );
}
