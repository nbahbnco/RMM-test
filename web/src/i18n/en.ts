export const en = {
  // Shell & header
  'app.name': 'Console',
  'app.aria.header': 'RMM Console',
  'app.aria.sidenav': 'Side navigation',
  'app.aria.open_nav': 'Open navigation',
  'app.aria.close_nav': 'Close navigation',
  'app.selected_count': '{count} selected',
  'app.clear': 'Clear',
  'app.copy_token_title': 'Copy enrollment token: {token}',
  'app.token_copied': 'Enrollment token copied',
  'app.token_label': 'Enrollment token',
  'app.sign_in': 'Sign In',
  'app.open_mode_sign_in': 'Open Mode · Sign In',
  'app.sign_out': 'Sign out',
  'app.theme_to_light': 'Switch to Carbon g10 Light',
  'app.theme_to_dark': 'Switch to Carbon g100 Dark',
  'app.toggle_drawer': 'Toggle Live Output Drawer',
  'app.refresh': 'Refresh console data',
  'app.switch_language': 'Switch language ({locale})',
  'app.language_switched': 'Language switched to {label}',

  // Navigation groups
  'nav.group.fleet': 'Fleet & Tenancy',
  'nav.group.automation': 'Automation & Policies',
  'nav.group.security': 'Security & Compliance',
  'nav.group.support': 'Remote Support & Observability',
  'nav.group.config': 'Configuration',

  // Navigation items
  'nav.endpoints': 'Endpoints & Fleet',
  'nav.orgs': 'Organizations & Groups',
  'nav.scripts': 'Remote Scripting',
  'nav.apps': 'Software & Deployments',
  'nav.studio': 'YAML Template Studio',
  'nav.admx': 'ADMX Templates',
  'nav.registry': 'Registry Editor',
  'nav.baselines': 'Security Baselines',
  'nav.updates': 'Windows Updates',
  'nav.jitad': 'Active Directory & JIT',
  'nav.secad': 'Endpoint Security & AD',
  'nav.live': 'Live Troubleshooting',
  'nav.monitor': 'Inventory & Monitoring',
  'nav.jobs': 'Jobs & Activity',
  'nav.auth': 'OIDC & Authentication',
  'nav.settings': 'Console & Server Settings',
  'nav.docs': 'Documentation',

  // Auth modal
  'auth.modal.label': 'RMM Console Authentication',
  'auth.modal.title': 'Sign in to RMM Console',
  'auth.modal.failed': 'Authentication failed',
  'auth.modal.required_fields': 'Email and password are required.',
  'auth.modal.signed_in': 'Signed in',
  'auth.modal.authenticated_as': 'Authenticated as {email}',
  'auth.modal.login_failed': 'Login failed',
  'auth.modal.oidc_heading': 'Single Sign-On (OIDC)',
  'auth.modal.continue_with': 'Continue with {provider}',
  'auth.modal.email': 'Operator Email',
  'auth.modal.password': 'Password',
  'auth.modal.cancel': 'Cancel',
  'auth.modal.signing_in': 'Signing in…',
  'auth.modal.submit': 'Sign In',

  // Live output drawer
  'drawer.aria': 'Live Job Output Drawer',
  'drawer.title': 'Live Job Output',
  'drawer.empty_hint': 'Select a job or run a script to stream real-time output',
  'drawer.clear': 'Clear output',
  'drawer.collapse': 'Collapse drawer',
  'drawer.expand': 'Expand drawer',
  'drawer.waiting': 'Waiting for endpoint output…',
  'drawer.no_job': 'No job selected.',
  'drawer.exit_code': 'exit {code}',

  // Common actions & labels
  'common.copy': 'Copy',
  'common.refresh': 'Refresh',
  'common.save': 'Save',
  'common.cancel': 'Cancel',
  'common.delete': 'Delete',
  'common.close': 'Close',
  'common.search': 'Search',
  'common.all': 'All',
  'common.all_orgs': 'All Organizations',
  'common.organization': 'Organization',
  'common.status': 'Status',
  'common.actions': 'Actions',
  'common.online': 'Online',
  'common.offline': 'Offline',
  'common.hostname': 'Hostname',
  'common.created': 'Created',
  'common.duration': 'Duration',

  // Canonical status enums (presentation only; wire stays English)
  'enum.status.streaming': 'streaming',
  'enum.status.succeeded': 'succeeded',
  'enum.status.completed': 'completed',
  'enum.status.installed': 'installed',
  'enum.status.applied': 'applied',
  'enum.status.compliant': 'compliant',
  'enum.status.failed': 'failed',
  'enum.status.timed_out': 'timed out',
  'enum.status.error': 'error',
  'enum.status.running': 'running',
  'enum.status.in_progress': 'in progress',
  'enum.status.queued': 'queued',
  'enum.status.pending': 'pending',

  // Settings view
  'settings.title': 'Console & Server Settings',
  'settings.subtitle':
    'IBM Carbon v11 appearance, language preference, authentication summary, PKI enrollment, and embedded agent binaries',
  'settings.appearance.title': 'Console Appearance & Language',
  'settings.appearance.light': 'Gray 10 (Light)',
  'settings.appearance.dark': 'Gray 100 (Dark)',
  'settings.appearance.language_label': 'Console Language',
  'settings.appearance.language_helper':
    'Persisted in browser cookie and synced to your user profile when signed in.',
  'settings.appearance.carbon_title': 'IBM Carbon Design System (@carbon/react)',
  'settings.appearance.carbon_subtitle':
    'Powered by official Carbon v11 components, self-hosted IBM Plex fonts, and @xterm/xterm ConPTY.',
  'settings.auth.title': 'Authentication & Governance',
  'settings.auth.open_btn': 'Open OIDC & Auth',
  'settings.auth.strict_rbac': 'Strict RBAC Enforced',
  'settings.auth.open_mode': 'Open Mode',
  'settings.auth.providers_count': '{count} OIDC Provider(s)',
  'settings.auth.signed_in_as': 'Signed in as {email} ({role})',
  'settings.auth.not_signed_in': 'Not currently signed in.',
  'settings.pki.title': 'Server PKI & Enrollment',
  'settings.pki.manage_tokens': 'Manage Tokens',
  'settings.pki.default_token': 'Default Active Enrollment Token',
  'settings.pki.no_token': 'No active enrollment token',

  // Endpoints view
  'endpoints.title': 'Endpoints & Fleet',
  'endpoints.subtitle':
    'Real-time mTLS agent inventory, multi-tenant organization filtering, and bulk remote operations',
  'endpoints.stat.total': 'Total Endpoints',
  'endpoints.stat.online': 'Online',
  'endpoints.stat.offline': 'Offline',
  'endpoints.stat.selected': 'Selected',
  'endpoints.search_placeholder': 'Filter by hostname, IP, OS, user, group, or tag…',
  'endpoints.filter.all_status': 'All Statuses',
  'endpoints.action.run_script': 'Run Script on Selected',
  'endpoints.action.terminal': 'Live Terminal',
  'endpoints.action.classify': 'Classify',

  // Jobs view
  'jobs.title': 'Jobs & Activity',
  'jobs.subtitle': 'Inspect recent signed jobs, exit codes, and stream live stdout/stderr output',
  'jobs.search_placeholder': 'Filter by endpoint, summary, kind, or status…',
  'jobs.col.endpoint': 'Endpoint',
  'jobs.col.summary': 'Summary',
  'jobs.col.kind': 'Kind',
  'jobs.col.status': 'Status',
  'jobs.col.exit': 'Exit',
  'jobs.col.duration': 'Duration',
  'jobs.col.created': 'Created',
  'jobs.action.view_output': 'View Output',

  // Organizations & Groups view
  'orgs.title': 'Organizations & Groups',
  'orgs.subtitle':
    'Multi-tenant client organizations, computer groups, and scoped enrollment tokens',

  // Remote Scripting view
  'scripts.title': 'Remote Scripting',
  'scripts.subtitle':
    'Execute Ed25519-signed PowerShell, CMD, Bash, or Python scripts across targeted endpoints',

  // Live Troubleshooting view
  'live.title': 'Live Troubleshooting',
  'live.subtitle':
    'Interactive VT100/ConPTY terminal (xterm.js), zero-interruption Backstage tools, and RustDesk JIT',
  'live.target_endpoint': 'Target Endpoint',
  'live.no_endpoints': 'No endpoints enrolled',
  'live.rustdesk_jit': 'RustDesk JIT Session',
  'live.rustdesk_rotating': 'Rotating OTP…',
  'live.rustdesk_scrub': 'Scrub OTP Now',
  'live.rustdesk_scrubbing': 'Scrubbing…',
  'live.rustdesk_copy_otp': 'Copy OTP',
  'live.rustdesk_copy_key': 'Copy Relay Key',
  'live.rustdesk_copy_cli': 'Copy CLI Command',
  'live.rustdesk_configure_client': 'Configure Local Client',
  'live.rustdesk_launch_direct': 'Launch Direct (Host + Key + OTP)',
  'live.rustdesk_open_uri': 'Open rustdesk://',

  // Remaining 10 views
  'apps.title': 'Software & Deployments',
  'apps.subtitle':
    'SeaweedFS-backed software repository, built-in catalog instantiation, upstream auto-upgrades, and stateful rollout tracking',
  'studio.title': 'YAML Template Studio',
  'studio.subtitle':
    'Author, inherit, validate, and instantiate declarative software installer blueprints',
  'admx.title': 'ADMX Policy Templates',
  'admx.subtitle':
    'Native Windows Group Policy ADMX/ADML compiler to direct registry enforcement without requiring Active Directory GPO',
  'registry.title': 'Registry Editor & Policies',
  'registry.subtitle':
    'Declarative Windows Registry operations, .reg import/export, and signed fleet enforcement',
  'baselines.title': 'Security Baselines',
  'baselines.subtitle':
    'CIS/Microsoft-aligned Windows hardening profiles compiled cleanly into auditable ADMX registry operations',
  'updates.title': 'Windows Updates & Patching',
  'updates.subtitle':
    'Native WUA COM scanning, compliance dashboards, selective KB installation, and reboot governance',
  'jitad.title': 'Active Directory & JIT Access',
  'jitad.subtitle':
    'Ephemeral time-bound AD accounts for RDP/RPC administration with Tier-0 four-eyes approval and automatic teardown',
  'secad.title': 'Endpoint Security, Local LAPS & AD Management',
  'secad.subtitle':
    'Local account & LAPS vaulting, BitLocker encryption & AD key escrow, and Active Directory directory operations',
  'monitor.title': 'Inventory & Monitoring',
  'monitor.subtitle':
    'Hardware/software asset discovery, live resource telemetry, alerting rules, and automated remediation',
  'authgov.title': 'OIDC, RBAC & Governance',
  'authgov.subtitle':
    'OIDC/SSO identity providers, local break-glass accounts, two-person script approvals, and immutable audit trail',
  'docs.title': 'Console Documentation',
  'docs.subtitle':
    'How every tab, sub-tab, security control, and underlying API/agent module works inside the RMM console',
  'docs.global_chrome.title': 'Global Chrome & Trust Boundaries',
} as const;

export type TranslationKey = keyof typeof en;
