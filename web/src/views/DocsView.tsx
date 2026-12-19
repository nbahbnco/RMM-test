import { useEffect, useMemo, useRef, useState } from 'react';
import {
  Accordion,
  AccordionItem,
  Button,
  InlineNotification,
  Search,
  Stack,
  Tab,
  TabList,
  TabPanel,
  TabPanels,
  Tabs,
  Tag,
  Tile,
} from '@carbon/react';
import { Launch } from '@carbon/icons-react';
import type { ViewId } from '../api/types';
import { useConsole } from '../context/ConsoleContext';
import { useI18n } from '../i18n';

interface ManualProcedure {
  title: string;
  steps: string[];
}

interface ManualPageEntry {
  id: Exclude<ViewId, 'docs'>;
  group: 'fleet' | 'automation' | 'security' | 'support' | 'config';
  title: string;
  purpose: string;
  procedures: ManualProcedure[];
  tips: string[];
}

const GROUP_META: { key: 'all' | ManualPageEntry['group']; label: string }[] = [
  { key: 'all', label: 'All Pages (16)' },
  { key: 'fleet', label: 'Fleet & Tenancy' },
  { key: 'automation', label: 'Automation & Policies' },
  { key: 'security', label: 'Security & Compliance' },
  { key: 'support', label: 'Remote Support & Observability' },
  { key: 'config', label: 'Configuration' },
];

const MANUAL_ENTRIES: ManualPageEntry[] = [
  {
    id: 'endpoints',
    group: 'fleet',
    title: 'Endpoints & Fleet',
    purpose:
      'Your central list of enrolled computers. Use it to see which machines are online, organize them by customer or group, and select devices for bulk actions.',
    procedures: [
      {
        title: 'Find specific computers',
        steps: [
          'Use the Organization dropdown to focus on one customer, or leave it on All Organizations.',
          'Use the Status dropdown to filter between Online and Offline devices.',
          'Type in the search box to match a hostname, operating system version, signed-in user, or device ID.',
        ],
      },
      {
        title: 'Move a computer or change its groups',
        steps: [
          'Click the Edit (pencil) button on the computer row.',
          'Choose the target Organization.',
          'Check or uncheck the Global Computer Groups (e.g., Laptops, Servers) and Organization Groups (e.g., Finance).',
          'Click Save. Policies, updates, and targeting rules immediately reflect the new assignment.',
        ],
      },
      {
        title: 'Run an action on multiple computers at once',
        steps: [
          'Tick the checkboxes next to the computers you want to target (or tick the header box to select all visible rows).',
          'Use the batch action bar at the top of the table to jump straight to Remote Scripting, Software & Deployments, Windows Updates, or Inventory & Monitoring with those computers pre-selected.',
          'To clear the selection, click Clear in the top header bar.',
        ],
      },
      {
        title: 'Open live support for one computer',
        steps: [
          'Click the Terminal icon on the right side of an online computer row to jump straight into Live Troubleshooting pre-connected to that machine.',
        ],
      },
    ],
    tips: [
      'A computer shows Online as soon as it checks in. If a machine appears Offline after a restart, wait up to a minute or click the Refresh button in the top bar.',
      'If your account is restricted to specific organizations, only computers in those organizations appear in this list.',
    ],
  },
  {
    id: 'orgs',
    group: 'fleet',
    title: 'Organizations & Groups',
    purpose:
      'Set up customers (Organizations), organize devices into reusable groups, and create Enrollment Tokens used when installing the agent on new computers.',
    procedures: [
      {
        title: 'Create a customer organization',
        steps: [
          'Open the Organizations tab.',
          'Click New Organization, enter the customer name (and optional description), and save.',
          'Note: You cannot delete an organization while computers are still enrolled in it—move or remove those devices first.',
        ],
      },
      {
        title: 'Create Global Computer Groups',
        steps: [
          'Open the Global Computer Groups tab to define device types shared across all customers (such as Workstations, Laptops, Servers, or Kiosks).',
          'Click New Group, pick a name and color badge, and save.',
        ],
      },
      {
        title: 'Create Organization Groups',
        steps: [
          'Open the Organization Groups tab to create department or site groups belonging to a single customer (for example, Branch-North or Accounting).',
          'Select the Organization, enter the group name, and save.',
        ],
      },
      {
        title: 'Create and use an Enrollment Token',
        steps: [
          'Open the Enrollment Tokens tab.',
          'Click New Token, pick the Organization, and optionally choose default Global or Organization Groups so newly installed computers are classified automatically.',
          'Copy the generated token and provide it when installing the Windows MSI or running the agent installer.',
          'To stop a token from enrolling new machines, click Revoke next to it.',
        ],
      },
    ],
    tips: [
      'The Copy icon in the top header bar always copies the first active (non-revoked) enrollment token so you do not have to switch tabs during onboarding.',
    ],
  },
  {
    id: 'scripts',
    group: 'automation',
    title: 'Remote Scripting',
    purpose:
      'Run PowerShell, Command Prompt, or Bash scripts on one or many computers, save reusable scripts in a library, and watch output stream in real time.',
    procedures: [
      {
        title: 'Run an ad-hoc script right now',
        steps: [
          'Choose the target computers (pre-filled if you selected rows in Endpoints & Fleet) or target by Organization/Group.',
          'Pick the shell (PowerShell 5.1, PowerShell 7, CMD, or Bash).',
          'Choose who the script runs as: SYSTEM (full administrator background context) or Active User (the desktop user currently logged in).',
          'Enter or paste your script code and optionally add any secret environment variables needed only for this run.',
          'Click Run Script. The Live Job Output drawer opens at the bottom and displays results line by line.',
        ],
      },
      {
        title: 'Save and reuse a script',
        steps: [
          'Click Save to Library after writing a script, give it a clear name, and save.',
          'Next time, pick it from the Saved Scripts list to load its code into the editor before running.',
        ],
      },
      {
        title: 'Handle Four-Eyes approval (when enabled)',
        steps: [
          'If your environment requires two-person approval for scripts, clicking Run places the job in Pending Approval instead of running immediately.',
          'A second authorized operator must open OIDC & Authentication → Script Approvals and click Approve before the script executes.',
        ],
      },
    ],
    tips: [
      'If a targeted computer is currently offline, the script is queued and executes automatically the next time the computer connects.',
      'Secret environment variables are stripped from job history after dispatch so passwords or tokens are never left in plain sight.',
      'Set a sensible timeout—if a script hangs on Windows, the entire process tree it launched is cleaned up automatically.',
    ],
  },
  {
    id: 'apps',
    group: 'automation',
    title: 'Software & Deployments',
    purpose:
      'Install, pin, monitor, and upgrade applications across your fleet from either your own uploaded installers or the built-in software catalog.',
    procedures: [
      {
        title: 'Deploy an app from the Built-in Catalog',
        steps: [
          'Open the Built-in Catalog tab.',
          'Browse or search for an application and click Add / Import to copy it into your Packages list.',
          'Switch to the Packages tab, select target computers or groups, and click Deploy.',
        ],
      },
      {
        title: 'Upload your own installer package',
        steps: [
          'Open the Packages tab and click New Package (or Upload).',
          'Select your .msi, .exe, or .zip installer file and provide the silent install flags and detection rule.',
          'Once uploaded, assign it to organizations, groups, or individual devices.',
        ],
      },
      {
        title: 'Pin a version or roll out an upgrade',
        steps: [
          'In the Packages tab, switch a package between Latest and Pinned mode if you need to hold a specific version.',
          'When a newer upstream version is detected, click Upgrade to roll the new version out to all assigned machines.',
        ],
      },
      {
        title: 'Track and retry deployments',
        steps: [
          'Open the Deployments tab to monitor progress (Pending, Downloading, Installing, Installed, Failed).',
          'Failed deployments automatically retry up to 3 times. After fixing the root cause, click Retry to run an entry again or Delete to remove the assignment.',
        ],
      },
    ],
    tips: [
      'Installers are delivered directly from artifact storage, so rolling out a large package to many computers does not slow down the console.',
      'New computers joining a group with assigned packages receive those apps automatically on check-in.',
    ],
  },
  {
    id: 'studio',
    group: 'automation',
    title: 'YAML Template Studio',
    purpose:
      'Create and test reusable YAML recipes for installing applications, including inheriting common defaults from built-in base templates.',
    procedures: [
      {
        title: 'Inspect an existing template',
        steps: [
          'Filter by template type or search in the left-hand list.',
          'Click any template to view its YAML definition. Built-in templates are read-only reference examples.',
        ],
      },
      {
        title: 'Create and validate a custom template',
        steps: [
          'Click New Template to start from a working MSI example.',
          'Change the slug, name, version, download URL, and silent arguments (or use extends to inherit from another template).',
          'Click Preview / Validate to verify the YAML syntax and see the resolved installer settings before saving.',
          'Click Save once validation succeeds. Your template becomes available for package creation.',
        ],
      },
      {
        title: 'Edit or delete a custom template',
        steps: [
          'Select your custom template from the list, edit the YAML, validate, and click Save.',
          'Click Delete if you no longer need a custom template.',
        ],
      },
    ],
    tips: [
      'Always click Preview / Validate before saving so inheritance overrides and missing fields are caught immediately.',
    ],
  },
  {
    id: 'admx',
    group: 'automation',
    title: 'ADMX Templates',
    purpose:
      'Configure Windows and browser Group Policy settings (Chrome, Edge, Firefox, Brave, or your own vendor .admx/.adml files) and enforce them on endpoints without Active Directory.',
    procedures: [
      {
        title: 'Configure policies using a built-in bundle',
        steps: [
          'Open the ADMX Policy Builder tab.',
          'Choose a template bundle (such as Google Chrome or Microsoft Edge).',
          'Search or browse categories, enable/disable individual policies, and fill in their option fields.',
          'Use Preview to inspect the exact registry changes that will be applied (or export a .reg file).',
        ],
      },
      {
        title: 'Import a custom vendor ADMX/ADML template',
        steps: [
          'Click Upload Custom ADMX in the Policy Builder.',
          'Provide both the .admx definition file and its matching .adml language file, then save.',
          'Select the newly uploaded template from the dropdown to configure its settings.',
        ],
      },
      {
        title: 'Save and deploy a policy profile',
        steps: [
          'Save your configured selections as a named profile so it appears in Saved Policies.',
          'From Saved Policies, click Deploy and choose target endpoints, organizations, or groups.',
          'Check the Deployments tab to verify each computer applied and read back the expected values.',
        ],
      },
    ],
    tips: [
      'User-scoped policies automatically target the currently signed-in Windows user profile—even though the agent runs in the background.',
    ],
  },
  {
    id: 'registry',
    group: 'automation',
    title: 'Registry Editor',
    purpose:
      'Push specific Windows Registry additions, updates, or deletions to endpoints in repeatable, auditable batches without needing ADMX files.',
    procedures: [
      {
        title: 'Build a registry operation batch',
        steps: [
          'Open the Operation Builder tab.',
          'Add an operation: choose the hive (HKLM, HKCU, HKCR, HKU), key path, value name, data type (String, DWORD, QWORD, Multi-String, Binary), and action (Set or Delete).',
          'Enable the 32-bit WOW64 option only when targeting legacy 32-bit application keys.',
          'Repeat to add as many entries as needed, then preview or export as a .reg file to double-check.',
        ],
      },
      {
        title: 'Save and enforce on endpoints',
        steps: [
          'Give the batch a descriptive name and save it to Saved Policies.',
          'Deploy it to selected endpoints, organizations, or groups.',
          'Open the Deployments tab to confirm every machine applied the changes cleanly.',
        ],
      },
    ],
    tips: [
      'Double-check registry paths before deploying Delete operations—always review the .reg preview first.',
    ],
  },
  {
    id: 'baselines',
    group: 'security',
    title: 'Security Baselines',
    purpose:
      'Harden Windows computers quickly using the built-in Microsoft Windows Security Baseline (61 settings across 10 domains) and one-click presets.',
    procedures: [
      {
        title: 'Choose and customize a hardening preset',
        steps: [
          'Open the Baseline Configurator tab.',
          'Pick a starting preset (or keep the recommended defaults) and review each domain section.',
          'Toggle individual settings on/off if a specific customer app requires an exception.',
        ],
      },
      {
        title: 'Preview before applying',
        steps: [
          'Click Compile / Preview to generate the exact .reg output for your baseline.',
          'Confirm every setting matches your intended change before pushing to production.',
        ],
      },
      {
        title: 'Save and roll out to computers',
        steps: [
          'Save the baseline so it appears under Saved Baselines.',
          'Deploy to a pilot group first, confirm results in the Deployments tab, and then roll out to the rest of the organization.',
        ],
      },
    ],
    tips: [
      'Always test a strict baseline on one pilot machine first—hardening rules such as legacy protocol disables can affect older line-of-business software.',
    ],
  },
  {
    id: 'updates',
    group: 'security',
    title: 'Windows Updates',
    purpose:
      'Monitor missing Windows patches across your fleet, inspect per-computer pending updates, and schedule KB installations with controlled reboot behavior.',
    procedures: [
      {
        title: 'Check patch compliance across computers',
        steps: [
          'Open the Endpoint Compliance tab to see pending total, security, and critical update counts alongside reboot-pending indicators.',
          'Click Scan Now to request a fresh update check from selected computers.',
          'Click any computer row to open its detail window with the Pending Updates and Recent History tabs.',
        ],
      },
      {
        title: 'Install updates and manage reboots',
        steps: [
          'Choose the target computers or updates to install (by specific KB number, Update ID, or category).',
          'Decide whether to enable Automatic Reboot when an update requires a restart.',
          'Launch the rollout and monitor progress under Rollout Deployments.',
        ],
      },
    ],
    tips: [
      'Leave Automatic Reboot unchecked for servers or user-facing laptops during business hours; you can trigger a restart later during a maintenance window.',
    ],
  },
  {
    id: 'jitad',
    group: 'security',
    title: 'Active Directory & JIT',
    purpose:
      'Grant temporary, automatically expiring Active Directory accounts for server or domain administration—eliminating permanent shared admin passwords.',
    procedures: [
      {
        title: 'Connect an organization to Active Directory (one-time setup)',
        steps: [
          'Open the Tenant AD Connector Config tab and pick the Organization.',
          'Select an enrolled domain controller or domain-joined server agent as the connector.',
          'Click Discover to detect the forest, domain, organizational units (OUs), and groups automatically.',
          'Choose the default OU where temporary accounts should be created and save.',
        ],
      },
      {
        title: 'Create a temporary JIT admin account',
        steps: [
          'Open the JIT Sessions tab and click New JIT Session.',
          'Pick a role preset (such as Remote Desktop Users, Server Operators, DNSAdmins, DHCP Administrators, or Domain Admins).',
          'Set the duration (and optionally limit Logon Workstations to specific servers), then submit.',
          'For high-privilege Tier-0 roles, wait for a second operator to approve the request in Script Approvals.',
        ],
      },
      {
        title: 'Reveal and burn the one-time password',
        steps: [
          'Once the session is active, click Reveal Password to view the generated credentials.',
          'Use the credentials to complete your administrative task.',
          'When finished early, click Burn Password (or Revoke Session) to remove access immediately. Otherwise, the account expires automatically when the timer ends.',
        ],
      },
    ],
    tips: [
      'Credentials can only be revealed once and every reveal is recorded in the Audit Log.',
      'No inbound firewall ports or stored domain administrator passwords are required—everything runs through the enrolled connector agent.',
    ],
  },
  {
    id: 'secad',
    group: 'security',
    title: 'Endpoint Security & AD',
    purpose:
      'Manage standalone local Windows accounts and Local LAPS passwords, track BitLocker disk encryption and AD recovery key escrow, and administer Active Directory users and GPO backups.',
    procedures: [
      {
        title: 'Manage local accounts and rotate Local LAPS passwords',
        steps: [
          'Open the Local Users & LAPS tab and click Scan on a computer to list its local users and group memberships.',
          'Click Manage to create, enable, disable, reset passwords, or update group membership for local accounts.',
          'Configure your per-organization LAPS policy (target admin account, length, rotation schedule).',
          'Click Rotate to generate a new random password immediately, or Reveal to view the current password (audited one-time view).',
        ],
      },
      {
        title: 'Audit BitLocker encryption and retrieve recovery keys',
        steps: [
          'Open the BitLocker & Escrow tab. Encrypted computers display a compact encryption badge directly beside the hostname.',
          'Trigger a scan, enable BitLocker, or rotate keys on selected devices as needed.',
          'Click Sync AD Escrow to pull recovery keys stored in Active Directory.',
          'Use Reveal Recovery Key only when unlocking a device—every reveal is audit-logged.',
        ],
      },
      {
        title: 'Browse Active Directory users and GPO backups',
        steps: [
          'Open the Active Directory Directory tab and click Sync to refresh users, groups, OUs, and computers.',
          'Review privileged group membership baselines and perform account actions (enable, disable, unlock, reset) directly from the user list.',
          'Download stored GPO backups whenever you need an offline copy or recovery point.',
        ],
      },
    ],
    tips: [
      'Encrypted disks are highlighted with the disk encryption badge next to the computer name so you can verify coverage at a glance.',
    ],
  },
  {
    id: 'live',
    group: 'support',
    title: 'Live Troubleshooting',
    purpose:
      'Fix issues on an online computer in real time—without interrupting the signed-in user—using an interactive terminal, task manager, services control, file browser, and RustDesk remote desktop.',
    procedures: [
      {
        title: 'Open an interactive terminal',
        steps: [
          'Select an online computer from the picker at the top (or jump here from Endpoints & Fleet).',
          'Stay on the Interactive Terminal tab, pick your shell (PowerShell 5.1, CMD, PowerShell 7, or Bash), and click Connect.',
          'Type commands directly inside the terminal as if you were sitting at the console.',
        ],
      },
      {
        title: 'Inspect processes or restart a stuck service',
        steps: [
          'Open Task Manager to see running processes, sort by memory or CPU, and click Kill to stop a frozen process.',
          'Open Services to search Windows services and click Start, Stop, or Restart (the RMMAgent service itself is protected from accidental shutdown).',
        ],
      },
      {
        title: 'Transfer or inspect files remotely',
        steps: [
          'Open the File Browser tab, pick a drive letter, and browse folders.',
          'Click a small text/log file to preview it, click Download to save it locally, use Upload (up to 8 MB) to send a file, or create/delete folders.',
        ],
      },
      {
        title: 'Start a remote desktop session with RustDesk',
        steps: [
          'In the RustDesk panel, click Generate One-Time Session to create a temporary password.',
          'Click Launch RustDesk to connect directly using the relay server key.',
          'When you disconnect, the temporary password is automatically scrubbed (or you can click Scrub immediately).',
        ],
      },
    ],
    tips: [
      'Always prefer Backstage Task Manager, Services, or Terminal for quick fixes so you do not interrupt the end user’s screen.',
      'Only online computers can be used with Live Troubleshooting.',
    ],
  },
  {
    id: 'monitor',
    group: 'support',
    title: 'Inventory & Monitoring',
    purpose:
      'Inspect live CPU/RAM/disk health, full hardware and software assets (including 24-hour cached deep physical hardware), exception-based security posture, alerts, and automated remediation rules.',
    procedures: [
      {
        title: 'Inspect a computer’s full inventory',
        steps: [
          'Open the Asset Inventory tab. Encrypted machines show a compact encryption badge right beside the hostname.',
          'Click any computer row to open its 5-tab detail window:',
          '• Hardware & Security: Core model, serial, CPU, OS, domain, local administrators, and deviation-only security warnings (healthy defaults such as TPM, UAC, Defender, Realtime AV, and Secure Boot are hidden to keep focus on real issues).',
          '• Deep Hardware: Motherboard, BIOS date, asset tag, RAM sticks and empty slots, physical disks & SMART health, network adapters (gateway/DNS/DHCP/link speed), GPUs, monitors, battery health %, printers, USB devices (VID/PID), and local Hyper-V VMs.',
          '• Disks: Volume capacities and BitLocker state.',
          '• Software: Searchable list of installed programs.',
          '• Events: Recent critical and error Windows Event Log entries.',
        ],
      },
      {
        title: 'Force a fresh hardware scan',
        steps: [
          'Click Scan Now to collect up-to-date hardware, software, security, and deep physical asset data immediately.',
          'Note: Routine background scans reuse cached deep hardware data for 24 hours to avoid unnecessary system load; clicking Scan Now always refreshes it immediately.',
        ],
      },
      {
        title: 'Manage alerts and auto-remediation rules',
        steps: [
          'Open the Alerts tab to review triggered warnings/critical issues and click Acknowledge or Resolve.',
          'Open the Monitor Rules tab to create or edit rules scoped to an organization or group, set a cooldown timer, and optionally choose an automatic fix (restart a service, run a saved script, or deploy a package).',
        ],
      },
    ],
    tips: [
      'A blank Security Posture warning section is good news—it means the computer meets all healthy baseline defaults.',
      'Placeholder OEM serial numbers (like "Default string" or "To be filled by O.E.M.") are automatically filtered out so asset reports stay clean.',
    ],
  },
  {
    id: 'jobs',
    group: 'support',
    title: 'Jobs & Activity',
    purpose:
      'Review a complete history of every task sent to your computers—scripts, software installs, updates, policies, scans, and security actions.',
    procedures: [
      {
        title: 'Find a specific task',
        steps: [
          'Type in the search box to filter by computer name, task type, summary, status (Queued, Running, Succeeded, Failed), or job ID.',
          'Click column headers to sort by time, computer, or status.',
        ],
      },
      {
        title: 'Read the full output log',
        steps: [
          'Click any row to open its full output inside the bottom Live Job Output drawer.',
          'For completed jobs, the saved log replays immediately. For running jobs, output streams live until completion.',
        ],
      },
    ],
    tips: [
      'Use this page whenever a deployment or policy shows Failed—the output drawer usually shows the exact exit code and error line.',
    ],
  },
  {
    id: 'auth',
    group: 'config',
    title: 'OIDC & Authentication',
    purpose:
      'Control who can sign into the console, connect your company Single Sign-On (SSO), enforce two-person approvals for sensitive actions, and inspect the audit trail.',
    procedures: [
      {
        title: 'Connect an OIDC / SSO provider',
        steps: [
          'Open the Settings & OIDC tab and click Add Provider.',
          'Enter the Issuer URL, Client ID, Client Secret, and group-to-role mapping.',
          'Click Test Discovery to confirm the console can reach your identity provider.',
          'Enable Strict RBAC when you are ready to require login for every operator. Configured SSO providers can also be used for RustDesk sign-in.',
        ],
      },
      {
        title: 'Manage operator accounts and organization access',
        steps: [
          'Open the Users tab to add local accounts (including break-glass admin) or review SSO users.',
          'Assign a role: Admin (full access), Operator (day-to-day actions), or Viewer (read-only).',
          'Optionally restrict a user to specific Allowed Organizations so they only see those customers.',
        ],
      },
      {
        title: 'Approve or reject sensitive requests',
        steps: [
          'Open the Script Approvals tab to see pending high-risk script runs and Tier-0 JIT AD requests.',
          'Review the target computers, command, and requester, then click Approve or Reject with an optional comment.',
        ],
      },
      {
        title: 'Review the Audit Log',
        steps: [
          'Open the Audit Logs tab to search sign-ins, approvals, password/recovery-key reveals, policy changes, and administrative actions.',
        ],
      },
    ],
    tips: [
      'Always keep at least one local break-glass Admin account so you can sign in even if your external SSO provider is unreachable.',
    ],
  },
  {
    id: 'settings',
    group: 'config',
    title: 'Console & Server Settings',
    purpose:
      'Personalize your display theme and language, copy enrollment details, download agent installers, and configure your local RustDesk client for the self-hosted relay.',
    procedures: [
      {
        title: 'Switch theme or language',
        steps: [
          'Under Appearance, choose Carbon g10 Light or Carbon g100 Dark.',
          'Use the Language dropdown to switch between English and Spanish (saved automatically to your profile when signed in).',
        ],
      },
      {
        title: 'Download installers or the Root CA certificate',
        steps: [
          'Under Enrollment & PKI, copy the active enrollment token or download the Root CA certificate (ca.pem).',
          'Under Built-in Server Agent Binaries, download the Windows WiX MSI installer or standalone Windows/Linux agent binaries and compare their SHA-256 checksums if needed.',
        ],
      },
      {
        title: 'Configure your local RustDesk client',
        steps: [
          'Under Self-Hosted RustDesk Relay, click Configure Local RustDesk Client to apply the relay address and public key automatically.',
          'Or copy the Relay Public Key, --config string, or API Server URL manually if setting up a separate workstation.',
          'Optionally download the bundled RustDesk Windows MSI installer.',
        ],
      },
    ],
    tips: [
      'When installing the Windows agent MSI on a new computer, the bundled RustDesk sidecar is configured automatically to point to your self-hosted relay.',
    ],
  },
];

export function DocsView() {
  const { setActiveView, docTarget, clearDocTarget } = useConsole();
  const { t } = useI18n();
  const [search, setSearch] = useState('');
  const [activeGroupIdx, setActiveGroupIdx] = useState(0);
  const [highlightedId, setHighlightedId] = useState<string | null>(null);
  const cardRefs = useRef<Record<string, HTMLDivElement | null>>({});

  useEffect(() => {
    if (!docTarget) return;
    setActiveGroupIdx(0);
    setSearch('');
    setHighlightedId(docTarget);
    const timer = window.setTimeout(() => {
      const el = cardRefs.current[docTarget];
      if (el) {
        el.scrollIntoView({ behavior: 'smooth', block: 'start' });
      }
      clearDocTarget();
    }, 80);
    return () => window.clearTimeout(timer);
  }, [docTarget, clearDocTarget]);

  const selectedGroup = GROUP_META[activeGroupIdx]?.key ?? 'all';

  const filteredEntries = useMemo(() => {
    const q = search.trim().toLowerCase();
    return MANUAL_ENTRIES.filter((entry) => {
      if (selectedGroup !== 'all' && entry.group !== selectedGroup) {
        return false;
      }
      if (!q) return true;
      const hay = [
        entry.title,
        entry.purpose,
        ...entry.procedures.map((p) => `${p.title} ${p.steps.join(' ')}`),
        ...entry.tips,
      ]
        .join(' ')
        .toLowerCase();
      return hay.includes(q);
    });
  }, [search, selectedGroup]);

  return (
    <div>
      <div className="rmm-page-header">
        <div>
          <h1 className="rmm-page-title">{t('docs.title')}</h1>
          <p className="rmm-page-subtitle">{t('docs.subtitle')}</p>
        </div>
      </div>

      <Stack gap={5}>
        <Tile>
          <h2 className="rmm-section-title" style={{ marginBottom: '0.5rem' }}>
            {t('docs.global_chrome.title')}
          </h2>
          <div style={{ fontSize: '0.875rem', lineHeight: 1.65 }}>
            <ul style={{ margin: 0, paddingLeft: '1.25rem' }}>
              <li>
                <strong>Top Bar Shortcuts:</strong> Copy the active enrollment token, switch between Light (g10) and Dark
                (g100) mode, switch language (English / Español), refresh all live lists, open the bottom{' '}
                <strong>Live Job Output</strong> drawer, and sign in or out.
              </li>
              <li>
                <strong>Direct Page Manuals:</strong> Every console page has a <strong>Manual</strong> button in its
                header that jumps straight to that page&apos;s instructions here.
              </li>
              <li>
                <strong>Sidebar Badges:</strong> Live numbers next to navigation items show online/total computers,
                number of organizations, computers ready for live support, and recent job count.
              </li>
              <li>
                <strong>Getting Help on Safety Gates:</strong> If a sensitive action (high-risk script or Tier-0 admin
                session) does not run immediately, check <strong>OIDC &amp; Authentication → Script Approvals</strong>.
              </li>
            </ul>
          </div>
        </Tile>

        <Search
          id="docs-search"
          size="md"
          labelText="Search user manual"
          placeholder="Search tasks, guides, or how to do something (e.g., BitLocker, install app, terminal)…"
          value={search}
          onChange={(e) => setSearch(e.target.value)}
        />

        <Tabs
          selectedIndex={activeGroupIdx}
          onChange={({ selectedIndex }) => setActiveGroupIdx(selectedIndex)}
        >
          <TabList aria-label="User manual sections" contained>
            {GROUP_META.map((g) => (
              <Tab key={g.key}>{g.label}</Tab>
            ))}
          </TabList>
          <TabPanels>
            {GROUP_META.map((g) => (
              <TabPanel key={g.key} style={{ paddingLeft: 0, paddingRight: 0 }}>
                {filteredEntries.length === 0 ? (
                  <Tile>
                    <div style={{ fontSize: '0.875rem', color: 'var(--cds-text-secondary)' }}>
                      No manual pages match &ldquo;{search}&rdquo;.
                    </div>
                  </Tile>
                ) : (
                  <Stack gap={4}>
                    {filteredEntries.map((entry) => {
                      const isHighlighted = highlightedId === entry.id;
                      return (
                        <div
                          key={entry.id}
                          id={`manual-${entry.id}`}
                          data-manual-section={entry.id}
                          ref={(el) => {
                            cardRefs.current[entry.id] = el;
                          }}
                          style={{
                            scrollMarginTop: '4rem',
                            borderRadius: '2px',
                            outline: isHighlighted ? '2px solid var(--cds-focus)' : 'none',
                          }}
                        >
                          <Tile>
                            <div
                              style={{
                                display: 'flex',
                                justifyContent: 'space-between',
                                alignItems: 'flex-start',
                                gap: '1rem',
                                flexWrap: 'wrap',
                                marginBottom: '0.75rem',
                              }}
                            >
                              <div>
                                <div style={{ display: 'flex', alignItems: 'center', gap: '0.5rem', flexWrap: 'wrap' }}>
                                  <h3 style={{ margin: 0, fontSize: '1.1rem', fontWeight: 600 }}>{entry.title}</h3>
                                  <Tag size="sm" type="cool-gray">
                                    {GROUP_META.find((m) => m.key === entry.group)?.label}
                                  </Tag>
                                  {isHighlighted && (
                                    <Tag size="sm" type="blue">
                                      Selected page
                                    </Tag>
                                  )}
                                </div>
                                <p
                                  style={{
                                    margin: '0.4rem 0 0',
                                    fontSize: '0.9rem',
                                    lineHeight: 1.5,
                                    color: 'var(--cds-text-secondary)',
                                  }}
                                >
                                  {entry.purpose}
                                </p>
                              </div>
                              <Button
                                kind="tertiary"
                                size="sm"
                                renderIcon={Launch}
                                onClick={() => setActiveView(entry.id)}
                              >
                                Open this page
                              </Button>
                            </div>

                            <Accordion align="start">
                              {entry.procedures.map((proc, idx) => (
                                <AccordionItem key={proc.title} title={proc.title} open={isHighlighted || idx === 0}>
                                  <ol
                                    style={{
                                      margin: 0,
                                      paddingLeft: '1.35rem',
                                      fontSize: '0.875rem',
                                      lineHeight: 1.7,
                                    }}
                                  >
                                    {proc.steps.map((step) => (
                                      <li key={step}>{step}</li>
                                    ))}
                                  </ol>
                                </AccordionItem>
                              ))}
                            </Accordion>

                            {entry.tips.length > 0 && (
                              <div style={{ marginTop: '0.75rem' }}>
                                <InlineNotification
                                  kind="info"
                                  lowContrast
                                  hideCloseButton
                                  title="Good to know"
                                  subtitle={entry.tips.join(' ')}
                                />
                              </div>
                            )}
                          </Tile>
                        </div>
                      );
                    })}
                  </Stack>
                )}
              </TabPanel>
            ))}
          </TabPanels>
        </Tabs>
      </Stack>
    </div>
  );
}
