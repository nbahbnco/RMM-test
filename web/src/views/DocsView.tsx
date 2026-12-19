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
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
  Tag,
  Tile,
} from '@carbon/react';
import { Launch } from '@carbon/icons-react';
import type { ViewId } from '../api/types';
import { YamlCodeBlock } from '../components/YamlHighlight';
import { useConsole } from '../context/ConsoleContext';
import { useI18n } from '../i18n';

interface ManualProcedure {
  title: string;
  steps: string[];
}

interface ManualTable {
  title: string;
  headers: string[];
  rows: string[][];
}

interface ManualExample {
  title: string;
  description: string;
  code: string;
}

interface ManualPageEntry {
  id: Exclude<ViewId, 'docs'>;
  group: 'fleet' | 'automation' | 'security' | 'support' | 'config';
  title: string;
  purpose: string;
  prerequisites?: string[];
  procedures: ManualProcedure[];
  tables?: ManualTable[];
  examples?: ManualExample[];
  troubleshooting?: { problem: string; fix: string }[];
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
      'Your central roster of every enrolled computer. Use it to check live availability, see who is signed in, organize devices into customers and groups, trigger quick scans, and select computers to carry into other pages.',
    procedures: [
      {
        title: 'Filter and find specific computers',
        steps: [
          'Use the Organization dropdown in the top-right header to focus on one customer, or leave it on All Organizations.',
          'Use the Status filter to switch between All, Online, and Offline devices.',
          'Use the table search box to match a hostname, organization name, OS version, active logged-in user, or device ID.',
        ],
      },
      {
        title: 'Move a computer or edit its group memberships',
        steps: [
          'Click the Edit (pencil) action on the computer row.',
          'Pick the destination Organization if you are reassigning the device to a different customer.',
          'Check or uncheck Global Computer Groups (shared device classes like Workstations, Laptops, Servers) and Organization Groups (customer-specific departments or sites).',
          'Click Save. Targeting for scripts, software packages, updates, baselines, and monitor rules reflects the new assignment immediately.',
        ],
      },
      {
        title: 'Select computers for bulk actions across pages',
        steps: [
          'Tick the checkbox beside one or more computers (or tick the header checkbox to select all currently visible rows).',
          'From the blue batch toolbar that appears above the table, click Scan Inventory or Scan Updates to run those checks immediately.',
          'Or switch to Remote Scripting, Software & Deployments, Windows Updates, or Inventory & Monitoring—your selection stays pinned in the top header bar and pre-fills target pickers.',
          'Click Clear in the top header bar when you are finished with that selection.',
        ],
      },
      {
        title: 'Jump directly into troubleshooting or inventory',
        steps: [
          'Click the Terminal icon on an online row to open Live Troubleshooting pre-connected to that device.',
          'Use the Inventory icon to jump straight to Inventory & Monitoring for follow-up inspection.',
        ],
      },
    ],
    troubleshooting: [
      {
        problem: 'A newly installed computer does not appear yet.',
        fix: 'Wait 15–30 seconds and click the Refresh button in the top header bar. Confirm the installer used a valid, non-revoked Enrollment Token.',
      },
      {
        problem: 'A computer shows Offline even though it is powered on.',
        fix: 'Check that the RMMAgent Windows service is running and that outbound HTTPS/443 or port 8443 traffic to the RMM server is allowed.',
      },
    ],
    tips: [
      'If your account is scoped to specific Allowed Organizations, computers belonging to other customers are automatically hidden from this list.',
    ],
  },
  {
    id: 'orgs',
    group: 'fleet',
    title: 'Organizations & Groups',
    purpose:
      'Build your customer hierarchy, classify computers into reusable groups for targeting, and mint or revoke the Enrollment Tokens needed to onboard new machines.',
    procedures: [
      {
        title: 'Create, edit, or remove an Organization',
        steps: [
          'Open the Organizations tab.',
          'Click New Organization and enter the Organization Name, optional Contact Email, and Description.',
          'Click Save. To update contact details or descriptions later, click Edit on that row.',
          'To delete an organization, first move or remove every enrolled computer attached to it—the console prevents deleting non-empty organizations so devices are never orphaned.',
        ],
      },
      {
        title: 'Set up Global Computer Groups (shared across customers)',
        steps: [
          'Open the Global Computer Groups tab.',
          'Click New Group, enter a Group Name (for example, Laptops, Domain Controllers, or Kiosks), and add an optional Description.',
          'Assign computers to these groups from Endpoints & Fleet. Use them when pushing the same app, baseline, or update policy to every customer’s machines of that type.',
        ],
      },
      {
        title: 'Set up Organization Groups (specific to one customer)',
        steps: [
          'Open the Organization Groups tab.',
          'Click New Organization Group, pick the Organization, enter a Group Name (for example, Accounting or Branch-Madrid), and save.',
          'Use Organization Groups when a rule or software deployment applies only to one department or site inside a single customer.',
        ],
      },
      {
        title: 'Create, use, and revoke Enrollment Tokens',
        steps: [
          'Open the Enrollment Tokens tab and click New Token.',
          'Give the token a clear Label (for example, "Acme Onboarding 2026") and select the target Organization.',
          'Optionally bind default Global or Organization Groups so every computer installed with that token is automatically placed in those groups.',
          'Copy the token and supply it during agent installation (MSI parameter or installer prompt).',
          'Track the Usage column to see how many computers used that token. Click Revoke whenever a token is leaked, retired, or finished—existing enrolled computers remain connected.',
        ],
      },
    ],
    tips: [
      'The Copy icon in the top header bar always copies the first active (non-revoked) enrollment token for quick onboarding.',
      'Revoking an enrollment token never disconnects machines that are already enrolled; it only blocks future new enrollments.',
    ],
  },
  {
    id: 'scripts',
    group: 'automation',
    title: 'Remote Scripting',
    purpose:
      'Write, save, and run scripts across individual computers, entire organizations, or computer groups—with live output streaming, active-user execution, offline queueing, and optional two-person approval.',
    procedures: [
      {
        title: 'Execute a one-off script',
        steps: [
          'Select Target Scope: Selected Endpoints (uses checkboxes from Endpoints & Fleet, or the first online machine if none selected), Entire Organization, or Global Computer Group.',
          'If targeting an Organization or Global Computer Group, choose it from the dropdown that appears.',
          'Enter a clear Script Name so the run is easy to find later in Jobs & Activity.',
          'Select Shell: PowerShell 5.1 (built into every Windows host), PowerShell 7 (pwsh), Command Prompt (cmd), or Bash.',
          'Select Execution Context: SYSTEM (runs silently as administrator background service) or Active User (runs in the desktop session of the currently signed-in Windows user).',
          'Write or paste your commands into Script Source, and click Run Script.',
          'The Live Job Output drawer opens automatically at the bottom showing real-time stdout/stderr output and exit code.',
        ],
      },
      {
        title: 'Save a script to the library and reuse it later',
        steps: [
          'After testing a script, keep a clear Script Name, Shell, and Execution Context, then click Save Script.',
          'The script appears in the Saved Scripts table on the right side of the page.',
          'Click Load on any saved script row to populate the editor (ready to tweak or re-run immediately).',
        ],
      },
      {
        title: 'Respond when Two-Person Approval (4-Eyes) is turned on',
        steps: [
          'If Require Two-Person Script Approval is enabled under OIDC & Authentication, clicking Run Script submits an approval request instead of executing right away.',
          'A second authorized operator must open OIDC & Authentication → Script Approvals, review the script text and targets, and click Approve.',
          'Once approved, the script dispatches automatically and results appear in Jobs & Activity.',
        ],
      },
    ],
    tables: [
      {
        title: 'Choosing the right Shell & Execution Context',
        headers: ['Option', 'When to use it', 'Notes'],
        rows: [
          ['PowerShell 5.1', 'Default for Windows 10/11 & Server', 'Always preinstalled; use for CIM/WMI, services, and Windows roles.'],
          ['PowerShell 7 (pwsh)', 'Cross-platform or modern PS scripts', 'Requires PowerShell 7 installed (available in Built-in Catalog).'],
          ['CMD', 'Simple batch commands or legacy tools', 'Good for quick ipconfig, netsh, or one-line CLI checks.'],
          ['Bash', 'Linux agents or WSL/Git Bash environments', 'Requires bash on the target endpoint.'],
          ['SYSTEM', 'Repairs, installs, registry, background tasks', 'No desktop UI; full local system privileges.'],
          ['Active User', 'Mapped drives, user profile, per-user apps', 'Requires a user currently logged into the Windows desktop.'],
        ],
      },
    ],
    troubleshooting: [
      {
        problem: 'A script stays Queued instead of starting immediately.',
        fix: 'The target computer is likely offline or waiting for Four-Eyes approval. Check Jobs & Activity and Script Approvals.',
      },
      {
        problem: 'A script times out and stops with no further output.',
        fix: 'Check for interactive prompts (Read-Host, pause, confirmation dialogs). Always pass silent flags (-Confirm:$false, -Force, /y) in unattended scripts.',
      },
    ],
    tips: [
      'Avoid hardcoding passwords or secrets directly in scripts. When a task stalls or times out on Windows, any child processes spawned by the script are cleaned up automatically.',
    ],
  },
  {
    id: 'apps',
    group: 'automation',
    title: 'Software & Deployments',
    purpose:
      'Your complete desired-state software delivery workbench. Manage uploaded installers and catalog apps in Packages, assign and monitor fleet-wide rollouts with automatic retries in Deployments, and pull ready-made recipes from the Built-in Catalog (22 pre-configured Windows apps).',
    prerequisites: [
      'Target computers must be enrolled. Offline machines automatically receive assigned packages the next time they connect.',
      'For WinGet-based packages, the target Windows endpoint needs WinGet available.',
    ],
    procedures: [
      {
        title: '1. Add an app quickly from the Built-in Catalog (recommended)',
        steps: [
          'Click the Built-in Catalog tab (lists 22 ready-to-use Windows blueprints such as 7-Zip, Google Chrome, Firefox ESR, Git, VS Code, VLC, KeePassXC, Notepad++, PowerShell 7, RustDesk, WireGuard, Zabbix Agent 2, Wazuh Agent, and more).',
          'Read the card description, installer type tag (msi, innosetup, nsis, exe, etc.), category, and version.',
          'Click Add to Repo on the card you want. The console resolves the latest upstream version, downloads and stages the installer into repository storage, computes its SHA-256 integrity hash, and creates a package entry.',
          'Switch to the Packages tab—your newly added package is now ready to deploy.',
        ],
      },
      {
        title: '2. Upload your own custom software package',
        steps: [
          'Click Upload Package in the top-right page header.',
          'Enter Package Name and Version (use clean semantic numbers such as 2.4.1 so version comparison works properly).',
          'Choose Installer Type: Windows MSI (.msi), Executable (.exe), Inno Setup (.exe), NSIS (.exe), or WinGet ID.',
          'If you chose WinGet ID, enter the exact package ID (for example, VideoLAN.VLC). Otherwise, click Choose File and attach the installer binary.',
          'Fill in Silent Arguments (space-separated). For MSI packages, /qn /norestart is pre-filled. For Inno Setup, use /VERYSILENT /NORESTART; for NSIS, use /S.',
          'Click Upload to SeaweedFS. Once uploaded, the package appears in the Packages table with its size and SHA-256 hash.',
        ],
      },
      {
        title: '3. Deploy a package to endpoints, an organization, or a group',
        steps: [
          'Open the Packages tab and filter with the search box if needed (matches name, template slug, or installer type).',
          'Click Deploy on the desired package row to open the Deploy modal.',
          'Pick Target Scope: Selected Endpoints (uses checkboxes from Endpoints & Fleet, or falls back to the First Online Endpoint if none are selected), Entire Organization, or Global Computer Group.',
          'If the package came from a parameterized YAML template (for example Zabbix Agent 2), fill in every parameter field shown. Default macros such as {{device.hostname}} are filled automatically per endpoint so each computer registers uniquely.',
          'Leave "Force reinstall even if already detected" unchecked for normal desired-state installs (computers that already have the matching or newer version are skipped cleanly). Check it only when repairing a broken installation or re-running with changed parameters.',
          'Click Assign Deployment. The Live Job Output drawer opens with the first job’s output, and every target device gets a tracked deployment row.',
        ],
      },
      {
        title: '4. Check for upstream updates and upgrade deployed apps',
        steps: [
          'Click Check Upstream Updates in the top-right page header.',
          'Wait for the toast summary showing how many packages were checked and how many have newer versions available.',
          'Packages with a newer release display a purple "Update: vX.Y.Z" tag in the Version column and an Upgrade button in Actions.',
          'Click Upgrade on a package row. The console fetches the new installer version, updates the repository entry, and automatically pushes the upgrade to existing computers already assigned that package.',
        ],
      },
      {
        title: '5. Monitor progress, troubleshoot failures, retry, or remove',
        steps: [
          'Open the Deployments tab.',
          'Use the Status Filter dropdown to focus on All Deployments, Pending, In Progress, Installed, or Failed.',
          'Inspect Target vs. Installed version strings and the Attempts counter (automatic retries run up to 3 attempts, such as when Windows Installer is temporarily busy with exit code 1618).',
          'If a deployment shows Failed, read the red error summary right under the status tag—and click the corresponding run in Jobs & Activity to inspect the full installer output.',
          'Click Retry to immediately re-queue a failed or stuck deployment (forces a fresh install attempt).',
          'Click Remove to cancel and delete a deployment assignment (this removes the desired-state assignment; it does not uninstall the app from the computer).',
        ],
      },
    ],
    tables: [
      {
        title: 'Deployment Status Meanings',
        headers: ['Status', 'Meaning', 'What to do'],
        rows: [
          ['pending', 'Assigned and waiting to start (device may be offline or queued).', 'Wait for check-in; verify online state if it stays pending.'],
          ['in_progress', 'Agent is downloading, verifying SHA-256, or running the installer.', 'Let it finish (default installer timeout is typically 10 minutes).'],
          ['installed', 'Installer succeeded and detection check passed.', 'No action needed. Target and Installed versions match.'],
          ['failed', 'Failed after error or exhausted attempts.', 'Read last error message & Jobs & Activity log, fix root cause, then click Retry.'],
        ],
      },
      {
        title: 'Common Silent Install Flags by Installer Type',
        headers: ['Installer Type', 'Typical Silent Args', 'Tip'],
        rows: [
          ['msi', '/qn /norestart', 'Add MSI public properties like INSTALLDIR="C:\\App" or ALLUSERS=1.'],
          ['inno', '/VERYSILENT /SUPPRESSMSGBOXES /NORESTART /SP-', 'Many Inno installers accept /DIR="C:\\Path" and /TASKS=...'],
          ['nsis', '/S', 'Case-sensitive capital /S! Optional /D=C:\\Path must be last and unquoted.'],
          ['exe', 'Varies by vendor (/silent, /quiet, /S)', 'Always test a vendor EXE manually once to confirm it never pops a UI prompt.'],
          ['winget', 'Handled automatically by WinGet ID', 'Use exact Microsoft WinGet identifier (e.g., Mozilla.Firefox.ESR).'],
        ],
      },
    ],
    troubleshooting: [
      {
        problem: 'MSI failed with exit code 1618.',
        fix: 'Another Windows Installer process was running at the same time (often Windows Updates). It retries automatically—or click Retry after the other install finishes.',
      },
      {
        problem: 'Exit code 3010 appeared—is that a failure?',
        fix: 'No. Exit code 3010 means "Success, reboot required to finish." It is treated as a successful install when listed in success_exit_codes.',
      },
      {
        problem: 'Deployment says installed, or skipped, with the wrong version.',
        fix: 'Check the template’s detection_rule. If you need to re-run the installer anyway (for example after changing custom parameters), deploy again with "Force reinstall even if already detected" checked.',
      },
      {
        problem: 'Custom EXE hung until timeout.',
        fix: 'The EXE probably showed an invisible modal window or EULA prompt waiting for a click. Verify its unattended silent flag and try again.',
      },
      {
        problem: 'Upstream update check shows no update for a custom package.',
        fix: 'Manually uploaded packages without a YAML template do not have an upstream source unless linked to a YAML template with upstream discovery configured or auto-inferred from a GitHub/direct URL.',
      },
    ],
    tips: [
      'Before rolling out an app to an Entire Organization, test it on one pilot computer via Selected Endpoints.',
      'Assigning a package to a Global Computer Group or Organization turns it into desired state: newly enrolled machines in that scope receive it automatically.',
      'Every downloaded installer is verified against its SHA-256 checksum on the endpoint before execution.',
      'Use YAML Template Studio whenever you want repeatable custom packages with parameters, detection rules, automatic upstream update checks, and inheritance.',
    ],
  },
  {
    id: 'studio',
    group: 'automation',
    title: 'YAML Template Studio',
    purpose:
      'Author, validate, test upstream discovery, and instantiate reusable YAML software blueprints. Templates separate base installer mechanics (20 built-in installer profiles) from individual app definitions (22 built-in packages plus your own custom templates), eliminating copy-paste mistakes.',
    procedures: [
      {
        title: '1. Browse and inspect existing templates',
        steps: [
          'Use the search box on the left to filter by display name, slug, or category.',
          'Use the kind dropdown to switch between All Kinds, Packages (deployable apps), and Base Installers (reusable installer families such as msi, innosetup, nsis, wix, msix, winget, zip, electron-builder, tauri, velopack, installshield, and more).',
          'Click any card to load its YAML into the editor and view its Resolved Chain (e.g., zabbix-agent2 → msi), Installer Type, and Silent Args in the preview box below the editor.',
          'Built-in templates show a "Built-in" tag and are read-only—use them as clean examples to copy or extend.',
        ],
      },
      {
        title: '2. Create a custom YAML template from scratch',
        steps: [
          'Click New YAML Template in the top-right header. A working MSI starter template loads in the editor.',
          'Choose a unique lowercase slug (letters, digits, hyphens, underscores only, max 64 chars—for example my-company-agent).',
          'Set extends to inherit defaults from a built-in base installer (for example msi, innosetup, nsis, wix, zip, or winget) or from another template.',
          'Fill in name, version, category, description, download_url, and filename (or winget_id when extending winget).',
          'Optionally add silent_args, success_exit_codes, timeout_seconds, detection_rule, parameters, and upstream (see the reference tables and complete examples below).',
          'Click Validate to run the full server-side inheritance check. Note that the editor also highlights YAML in color, offers context-aware autocomplete (press Ctrl+Space), and runs a real-time syntax verifier with line markers underneath.',
          'Once valid, click Save (automatically disabled if the live verifier finds syntax errors). Your template appears in the left list with a purple "Custom" tag.',
        ],
      },
      {
        title: '3. Test upstream version discovery (Check Upstream)',
        steps: [
          'Select any saved package template (built-in or custom) in the left list.',
          'Click Check Upstream in the editor toolbar.',
          'Review the Upstream Resolution banner showing which provider ran (explicit or auto-inferred), the latest version found, the resolved download URL, and any warning.',
          'If Check Upstream finds the right version and URL, you can rely on Software & Deployments → Check Upstream Updates and one-click Upgrade.',
        ],
      },
      {
        title: '4. Instantiate a template into the Software Repository',
        steps: [
          'Select a saved package template and click Instantiate in the editor toolbar.',
          'The server resolves the package version, stages the binary into repository storage, records its SHA-256 hash, and adds it to Software & Deployments → Packages ready to deploy.',
          'Note: Save your edits first before clicking Instantiate—it instantiates the saved version.',
        ],
      },
      {
        title: '5. Customize or override inherited settings cleanly',
        steps: [
          'When extending a base template (like msi or innosetup), silent_args you list are normally appended to the parent’s flags.',
          'To replace the parent’s silent_args completely instead of appending, add replace_silent_args: true.',
          'To drop an inherited parameter you do not want technicians to see in the Deploy modal, list its key under exclude_parameters (for example exclude_parameters: [INSTALLDIR]).',
        ],
      },
      {
        title: '6. Edit or delete a custom template',
        steps: [
          'Click your custom template card on the left, make edits, click Validate, and click Save.',
          'To remove an unused custom template, click Delete and confirm the prompt. Built-in templates cannot be deleted.',
        ],
      },
    ],
    tables: [
      {
        title: 'Complete YAML Field Reference',
        headers: ['Field', 'Required?', 'Purpose & Values'],
        rows: [
          ['slug', 'Yes', 'Unique lowercase ID (a-z, 0-9, -, _, max 64 chars). Example: acme-vpn-client.'],
          ['kind', 'No', 'package (default, deployable app) or installer (reusable base profile).'],
          ['extends', 'No', 'Parent template slug to inherit flags, exit codes, timeout, and parameters (e.g., msi, innosetup, nsis, winget).'],
          ['name', 'Yes', 'Human-friendly display name shown in Catalog & Deployments.'],
          ['version', 'No', 'Fallback/initial version string (e.g., "7.0.32" or "latest").'],
          ['category', 'No', 'Grouping label shown in Catalog (e.g., Monitoring, Browsers, Security, Utilities).'],
          ['description', 'No', 'Short explanation displayed to operators in the Built-in Catalog card.'],
          ['installer_type', 'Inherited', 'msi | exe | zip | winget (usually inherited from extends).'],
          ['download_url', 'Package*', 'Direct HTTPS URL to download the installer (*not required when using winget_id).'],
          ['filename', 'No', 'Target filename saved on disk and in storage (e.g., app-1.0.msi).'],
          ['winget_id', 'WinGet', 'Exact WinGet package identifier when installer_type is winget.'],
          ['silent_args', 'No', 'List of CLI flags appended to parent flags (e.g., ["/S"] or ["ALLUSERS=1"]).'],
          ['replace_silent_args', 'No', 'true = replace parent silent_args completely instead of appending.'],
          ['success_exit_codes', 'No', 'List of exit codes counted as success. Defaults often include [0, 3010].'],
          ['timeout_seconds', 'No', 'Maximum install runtime before stopping the process tree (e.g., 600).'],
          ['detection_rule', 'Recommended', 'Checks whether the app is already installed before/after running (see table below).'],
          ['parameters', 'No', 'User-editable fields shown in the Deploy modal (key, label, default, required, options, arg_format, omit_if_empty).'],
          ['exclude_parameters', 'No', 'List of parent parameter keys to hide/remove when extending another template.'],
          ['upstream', 'Optional', 'Rules for automatic latest-version discovery & pinned URL building (auto-inferred if omitted!).'],
        ],
      },
      {
        title: 'Detection Rule Types (detection_rule)',
        headers: ['type', 'Required Fields', 'How it checks installation'],
        rows: [
          ['registry_uninstall', 'display_name_contains (optional: exact_version)', 'Searches Windows 64-bit & 32-bit Uninstall registry entries matching the DisplayName substring (most common).'],
          ['msi_product_code', 'product_code (e.g., "{GUID}")', 'Checks for a specific Windows Installer ProductCode GUID.'],
          ['file_exists', 'file_path (e.g., "C:\\\\Program Files\\\\App\\\\app.exe")', 'Checks whether a specific executable or marker file exists on disk.'],
        ],
      },
      {
        title: 'Upstream Version Discovery Providers (upstream.provider)',
        headers: ['provider', 'Key Fields', 'Best for'],
        rows: [
          ['github_release', 'repo ("owner/name"), asset_pattern (glob), optional tag_prefix', 'Apps hosted on GitHub Releases (e.g., *.msi or *-x64.exe).'],
          ['web_regex', 'check_url, version_regex (capture group 1), download_url_template, filename_template', 'Vendor download pages or directory listings (like Zabbix or Apache index pages).'],
          ['json_api', 'check_url, json_path, optional url_json_path, download_url_template', 'Vendors exposing a JSON version endpoint (e.g., releases.0.version).'],
          ['winget', '(uses winget_id)', 'Packages tracked in the Microsoft WinGet catalog.'],
          ['auto_url', 'check_url (or inferred from download_url)', 'Automatic inference when no explicit upstream block is provided.'],
        ],
      },
      {
        title: 'Macros Available in Parameters, URLs & Filenames',
        headers: ['Macro', 'Where to use', 'Replaced with'],
        rows: [
          ['{{device.hostname}}', 'Parameter defaults / args', 'Endpoint computer hostname (unique per device).'],
          ['{{device.id}}', 'Parameter defaults / args', 'Unique enrolled agent ID.'],
          ['{{device.os}} / {{device.arch}}', 'Parameter defaults / args', 'Endpoint OS and CPU architecture (e.g., windows / amd64).'],
          ['{{device.org_id}} / {{device.org_name}}', 'Parameter defaults / args', 'Customer organization ID or name.'],
          ['{{device.groups}} / {{device.org_groups}}', 'Parameter defaults / args', 'Endpoint group memberships.'],
          ['{{value}}', 'Parameter arg_format', 'The value typed by the operator (or resolved default).'],
          ['{{version}}', 'upstream URL/filename templates', 'Discovered version string (e.g., 7.0.32).'],
          ['{{version_major_minor}}', 'upstream URL/filename templates', 'Major.minor portion only (e.g., 7.0).'],
          ['{{version_compact}}', 'upstream URL/filename templates', 'Digits without dots (e.g., 7032).'],
          ['{{version_underscores}}', 'upstream URL/filename templates', 'Dots replaced by underscores (e.g., 7_0_32).'],
        ],
      },
    ],
    examples: [
      {
        title: 'msi — Windows Installer (.msi)',
        description:
          'Silent msiexec.exe install with exit codes [0, 3010] and inherited INSTALLDIR parameter. GitHub URL auto-infers upstream checks.',
        code: `slug: acme-msi-app
extends: msi
name: Acme MSI App
version: "2.4.0"
category: Utilities
description: Standard Windows Installer package executed silently via msiexec.
download_url: https://github.com/acme/acme-msi/releases/download/v2.4.0/acme-2.4.0-x64.msi
filename: acme-2.4.0-x64.msi
silent_args:
  - ALLUSERS=1
detection_rule:
  type: registry_uninstall
  display_name_contains: Acme MSI App`,
      },
      {
        title: 'msi (parameterized) — Zabbix Agent 2 + {{device.hostname}} & web_regex',
        description:
          'Prompts the operator for SERVER in the Deploy modal, defaults HOSTNAME to each computer’s real name, omits empty optional flags, and discovers updates from an HTML directory.',
        code: `slug: custom-zabbix-agent
extends: msi
name: Custom Zabbix Agent 2
version: "7.0.32"
category: Monitoring
description: Zabbix Agent 2 pre-configured for active checks.
download_url: https://cdn.zabbix.com/zabbix/binaries/stable/7.0/7.0.32/zabbix_agent2-7.0.32-windows-amd64-openssl.msi
filename: zabbix_agent2-7.0.32-windows-amd64-openssl.msi

upstream:
  provider: web_regex
  check_url: https://cdn.zabbix.com/zabbix/binaries/stable/7.0/
  version_regex: 'href="(\\d+\\.\\d+\\.\\d+)/"'
  download_url_template: https://cdn.zabbix.com/zabbix/binaries/stable/{{version_major_minor}}/{{version}}/zabbix_agent2-{{version}}-windows-amd64-openssl.msi
  filename_template: zabbix_agent2-{{version}}-windows-amd64-openssl.msi

detection_rule:
  type: registry_uninstall
  display_name_contains: Zabbix Agent 2

parameters:
  - key: SERVER
    label: Zabbix Server / Proxy
    default: ""
    required: true
    arg_format: "SERVER={{value}}"
  - key: HOSTNAME
    label: Endpoint Hostname
    default: "{{device.hostname}}"
    required: true
    arg_format: "HOSTNAME={{value}}"
  - key: TLSPSKIDENTITY
    label: Optional TLS PSK Identity
    default: ""
    omit_if_empty: true
    arg_format: "TLSPSKIDENTITY={{value}}"`,
      },
      {
        title: 'innosetup — Inno Setup (.exe)',
        description:
          'Inherits /VERYSILENT /SUPPRESSMSGBOXES /NORESTART /SP- plus DIR, GROUP, MERGETASKS, and COMPONENTS parameters.',
        code: `slug: custom-inno-app
extends: innosetup
name: Custom Inno Setup App
version: "3.1.2"
category: Productivity
description: Unattended Inno Setup installer with overridden flags.
download_url: https://downloads.example.com/inno-app-3.1.2.exe
filename: inno-app-3.1.2.exe
replace_silent_args: true
silent_args:
  - /VERYSILENT
  - /NORESTART
  - /MERGETASKS=!desktopicon
exclude_parameters:
  - GROUP
detection_rule:
  type: registry_uninstall
  display_name_contains: Custom Inno Setup App`,
      },
      {
        title: 'nsis — Nullsoft Scriptable Install System (.exe)',
        description:
          'Uses case-sensitive /S silent switch and optional unquoted trailing /D= directory parameter.',
        code: `slug: custom-nsis-app
extends: nsis
name: Custom NSIS App
version: "1.8.0"
category: Utilities
description: Silent NSIS installer using /S.
download_url: https://downloads.example.com/nsis-app-1.8.0.exe
filename: nsis-app-1.8.0.exe
detection_rule:
  type: registry_uninstall
  display_name_contains: Custom NSIS App`,
      },
      {
        title: 'wix — WiX Toolset Burn Bundle (.exe)',
        description:
          'Uses /install /quiet /norestart with exit codes [0, 3010, 1641] and inherits INSTALLFOLDER, LOG_FILE, and EXTRA_ARGS.',
        code: `slug: custom-wix-bundle
extends: wix
name: Custom WiX Burn Bundle
version: "4.0.1"
category: Utilities
description: WiX Burn bootstrapper wrapping nested MSI/EXE components.
download_url: https://downloads.example.com/wix-bundle-4.0.1.exe
filename: wix-bundle-4.0.1.exe
timeout_seconds: 900
detection_rule:
  type: registry_uninstall
  display_name_contains: Custom WiX Burn Bundle`,
      },
      {
        title: 'msix — MSIX / MSIXBundle Package (.msix)',
        description:
          'Provisioned machine-wide via Add-AppxProvisionedPackage (or per-user when PROVISION_ALL_USERS is false).',
        code: `slug: custom-msix-app
extends: msix
name: Custom MSIX App
version: "2.0.5"
category: Productivity
description: Modern containerized .msixbundle provisioned for all users.
download_url: https://downloads.example.com/app-2.0.5.msixbundle
filename: app-2.0.5.msixbundle
detection_rule:
  type: file_exists
  file_path: 'C:\\Program Files\\WindowsApps\\Acme.CustomApp_2.0.5.0_x64__abc123\\app.exe'`,
      },
      {
        title: 'winget — Windows Package Manager (Machine Scope)',
        description:
          'Installs silently via winget.exe with --scope machine. No download_url required—just specify winget_id.',
        code: `slug: winget-vlc
extends: winget
name: VLC Media Player (WinGet)
version: "latest"
category: Media
description: Machine-wide VLC installation managed through WinGet.
winget_id: VideoLAN.VLC
detection_rule:
  type: registry_uninstall
  display_name_contains: VLC media player`,
      },
      {
        title: 'zip — Portable / Scripted ZIP Archive (.zip)',
        description:
          'Extracts the archive safely on the endpoint and runs install.ps1 automatically if included at the archive root.',
        code: `slug: portable-cli-tools
extends: zip
name: Portable CLI Toolkit
version: "1.2.0"
category: Utilities
description: Extracts tools archive and executes install.ps1 hook.
download_url: https://downloads.example.com/cli-toolkit-1.2.0.zip
filename: cli-toolkit-1.2.0.zip
detection_rule:
  type: file_exists
  file_path: 'C:\\ProgramData\\Toolkit\\tool.exe'`,
      },
      {
        title: 'electron-builder — Electron Builder / Forge (.exe)',
        description:
          'Defaults to /S and /allusers for machine-wide deployment (or clear SCOPE for Squirrel.Windows setups).',
        code: `slug: custom-electron-app
extends: electron-builder
name: Custom Electron App
version: "5.2.0"
category: Collaboration
description: Electron NSIS setup deployed machine-wide.
download_url: https://github.com/acme/electron-app/releases/download/v5.2.0/App-Setup-5.2.0.exe
filename: App-Setup-5.2.0.exe
detection_rule:
  type: registry_uninstall
  display_name_contains: Custom Electron App`,
      },
      {
        title: 'tauri — Tauri v2 Bundler (.exe)',
        description:
          'NSIS-backed Tauri installer using /S and optional trailing unquoted /D= install path.',
        code: `slug: custom-tauri-app
extends: tauri
name: Custom Tauri App
version: "1.4.0"
category: Utilities
description: Lightweight Tauri v2 Windows NSIS installer.
download_url: https://github.com/acme/tauri-app/releases/download/v1.4.0/App_1.4.0_x64-setup.exe
filename: App_1.4.0_x64-setup.exe
detection_rule:
  type: registry_uninstall
  display_name_contains: Custom Tauri App`,
      },
      {
        title: 'velopack — Velopack Setup (.exe)',
        description:
          'Headless Velopack (Squirrel successor) setup using --silent with optional --installTo and --log parameters.',
        code: `slug: custom-velopack-app
extends: velopack
name: Custom Velopack App
version: "3.0.0"
category: Productivity
description: Velopack installer deployed silently with custom log path.
download_url: https://downloads.example.com/App-win-Setup.exe
filename: App-win-Setup.exe
detection_rule:
  type: registry_uninstall
  display_name_contains: Custom Velopack App`,
      },
      {
        title: 'advanced-installer — Advanced Installer (.exe)',
        description:
          'Passes /exenoui /qn /norestart to silence both the EXE bootstrapper and inner MSI engine.',
        code: `slug: custom-advinst-app
extends: advanced-installer
name: Custom Advanced Installer App
version: "6.1.0"
category: Utilities
description: Advanced Installer bootstrapper installed per-machine.
download_url: https://downloads.example.com/advinst-6.1.0.exe
filename: advinst-6.1.0.exe
detection_rule:
  type: registry_uninstall
  display_name_contains: Custom Advanced Installer App`,
      },
      {
        title: 'installshield — InstallShield Setup (.exe)',
        description:
          'Uses /s with /v"/qn /norestart" for embedded MSI setups, or /f1 setup.iss for legacy InstallScript setups.',
        code: `slug: custom-installshield-app
extends: installshield
name: Custom InstallShield App
version: "2026.1"
category: Enterprise
description: InstallShield EXE setup with embedded MSI flags.
download_url: https://downloads.example.com/is-setup-2026.1.exe
filename: is-setup-2026.1.exe
detection_rule:
  type: registry_uninstall
  display_name_contains: Custom InstallShield App`,
      },
      {
        title: 'install4j — ej-technologies install4j (.exe)',
        description:
          'Unattended Java desktop/server setup using -q -overwrite with optional -dir and -varfile response file.',
        code: `slug: custom-install4j-app
extends: install4j
name: Custom install4j App
version: "4.5.0"
category: Development
description: Java application packaged with install4j.
download_url: https://downloads.example.com/app-windows-x64-4.5.0.exe
filename: app-windows-x64-4.5.0.exe
detection_rule:
  type: registry_uninstall
  display_name_contains: Custom install4j App`,
      },
      {
        title: 'installaware — InstallAware Setup (.exe)',
        description:
          'Silent InstallAware setup using /s with optional TARGETDIR, /l= log file, and extra setup properties.',
        code: `slug: custom-installaware-app
extends: installaware
name: Custom InstallAware App
version: "8.0.2"
category: Enterprise
description: InstallAware unattended setup with machine-wide target.
download_url: https://downloads.example.com/ia-setup-8.0.2.exe
filename: ia-setup-8.0.2.exe
detection_rule:
  type: registry_uninstall
  display_name_contains: Custom InstallAware App`,
      },
      {
        title: 'installbuilder — VMware / BitRock InstallBuilder (.exe)',
        description:
          'Runs completely headless using --mode unattended --unattendedmodeui none with optional --prefix and --optionfile.',
        code: `slug: custom-installbuilder-app
extends: installbuilder
name: Custom InstallBuilder App
version: "2.9.0"
category: Development
description: Cross-platform BitRock InstallBuilder setup.
download_url: https://downloads.example.com/ib-windows-x64-2.9.0.exe
filename: ib-windows-x64-2.9.0.exe
detection_rule:
  type: registry_uninstall
  display_name_contains: Custom InstallBuilder App`,
      },
      {
        title: 'izpack — IzPack Java JAR Installer (.jar)',
        description:
          'Executed headless via java -jar using -options-system (or -auto XML answer script). Requires Java on endpoint.',
        code: `slug: custom-izpack-app
extends: izpack
name: Custom IzPack App
version: "1.6.0"
category: Development
description: Java JAR installer deployed headless via IzPack.
download_url: https://downloads.example.com/app-installer-1.6.0.jar
filename: app-installer-1.6.0.jar
detection_rule:
  type: file_exists
  file_path: 'C:\\Program Files\\IzPackApp\\bin\\app.jar'`,
      },
      {
        title: 'jpackage — Java JDK Native Packager (.exe)',
        description:
          'WiX-backed native Windows EXE built by JDK jpackage, running with /quiet /norestart.',
        code: `slug: custom-jpackage-app
extends: jpackage
name: Custom jpackage App
version: "17.0.4"
category: Development
description: Native Windows EXE produced by JDK jpackage.
download_url: https://downloads.example.com/jpkg-app-17.0.4.exe
filename: jpkg-app-17.0.4.exe
detection_rule:
  type: registry_uninstall
  display_name_contains: Custom jpackage App`,
      },
      {
        title: 'clickonce — Microsoft ClickOnce (.application / setup.exe)',
        description:
          'Per-user .NET ClickOnce deployment via dfshim.dll or bootstrapper; defaults RUN_AS to active_user.',
        code: `slug: custom-clickonce-app
extends: clickonce
name: Custom ClickOnce App
version: "1.3.0"
category: Line of Business
description: Per-user .NET ClickOnce bootstrapper setup.
download_url: https://downloads.example.com/clickonce-setup.exe
filename: clickonce-setup.exe
detection_rule:
  type: file_exists
  file_path: 'C:\\ProgramData\\ClickOnceMarker\\installed.flag'`,
      },
      {
        title: 'cpack — CMake CPack NSIS Installer (.exe)',
        description:
          'CMake CPack Windows NSIS generator setup using /S and trailing unquoted /D= directory.',
        code: `slug: custom-cpack-app
extends: cpack
name: Custom CPack App
version: "0.9.5"
category: Utilities
description: CMake CPack Windows setup using NSIS silent flags.
download_url: https://downloads.example.com/cpack-app-0.9.5-win64.exe
filename: cpack-app-0.9.5-win64.exe
detection_rule:
  type: registry_uninstall
  display_name_contains: Custom CPack App`,
      },
      {
        title: 'qt-ifw — Qt Installer Framework 4.x+ (.exe)',
        description:
          'Headless Qt IFW installer using --accept-licenses --default-answer --confirm-command install.',
        code: `slug: custom-qtifw-app
extends: qt-ifw
name: Custom Qt IFW App
version: "4.7.0"
category: Development
description: Qt Installer Framework setup with unattended flags.
download_url: https://downloads.example.com/qtapp-online-4.7.0.exe
filename: qtapp-online-4.7.0.exe
detection_rule:
  type: registry_uninstall
  display_name_contains: Custom Qt IFW App`,
      },
    ],
    troubleshooting: [
      {
        problem: 'Save button is grayed out / disabled.',
        fix: 'You are viewing a Built-in (read-only) template. Click New YAML Template and use your own unique slug to save a custom version.',
      },
      {
        problem: 'Validation fails on slug format.',
        fix: 'Slugs must be lowercase letters, digits, hyphens, or underscores only (no spaces, uppercase, or slashes) and start with a letter or digit.',
      },
      {
        problem: 'Check Upstream reports a warning or cannot match an asset.',
        fix: 'Verify asset_pattern uses a valid glob (like *-x64.msi) and that web_regex has exactly one capture group (...) around the version number.',
      },
      {
        problem: 'YAML fails to parse after editing quotes or backslashes.',
        fix: 'In double-quoted YAML strings, escape Windows backslashes (\\\\) or wrap paths in single quotes (\'C:\\Program Files\\App\\app.exe\'). Always click Validate before saving.',
      },
    ],
    tips: [
      'Even if you omit the upstream block completely, the server tries to infer update discovery automatically from GitHub release URLs, WinGet IDs, or embedded version numbers in download_url.',
      'After writing a custom template with {{device.hostname}}, deploy it to two endpoints at once—each machine automatically resolves its own hostname.',
    ],
  },
  {
    id: 'admx',
    group: 'automation',
    title: 'ADMX Templates',
    purpose:
      'Browse, configure, preview, and enforce authentic Windows and browser Group Policy (.admx/.adml) settings on any enrolled computer—even standalone/workgroup machines with no Active Directory.',
    procedures: [
      {
        title: 'Build a policy using a built-in ADMX bundle',
        steps: [
          'Open the ADMX Policy Builder tab.',
          'Pick a template bundle (such as Google Chrome, Microsoft Edge, Mozilla Firefox, Brave, or Microsoft Windows Security Baseline).',
          'Use Filter policies to search by setting name or category.',
          'Enable or disable individual settings and fill in any requested inputs (text boxes, dropdowns, lists, or numbers).',
          'Click Preview to review the exact Windows Registry entries that will be enforced (and optionally export a .reg file).',
        ],
      },
      {
        title: 'Import a custom vendor ADMX / ADML template',
        steps: [
          'Click Import Custom ADMX / ADML Template.',
          'Enter a Slug, Display Name, and Vendor.',
          'Paste the ADMX XML content and (recommended) the matching ADML XML strings file so human-readable labels and help text render properly.',
          'Save—your custom bundle is immediately selectable in the Policy Builder.',
        ],
      },
      {
        title: 'Save, deploy, and verify compliance',
        steps: [
          'Enter a Policy Name and save your configured selections so they appear under Saved Policies.',
          'Pick a Deploy Target (Selected Endpoints, Organization, or Group) and deploy.',
          'Open the Deployments tab to verify Applied vs. Failed setting counts on every target computer.',
        ],
      },
    ],
    tips: [
      'User-scoped policies automatically apply to the currently logged-in Windows user profile, even though the agent runs as a background system service.',
    ],
  },
  {
    id: 'registry',
    group: 'automation',
    title: 'Registry Editor',
    purpose:
      'Create repeatable, auditable Windows Registry change sets—or import an existing Windows .reg file—and push them safely across your fleet.',
    procedures: [
      {
        title: 'Build registry operations manually',
        steps: [
          'Open the Operation Builder tab.',
          'For each operation, choose Action (Set or Delete), Hive (HKLM, HKCU, HKCR, or HKU), Key Path, Value Name, Type (REG_SZ, REG_EXPAND_SZ, REG_DWORD, REG_QWORD, REG_MULTI_SZ, REG_BINARY), and Data.',
          'Use the 32-bit WOW64 option only when editing keys under legacy 32-bit application paths.',
          'Add as many operations as needed, then review the preview before saving.',
        ],
      },
      {
        title: 'Import an existing Windows .reg file',
        steps: [
          'Click Import .reg File to open the Import Windows .reg File modal.',
          'Paste the contents of a standard .reg export file into .reg File Content and import.',
          'Review every parsed entry carefully in the Operation Builder before deploying.',
        ],
      },
      {
        title: 'Save and deploy registry policies',
        steps: [
          'Enter a Policy Name and save to Saved Policies.',
          'Choose your Target (Selected Endpoints, Org, or Group) and deploy.',
          'Check the Deployments tab to confirm Applied / Failed counts on each device.',
        ],
      },
    ],
    troubleshooting: [
      {
        problem: 'A legacy 32-bit app did not pick up an HKLM value.',
        fix: 'Check whether the application reads from WOW6432Node and enable the 32-bit WOW64 option on that operation.',
      },
    ],
    tips: [
      'Always double-check Delete operations against a single pilot endpoint before pushing to an entire organization.',
    ],
  },
  {
    id: 'baselines',
    group: 'security',
    title: 'Security Baselines',
    purpose:
      'Apply industry-aligned Windows hardening (Microsoft Windows Security Baseline — 61 policies across 10 domains) with one-click presets and full preview before touching a single machine.',
    procedures: [
      {
        title: 'Start from a preset and tailor settings',
        steps: [
          'Open the Baseline Configurator tab.',
          'Choose a preset (for example Workstation, Server, or Strict) as your starting point.',
          'Expand individual domains and adjust any setting where a customer application requires an exception.',
        ],
      },
      {
        title: 'Compile & preview before rollout',
        steps: [
          'Click Compile / Preview to generate the complete .reg file representing every setting in your baseline.',
          'Review the output carefully to confirm there are no unexpected restrictions.',
        ],
      },
      {
        title: 'Save and deploy in stages',
        steps: [
          'Give the baseline a Baseline Policy Name and save it under Saved Baselines.',
          'Deploy first to a single pilot computer or small test group, confirm stability in Deployments, and then roll out to the rest of the organization.',
        ],
      },
    ],
    tips: [
      'Strict hardening rules (such as disabling legacy TLS/SMB or scripting features) can break older software—pilot testing catches issues immediately.',
    ],
  },
  {
    id: 'updates',
    group: 'security',
    title: 'Windows Updates',
    purpose:
      'Track Windows patch compliance across your fleet, inspect individual missing KBs and update history per computer, and push targeted updates with optional automatic reboot control.',
    procedures: [
      {
        title: 'Review fleet compliance and scan computers',
        steps: [
          'Open the Endpoint Compliance tab to view each host’s Compliance state, Pending counts (Security / Critical / Total), WUA Service health, and Last Scanned time.',
          'Click Scan Fleet to trigger a fresh Windows Update scan across online endpoints.',
          'Click any computer row to open its detail modal showing Pending Updates (with KB, severity, title, and size) and Recent History.',
        ],
      },
      {
        title: 'Deploy Windows updates (all, selective KBs, optional, or drivers)',
        steps: [
          'Click Deploy Updates in the top-right header.',
          'Enter a Rollout Label (for example "Dec 2026 Security Rollout") and pick Target Scope (Selected Endpoints, Org, or Group).',
          'Optionally enter comma-separated KBs in Optional KB Filter (e.g., KB5034441) to install only specific patches.',
          'Toggle Include optional updates and Include driver updates only when needed.',
          'Check Automatically reboot if required only if you are inside an approved maintenance window.',
          'Submit and monitor progress under the Rollout Deployments tab (shows Installed / Failed counts per endpoint).',
        ],
      },
    ],
    troubleshooting: [
      {
        problem: 'A computer fails to scan or shows WUA Service stopped.',
        fix: 'Open Live Troubleshooting → Services on that device and start the Windows Update (wuauserv) service, then re-scan.',
      },
    ],
    tips: [
      'Leave Automatically reboot unchecked for active office computers and servers during business hours to prevent unexpected downtime.',
    ],
  },
  {
    id: 'jitad',
    group: 'security',
    title: 'Active Directory & JIT',
    purpose:
      'Issue temporary, automatically expiring Active Directory admin accounts for RDP or server administration—eliminating permanent shared privileged passwords without opening inbound LDAP ports.',
    prerequisites: [
      'At least one enrolled domain controller or domain-joined server agent for the customer organization.',
    ],
    procedures: [
      {
        title: 'Configure the Tenant AD Connector (one-time per organization)',
        steps: [
          'Open the Tenant AD Connector Config tab and pick the Organization.',
          'Select an enrolled Domain Controller / Connector Agent.',
          'Run discovery to auto-fill AD Domain Name, domain structure, and available OUs/groups.',
          'Set JIT Accounts OU DN (where temporary accounts will be placed), Account Prefix, Expiry Action (disable or delete), and security toggles: JIT AD Enabled, Require 4-Eyes Approval for Tier-0, and Restrict LogonWorkstations.',
          'Save the configuration.',
        ],
      },
      {
        title: 'Request an ephemeral JIT AD account',
        steps: [
          'Open the JIT Sessions tab and click Request JIT AD Session.',
          'Select the Organization and AD Role Preset (such as Remote Desktop Users, Server Operators, DNSAdmins, DHCP Administrators, or Domain Admins).',
          'Optionally list Target Workstations (comma-separated NetBIOS names) to restrict where the account may sign in.',
          'Enter a mandatory Ticket / Justification explaining why access is needed and submit.',
          'If Tier-0 4-Eyes approval is enabled for that role, wait for a second operator to approve the request in OIDC & Authentication → Script Approvals.',
        ],
      },
      {
        title: 'Reveal, use, and burn credentials',
        steps: [
          'Once the session becomes Active, click Reveal to open the JIT AD Ephemeral Credentials modal showing the UPN / Username and Ephemeral Password.',
          'Copy the credentials immediately—they are shown once and logged in the Audit Log.',
          'When you finish your task early, click Burn / Revoke so the temporary account is disabled/removed right away. Otherwise, Active Directory expires it automatically at the end of the session.',
        ],
      },
    ],
    tips: [
      'Never share JIT passwords via chat or email—each session is tied to the requester and justification in the Audit Log.',
    ],
  },
  {
    id: 'secad',
    group: 'security',
    title: 'Endpoint Security & AD',
    purpose:
      'Manage standalone local Windows accounts and Local LAPS passwords, audit BitLocker encryption and AD recovery key escrow, and administer Active Directory users, groups, and GPO backups from one page.',
    procedures: [
      {
        title: 'Manage Local Users and Local LAPS',
        steps: [
          'Pick the customer Organization from the top-right selector.',
          'Open the Local Users & LAPS tab and click Scan on a computer to refresh its local user accounts and Administrators membership.',
          'Open a host’s manage modal to create a new local account (New Local Username + comma-separated Groups), enable/disable accounts, or reset passwords.',
          'Configure the organization’s Managed LAPS Account policy (Enabled toggle, target account name, rotation rules).',
          'Click Rotate to immediately generate and seal a new random password, or Reveal for a one-time audited view.',
        ],
      },
      {
        title: 'Audit BitLocker disk encryption and retrieve recovery keys',
        steps: [
          'Open the BitLocker & Escrow tab. Encrypted devices show a compact encryption badge directly beside the hostname so coverage stands out immediately.',
          'Check the Deviations column to focus only on machines missing expected security protections.',
          'Trigger BitLocker scan, enable encryption, or rotate recovery keys directly from row actions.',
          'Click Sync AD Escrow to pull recovery keys backed up in Active Directory into the escrow table.',
          'Click Reveal Recovery Key only when helping unlock a drive—every reveal is recorded in the Audit Log.',
        ],
      },
      {
        title: 'Administer Active Directory users and GPO backups',
        steps: [
          'Open the Active Directory Directory tab and click Sync to refresh users, groups, and GPO status.',
          'Review privileged group memberships against the expected baseline.',
          'Run account actions (enable, disable, unlock, or password reset) directly from the Users list.',
          'Download stored GPO backups from the Backup column whenever you need an archive or rollback reference.',
        ],
      },
    ],
    tips: [
      'The encryption badge beside hostnames matches the badge shown in Inventory & Monitoring for fast visual scanning.',
      'Users restricted by Allowed Organizations can only view and manage LAPS, BitLocker, and AD records inside their permitted organizations.',
    ],
  },
  {
    id: 'live',
    group: 'support',
    title: 'Live Troubleshooting',
    purpose:
      'Diagnose and repair an online computer in real time—without interrupting the person sitting at the screen—using an interactive terminal, task manager, services control, file browser, and RustDesk remote desktop.',
    prerequisites: [
      'The target computer must currently be Online.',
    ],
    procedures: [
      {
        title: 'Open an interactive terminal (ConPTY)',
        steps: [
          'Choose an online computer from the selector at the top (or launch directly from Endpoints & Fleet).',
          'Stay on the Interactive Terminal (ConPTY) tab.',
          'Choose your shell (PowerShell 5.1, CMD, PowerShell 7, or Bash) and click Connect.',
          'Run commands interactively just like a local console window; resize the browser freely without losing formatting.',
        ],
      },
      {
        title: 'End frozen apps or restart services',
        steps: [
          'Open the Task Manager tab, search by process name, inspect User / Memory / Threads, and click Kill on any hung process.',
          'Open the Services tab, search by service name, inspect Status and Startup type, and click Start, Stop, or Restart. (The RMMAgent service itself is protected so you cannot accidentally lock yourself out.)',
        ],
      },
      {
        title: 'Browse, preview, upload, and download files',
        steps: [
          'Open the File Browser tab, select a drive letter, and click folders to navigate.',
          'Preview small log/config text files right inside the console, click Download to save a file locally, click Upload to send a file (up to 8 MB), or create a new folder via Folder Name.',
          'Protected system paths cannot be deleted accidentally.',
        ],
      },
      {
        title: 'Start a RustDesk remote desktop session',
        steps: [
          'Use the RustDesk panel on this page when you need to see the user’s screen.',
          'Generate a short-lived one-time password (OTP) session.',
          'Click Launch RustDesk to connect directly through the self-hosted relay server with zero permanent password.',
          'When you disconnect, the temporary OTP is scrubbed automatically—or click Scrub immediately if finished early.',
        ],
      },
    ],
    tips: [
      'Prefer Terminal, Task Manager, Services, and File Browser for routine fixes—users keep working completely uninterrupted.',
    ],
  },
  {
    id: 'monitor',
    group: 'support',
    title: 'Inventory & Monitoring',
    purpose:
      'Review live CPU, RAM, and disk health, inspect full hardware/software inventory (including 24-hour cached deep physical hardware), monitor exception-based security posture warnings, triage alerts, and automate fixes with Monitor Rules.',
    procedures: [
      {
        title: 'Inspect a computer’s inventory and Deep Hardware',
        steps: [
          'Open the Asset Inventory tab and filter hosts with Filter endpoints.',
          'Look beside each hostname for the compact encryption badge confirming BitLocker / disk encryption is enabled.',
          'Check Security Posture: healthy defaults (TPM, UAC, Defender, Realtime AV, Secure Boot) are intentionally hidden so only deviations stand out.',
          'Click any computer row to open its 5-tab detail modal:',
          '• Hardware & Security: Model, serial, CPU, OS, domain role, IP addresses, local administrators, and any posture warnings.',
          '• Deep Hardware: Motherboard, BIOS release date, asset tag, memory DIMMs & empty slots, physical disks & SMART health, network adapters (gateway/DNS/DHCP/link speed), GPUs, EDID monitors, battery wear %, printers, USB peripherals (VID:PID), and local Hyper-V VMs.',
          '• Disks: Volume letters, file systems, free/total space, and per-volume BitLocker status.',
          '• Software: Searchable list of installed applications (Filter software).',
          '• Events: Recent critical and error System & Application Event Log entries.',
        ],
      },
      {
        title: 'Scan endpoints immediately (refresh Deep Hardware)',
        steps: [
          'Click Scan Online Fleet (or Scan Selected (N) if you pre-selected devices in Endpoints & Fleet).',
          'Routine 6-hour background scans reuse cached deep hardware data for 24 hours so WMI/CIM is not queried excessively; clicking Scan always forces a fresh capture right away.',
        ],
      },
      {
        title: 'Triage Alerts',
        steps: [
          'Open the Alerts tab and filter by Status or Severity.',
          'Read the Endpoint & Rule message, acknowledge an alert while investigating, and resolve it once fixed (alerts also auto-resolve when metrics recover).',
        ],
      },
      {
        title: 'Create or edit a Monitor Rule with auto-remediation',
        steps: [
          'Open the Monitor Rules tab and click New Monitor Rule (or Edit on an existing rule).',
          'Enter Rule Name, optional Description, Metric Type, Operator, Threshold, and optional Target Match (for service name or event filter).',
          'Choose Severity and optionally restrict Scope Organization or Scope Computer Group.',
          'Under Auto-Remediation, choose None, restart a service (fill Remediation Target with the service name), run a PowerShell fix (Remediation PowerShell Body), or trigger a package deployment.',
          'Toggle Rule Enabled on and save.',
        ],
      },
    ],
    tips: [
      'No warnings under Security Posture is a good sign—it means the computer passes every baseline default.',
      'Bogus OEM placeholder serial numbers (such as "Default string", "To be filled by O.E.M.", "N/A", or all zeros) are filtered out automatically.',
    ],
  },
  {
    id: 'jobs',
    group: 'support',
    title: 'Jobs & Activity',
    purpose:
      'Your single audit and troubleshooting history of every task dispatched across the fleet—scripts, software installs, updates, policies, registry changes, inventory scans, and security operations.',
    procedures: [
      {
        title: 'Search and sort recent jobs',
        steps: [
          'Use the search box to filter by computer hostname, job kind, summary text, status, or job ID.',
          'Click any column header (Created, Endpoint, Kind, Status, Exit / Duration) to sort.',
        ],
      },
      {
        title: 'Inspect full output logs',
        steps: [
          'Click any job row to open its full stdout/stderr output inside the bottom Live Job Output drawer.',
          'Completed runs replay their saved output instantly; active runs attach live and stream updates until finished.',
        ],
      },
    ],
    tips: [
      'When a software deploy, update, or baseline fails, this page is the fastest place to read the exact exit code and installer stderr message.',
    ],
  },
  {
    id: 'auth',
    group: 'config',
    title: 'OIDC & Authentication',
    purpose:
      'Control who can access the console, enable Single Sign-On (OIDC), enforce two-person approvals for risky actions, scope operators to specific customers, and audit every sensitive action.',
    procedures: [
      {
        title: 'Configure global security switches',
        steps: [
          'Open the Settings & OIDC tab.',
          'Toggle Enforce Authentication & RBAC to switch out of Open Mode and require sign-in for everyone.',
          'Keep Allow Local Break-Glass Password Login enabled so an emergency local Admin can sign in if SSO is unavailable.',
          'Toggle Require Two-Person Script Approval (4-Eyes) if scripts should wait for a second operator to approve.',
        ],
      },
      {
        title: 'Add and test an OIDC / SSO Provider',
        steps: [
          'Click Add Provider and fill in Display Name, Slug, Issuer URL, Client ID, Client Secret, and Redirect URL.',
          'Set Group Claim (the claim holding role/group names), Default Role, Admin Groups, and Operator Groups (comma-separated).',
          'Click Test Discovery to confirm the console can fetch your identity provider’s configuration, then enable Provider Enabled and save.',
          'Configured OIDC providers also power RustDesk SSO sign-in automatically.',
        ],
      },
      {
        title: 'Manage operator accounts and customer scoping',
        steps: [
          'Open the Users tab to add local accounts, disable/enable users, or adjust roles (Admin, Operator, Viewer).',
          'Assign Allowed Organizations when an operator or customer viewer should only see specific tenants.',
        ],
      },
      {
        title: 'Review Script Approvals and Audit Logs',
        steps: [
          'Open Script Approvals to filter pending/reviewed requests. Inspect the script body, requester, and targets, then click Approve or Reject.',
          'Open Audit Logs and use Search audit logs to review sign-ins, approvals, password/BitLocker key reveals, and configuration edits.',
        ],
      },
    ],
    tables: [
      {
        title: 'Operator Roles at a Glance',
        headers: ['Role', 'Access Level', 'Typical User'],
        rows: [
          ['Admin', 'Full access across settings, users, OIDC, approvals, and all fleet actions.', 'Platform owners & lead admins'],
          ['Operator', 'Day-to-day scripts, deployments, updates, troubleshooting, and scans (scoped by Allowed Organizations if set).', 'Helpdesk & MSP technicians'],
          ['Viewer', 'Read-only visibility across dashboards, inventory, and activity (scoped by Allowed Organizations if set).', 'Auditors & customer stakeholders'],
        ],
      },
    ],
    tips: [
      'Always test a new OIDC provider with Test Discovery before turning off Open Mode or changing default roles.',
    ],
  },
  {
    id: 'settings',
    group: 'config',
    title: 'Console & Server Settings',
    purpose:
      'Customize display theme and language, grab enrollment tokens and the Root CA certificate, download the Windows WiX MSI or agent binaries, and configure your local RustDesk client against the self-hosted relay.',
    procedures: [
      {
        title: 'Change console appearance and language',
        steps: [
          'Under Appearance, choose Carbon g10 Light or Carbon g100 Dark.',
          'Use the Language dropdown to switch between English and Español (saved automatically to your profile when signed in).',
        ],
      },
      {
        title: 'Download enrollment artifacts and agent installers',
        steps: [
          'Under Enrollment & PKI, copy the active enrollment token or click Download Root CA (ca.pem).',
          'Under Built-in Server Agent Binaries, download the WiX Windows MSI installer (for standard Windows rollouts) or standalone Windows/Linux agent binaries, and compare the displayed SHA-256 prefix if verifying integrity.',
        ],
      },
      {
        title: 'Set up your technician workstation for RustDesk',
        steps: [
          'Under Self-Hosted RustDesk Relay, click Configure Local RustDesk Client to apply the relay host and public key in one click.',
          'If configuring manually, use Copy Key (id_ed25519.pub), Copy (--config string), or Copy URL (API Server URL).',
          'Download the bundled RustDesk Windows MSI if you need to install the client on a technician workstation.',
        ],
      },
    ],
    tips: [
      'Enrolled Windows agents automatically install and configure the bundled RustDesk sidecar MSI to point at your self-hosted relay during agent installation.',
    ],
  },
];

export function DocsView() {
  const { setActiveView, docTarget, clearDocTarget, notify } = useConsole();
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
        ...(entry.prerequisites || []),
        ...entry.procedures.map((p) => `${p.title} ${p.steps.join(' ')}`),
        ...(entry.tables || []).map((tb) => `${tb.title} ${tb.headers.join(' ')} ${tb.rows.map((r) => r.join(' ')).join(' ')}`),
        ...(entry.examples || []).map((ex) => `${ex.title} ${ex.description} ${ex.code}`),
        ...(entry.troubleshooting || []).map((tr) => `${tr.problem} ${tr.fix}`),
        ...entry.tips,
      ]
        .join(' ')
        .toLowerCase();
      return hay.includes(q);
    });
  }, [search, selectedGroup]);

  const copyExample = (title: string, code: string) => {
    void navigator.clipboard.writeText(code).then(
      () => notify('success', 'Copied example', title),
      () => notify('warning', 'Copy failed', 'Select and copy the snippet manually.'),
    );
  };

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
                <strong>Top Bar Shortcuts:</strong> Copy the active enrollment token, toggle Light (g10) / Dark (g100)
                theme, switch language (English / Español), refresh all live lists, open the bottom{' '}
                <strong>Live Job Output</strong> drawer, and sign in or out.
              </li>
              <li>
                <strong>Direct Page Manuals:</strong> Click the <strong>Manual</strong> button beside any page title to
                jump straight to that page&apos;s full step-by-step instructions, reference tables, and troubleshooting tips.
              </li>
              <li>
                <strong>Carry Selection Across Pages:</strong> Check computers in <strong>Endpoints &amp; Fleet</strong>{' '}
                and keep using that selection in Remote Scripting, Software &amp; Deployments, Windows Updates, and
                Inventory &amp; Monitoring until you click <strong>Clear</strong> in the top bar.
              </li>
              <li>
                <strong>Approvals Queue:</strong> When Two-Person Approval (4-Eyes) is enabled, high-risk scripts and
                Tier-0 JIT AD requests pause under <strong>OIDC &amp; Authentication → Script Approvals</strong>.
              </li>
            </ul>
          </div>
        </Tile>

        <Search
          id="docs-search"
          size="md"
          labelText="Search user manual"
          placeholder="Search tasks, YAML fields, silent flags, macros, BitLocker, troubleshooting…"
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
                      No manual sections match &ldquo;{search}&rdquo;.
                    </div>
                  </Tile>
                ) : (
                  <Stack gap={4}>
                    {filteredEntries.map((entry) => {
                      const isHighlighted = highlightedId === entry.id;
                      const expandAll = isHighlighted || Boolean(search.trim());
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
                              <div style={{ flex: 1, minWidth: '240px' }}>
                                <div style={{ display: 'flex', alignItems: 'center', gap: '0.5rem', flexWrap: 'wrap' }}>
                                  <h3 style={{ margin: 0, fontSize: '1.15rem', fontWeight: 600 }}>{entry.title}</h3>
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
                                    lineHeight: 1.55,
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

                            {entry.prerequisites && entry.prerequisites.length > 0 && (
                              <div style={{ marginBottom: '0.75rem', fontSize: '0.875rem' }}>
                                <strong>Before you start:</strong>
                                <ul style={{ margin: '0.25rem 0 0', paddingLeft: '1.25rem', lineHeight: 1.55 }}>
                                  {entry.prerequisites.map((pr) => (
                                    <li key={pr}>{pr}</li>
                                  ))}
                                </ul>
                              </div>
                            )}

                            <Accordion align="start">
                              {entry.procedures.map((proc, idx) => (
                                <AccordionItem key={proc.title} title={proc.title} open={expandAll || idx === 0}>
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

                              {(entry.tables || []).map((tb) => (
                                <AccordionItem key={tb.title} title={`Reference: ${tb.title}`} open={expandAll}>
                                  <div style={{ overflowX: 'auto' }}>
                                    <Table size="sm">
                                      <TableHead>
                                        <TableRow>
                                          {tb.headers.map((h) => (
                                            <TableHeader key={h}>{h}</TableHeader>
                                          ))}
                                        </TableRow>
                                      </TableHead>
                                      <TableBody>
                                        {tb.rows.map((row, rIdx) => (
                                          <TableRow key={`${tb.title}-${rIdx}`}>
                                            {row.map((cell, cIdx) => (
                                              <TableCell
                                                key={`${rIdx}-${cIdx}`}
                                                className={cIdx === 0 ? 'rmm-mono' : undefined}
                                                style={{ whiteSpace: 'normal', fontSize: '0.8125rem' }}
                                              >
                                                {cell}
                                              </TableCell>
                                            ))}
                                          </TableRow>
                                        ))}
                                      </TableBody>
                                    </Table>
                                  </div>
                                </AccordionItem>
                              ))}

                              {(entry.examples || []).map((ex) => (
                                <AccordionItem key={ex.title} title={`Example: ${ex.title}`} open={expandAll}>
                                  <Stack gap={3}>
                                    <p style={{ margin: 0, fontSize: '0.875rem', color: 'var(--cds-text-secondary)' }}>
                                      {ex.description}
                                    </p>
                                    <YamlCodeBlock
                                      code={ex.code}
                                      label={ex.title}
                                      onCopy={() => copyExample(ex.title, ex.code)}
                                    />
                                  </Stack>
                                </AccordionItem>
                              ))}

                              {entry.troubleshooting && entry.troubleshooting.length > 0 && (
                                <AccordionItem title={`Troubleshooting (${entry.troubleshooting.length})`} open={expandAll}>
                                  <Stack gap={3}>
                                    {entry.troubleshooting.map((tr) => (
                                      <div key={tr.problem} style={{ fontSize: '0.875rem', lineHeight: 1.6 }}>
                                        <div>
                                          <strong>Problem:</strong> {tr.problem}
                                        </div>
                                        <div>
                                          <strong>Fix:</strong> {tr.fix}
                                        </div>
                                      </div>
                                    ))}
                                  </Stack>
                                </AccordionItem>
                              )}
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
