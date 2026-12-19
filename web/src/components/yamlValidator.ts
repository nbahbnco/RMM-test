export type YamlSeverity = 'error' | 'warning';

export interface YamlDiagnostic {
  line: number; // 1-based
  severity: YamlSeverity;
  message: string;
}

export interface YamlCompletionItem {
  label: string;
  insertText: string;
  detail: string;
  kind: 'key' | 'value' | 'macro' | 'template';
}

const SLUG_RE = /^[a-z0-9][a-z0-9_-]{0,63}$/;

export const TOP_LEVEL_KEYS: { key: string; detail: string; snippet: string }[] = [
  { key: 'slug', detail: 'Unique lowercase template ID (required)', snippet: 'slug: ' },
  { key: 'kind', detail: 'package (default) | installer', snippet: 'kind: package' },
  { key: 'extends', detail: 'Inherit from base installer/template', snippet: 'extends: ' },
  { key: 'name', detail: 'Display name in Catalog (required)', snippet: 'name: ' },
  { key: 'version', detail: 'Default version string', snippet: 'version: "1.0.0"' },
  { key: 'category', detail: 'Catalog category label', snippet: 'category: Utilities' },
  { key: 'description', detail: 'Short summary for operators', snippet: 'description: ' },
  { key: 'installer_type', detail: 'msi | exe | zip | winget | msix | jar | clickonce', snippet: 'installer_type: ' },
  { key: 'download_url', detail: 'Direct HTTPS installer URL', snippet: 'download_url: https://' },
  { key: 'filename', detail: 'Saved installer filename', snippet: 'filename: ' },
  { key: 'winget_id', detail: 'Microsoft WinGet package ID', snippet: 'winget_id: ' },
  { key: 'silent_args', detail: 'List of unattended CLI flags', snippet: 'silent_args:\n  - ' },
  { key: 'replace_silent_args', detail: 'Replace parent silent_args (bool)', snippet: 'replace_silent_args: true' },
  { key: 'success_exit_codes', detail: 'Exit codes treated as success', snippet: 'success_exit_codes: [0, 3010]' },
  { key: 'timeout_seconds', detail: 'Max install duration in seconds', snippet: 'timeout_seconds: 600' },
  {
    key: 'detection_rule',
    detail: 'Installed check before/after deploy',
    snippet: 'detection_rule:\n  type: registry_uninstall\n  display_name_contains: ',
  },
  {
    key: 'parameters',
    detail: 'User-configurable deploy modal fields',
    snippet: 'parameters:\n  - key: \n    label: \n    default: ""\n    arg_format: ""\n    omit_if_empty: true',
  },
  { key: 'exclude_parameters', detail: 'Hide inherited parameter keys', snippet: 'exclude_parameters:\n  - ' },
  {
    key: 'upstream',
    detail: 'Auto-discover latest upstream version',
    snippet: 'upstream:\n  provider: github_release\n  repo: \n  asset_pattern: "*.msi"',
  },
];

const KNOWN_TOP_KEYS = new Set(TOP_LEVEL_KEYS.map((k) => k.key));

const UPSTREAM_KEYS: { key: string; detail: string; snippet: string }[] = [
  { key: 'provider', detail: 'github_release | web_regex | json_api | winget | auto_url', snippet: 'provider: ' },
  { key: 'repo', detail: 'GitHub owner/repo', snippet: 'repo: ' },
  { key: 'asset_pattern', detail: 'Case-insensitive glob e.g. *-x64.msi', snippet: 'asset_pattern: "*.msi"' },
  { key: 'tag_prefix', detail: 'Optional tag prefix e.g. v', snippet: 'tag_prefix: "v"' },
  { key: 'check_url', detail: 'URL queried for web_regex / json_api / auto_url', snippet: 'check_url: https://' },
  { key: 'version_regex', detail: 'Go regex with capture group 1', snippet: "version_regex: '(\\d+\\.\\d+\\.\\d+)'" },
  { key: 'json_path', detail: 'Dot path to version in JSON response', snippet: 'json_path: ' },
  { key: 'url_json_path', detail: 'Optional dot path to download URL in JSON', snippet: 'url_json_path: ' },
  { key: 'latest_download_url', detail: 'Optional override URL for latest', snippet: 'latest_download_url: https://' },
  { key: 'download_url_template', detail: 'URL with {{version}} macros', snippet: 'download_url_template: https://' },
  { key: 'filename_template', detail: 'Filename with {{version}} macros', snippet: 'filename_template: ' },
];

const DETECTION_KEYS: { key: string; detail: string; snippet: string }[] = [
  { key: 'type', detail: 'registry_uninstall | msi_product_code | file_exists', snippet: 'type: ' },
  { key: 'display_name_contains', detail: 'Substring match in Uninstall DisplayName', snippet: 'display_name_contains: ' },
  { key: 'exact_version', detail: 'Require exact DisplayVersion match', snippet: 'exact_version: ""' },
  { key: 'product_code', detail: 'MSI ProductCode GUID', snippet: 'product_code: "{GUID}"' },
  { key: 'file_path', detail: 'Absolute path to file on endpoint', snippet: 'file_path: \'C:\\Program Files\\App\\app.exe\'' },
];

const PARAM_KEYS: { key: string; detail: string; snippet: string }[] = [
  { key: 'key', detail: 'Parameter identifier', snippet: 'key: ' },
  { key: 'label', detail: 'Label shown in Deploy modal', snippet: 'label: ' },
  { key: 'description', detail: 'Helper text shown below field', snippet: 'description: ' },
  { key: 'default', detail: 'Default value (supports {{device.*}})', snippet: 'default: ""' },
  { key: 'required', detail: 'true | false', snippet: 'required: true' },
  { key: 'options', detail: 'Allowed dropdown values list', snippet: 'options: ["1", "0"]' },
  { key: 'arg_format', detail: 'CLI format using {{value}}', snippet: 'arg_format: "KEY={{value}}"' },
  { key: 'omit_if_empty', detail: 'Skip flag when value is empty', snippet: 'omit_if_empty: true' },
];

const VALID_KINDS = ['package', 'installer'];
const VALID_INSTALLER_TYPES = ['msi', 'exe', 'zip', 'winget', 'msix', 'jar', 'clickonce'];
const VALID_UPSTREAM_PROVIDERS = ['github_release', 'web_regex', 'json_api', 'winget', 'auto_url'];
const VALID_DETECTION_TYPES = ['registry_uninstall', 'msi_product_code', 'file_exists'];

export const BUILTIN_MACROS: { macro: string; detail: string }[] = [
  { macro: '{{device.hostname}}', detail: 'Endpoint computer hostname' },
  { macro: '{{device.id}}', detail: 'Unique agent ID' },
  { macro: '{{device.os}}', detail: 'Endpoint OS (e.g. windows)' },
  { macro: '{{device.arch}}', detail: 'CPU arch (e.g. amd64)' },
  { macro: '{{device.org_id}}', detail: 'Organization ID' },
  { macro: '{{device.org_name}}', detail: 'Organization name' },
  { macro: '{{device.groups}}', detail: 'Global computer groups' },
  { macro: '{{device.org_groups}}', detail: 'Organization groups' },
  { macro: '{{value}}', detail: 'Parameter value (in arg_format)' },
  { macro: '{{version}}', detail: 'Resolved upstream version' },
  { macro: '{{version_major_minor}}', detail: 'Major.minor version (e.g. 7.0)' },
  { macro: '{{version_compact}}', detail: 'Digits without dots (e.g. 7032)' },
  { macro: '{{version_underscores}}', detail: 'Dots as underscores (e.g. 7_0_32)' },
];

const VALID_MACRO_SET = new Set(BUILTIN_MACROS.map((m) => m.macro));

function levenshtein(a: string, b: string): number {
  const dp: number[][] = Array.from({ length: a.length + 1 }, () => Array(b.length + 1).fill(0));
  for (let i = 0; i <= a.length; i++) dp[i][0] = i;
  for (let j = 0; j <= b.length; j++) dp[0][j] = j;
  for (let i = 1; i <= a.length; i++) {
    for (let j = 1; j <= b.length; j++) {
      dp[i][j] = Math.min(
        dp[i - 1][j] + 1,
        dp[i][j - 1] + 1,
        dp[i - 1][j - 1] + (a[i - 1] === b[j - 1] ? 0 : 1),
      );
    }
  }
  return dp[a.length][b.length];
}

function closestKey(target: string, candidates: Iterable<string>): string | null {
  let best: string | null = null;
  let bestDist = 3;
  for (const c of candidates) {
    const d = levenshtein(target, c);
    if (d < bestDist) {
      bestDist = d;
      best = c;
    }
  }
  return best;
}

function stripQuotes(s: string): string {
  const t = s.trim();
  if ((t.startsWith('"') && t.endsWith('"') && t.length >= 2) ||
      (t.startsWith("'") && t.endsWith("'") && t.length >= 2)) {
    return t.slice(1, -1);
  }
  return t;
}

function checkQuoteAndBracketBalance(raw: string): { quoteErr?: string; bracketErr?: string } {
  let quote: '"' | "'" | null = null;
  let bracketDepth = 0;
  for (let i = 0; i < raw.length; i++) {
    const ch = raw[i];
    if (quote) {
      if (quote === '"' && ch === '\\') {
        i++;
        continue;
      }
      if (ch === quote) {
        if (quote === "'" && raw[i + 1] === "'") {
          i++;
          continue;
        }
        quote = null;
      }
    } else {
      if (ch === '#' && (i === 0 || /\s/.test(raw[i - 1]))) {
        break;
      }
      if (ch === '"' || ch === "'") quote = ch;
      else if (ch === '[') bracketDepth++;
      else if (ch === ']') bracketDepth--;
    }
  }
  return {
    quoteErr: quote ? `Unclosed ${quote === '"' ? 'double' : 'single'} quote` : undefined,
    bracketErr: bracketDepth > 0 ? 'Unclosed "[" array bracket' : bracketDepth < 0 ? 'Unexpected "]" bracket' : undefined,
  };
}

export function validateYamlTemplate(yamlText: string, knownSlugs: string[]): YamlDiagnostic[] {
  const diags: YamlDiagnostic[] = [];
  const lines = yamlText.split('\n');
  const seenTopKeys = new Map<string, number>();
  const topValues = new Map<string, string>();
  const slugSet = new Set(knownSlugs);

  let currentSection = '';

  lines.forEach((rawLine, idx) => {
    const lineNum = idx + 1;

    if (/^\s*\t/.test(rawLine)) {
      diags.push({
        line: lineNum,
        severity: 'error',
        message: 'YAML forbids tab characters for indentation; use spaces instead.',
      });
    }

    const trimmed = rawLine.trim();
    if (!trimmed || trimmed.startsWith('#')) return;

    const { quoteErr, bracketErr } = checkQuoteAndBracketBalance(rawLine);
    if (quoteErr) diags.push({ line: lineNum, severity: 'error', message: quoteErr });
    if (bracketErr) diags.push({ line: lineNum, severity: 'error', message: bracketErr });

    // Warn on unescaped Windows backslash in double quotes
    const dqMatch = rawLine.match(/"([^"]*)"/);
    if (dqMatch && /\\([^\\"'nrt0abefvxuU\/ ])/.test(dqMatch[1])) {
      diags.push({
        line: lineNum,
        severity: 'warning',
        message: 'Unescaped backslash inside double quotes. Escape as \\\\ or use single quotes for Windows paths.',
      });
    }

    // Warn on unknown {{macros}}
    const macroMatches = rawLine.match(/\{\{[^}]+\}\}/g);
    if (macroMatches) {
      for (const m of macroMatches) {
        if (!VALID_MACRO_SET.has(m)) {
          diags.push({ line: lineNum, severity: 'warning', message: `Unknown macro ${m}.` });
        }
      }
    }

    const indent = rawLine.match(/^(\s*)/)?.[1].length ?? 0;

    // Top-level mapping line
    if (indent === 0) {
      const m = rawLine.match(/^([A-Za-z_][A-Za-z0-9_.-]*)\s*:(.*)$/);
      if (!m) {
        diags.push({ line: lineNum, severity: 'error', message: 'Expected a top-level "key: value" mapping.' });
        return;
      }
      const key = m[1];
      const valRaw = m[2].replace(/\s+#.*$/, '').trim();
      const val = stripQuotes(valRaw);
      currentSection = key;

      if (seenTopKeys.has(key)) {
        diags.push({
          line: lineNum,
          severity: 'error',
          message: `Duplicate top-level key "${key}" (first defined on line ${seenTopKeys.get(key)}).`,
        });
      } else {
        seenTopKeys.set(key, lineNum);
        topValues.set(key, val);
      }

      if (!KNOWN_TOP_KEYS.has(key)) {
        const hint = closestKey(key, KNOWN_TOP_KEYS);
        diags.push({
          line: lineNum,
          severity: 'warning',
          message: hint ? `Unknown field "${key}". Did you mean "${hint}"?` : `Unknown top-level field "${key}".`,
        });
      }

      if (key === 'slug' && val && !SLUG_RE.test(val)) {
        diags.push({
          line: lineNum,
          severity: 'error',
          message: 'Slug must be lowercase letters, digits, hyphens, or underscores (max 64 chars).',
        });
      }
      if (key === 'kind' && val && !VALID_KINDS.includes(val)) {
        diags.push({
          line: lineNum,
          severity: 'error',
          message: `Invalid kind "${val}". Expected: ${VALID_KINDS.join(' | ')}.`,
        });
      }
      if (key === 'extends' && val && slugSet.size > 0 && !slugSet.has(val)) {
        diags.push({
          line: lineNum,
          severity: 'warning',
          message: `Parent template "${val}" not found in loaded catalog.`,
        });
      }
      if (key === 'installer_type' && val && !VALID_INSTALLER_TYPES.includes(val)) {
        diags.push({
          line: lineNum,
          severity: 'error',
          message: `Invalid installer_type "${val}". Expected: ${VALID_INSTALLER_TYPES.join(' | ')}.`,
        });
      }
      if (key === 'timeout_seconds' && val && (!/^\d+$/.test(val) || Number(val) <= 0)) {
        diags.push({
          line: lineNum,
          severity: 'error',
          message: 'timeout_seconds must be a positive integer.',
        });
      }
      if (key === 'success_exit_codes' && valRaw && !/^\[[\d,\s]*\]$/.test(valRaw)) {
        diags.push({
          line: lineNum,
          severity: 'error',
          message: 'success_exit_codes should be a list of integers, e.g. [0, 3010].',
        });
      }
      return;
    }

    // Nested mapping line validation for known sections
    if (indent > 0 && !trimmed.startsWith('-')) {
      const m = trimmed.match(/^([A-Za-z_][A-Za-z0-9_.-]*)\s*:(.*)$/);
      if (!m) {
        if (currentSection !== 'description') {
          diags.push({ line: lineNum, severity: 'warning', message: 'Expected "key: value" or "- item".' });
        }
        return;
      }
      const subKey = m[1];
      const subVal = stripQuotes(m[2].replace(/\s+#.*$/, '').trim());

      if (currentSection === 'upstream') {
        const valid = new Set(UPSTREAM_KEYS.map((k) => k.key));
        if (!valid.has(subKey)) {
          diags.push({ line: lineNum, severity: 'warning', message: `Unknown upstream field "${subKey}".` });
        }
        if (subKey === 'provider' && subVal && !VALID_UPSTREAM_PROVIDERS.includes(subVal)) {
          diags.push({
            line: lineNum,
            severity: 'error',
            message: `Invalid upstream.provider "${subVal}". Expected: ${VALID_UPSTREAM_PROVIDERS.join(' | ')}.`,
          });
        }
      } else if (currentSection === 'detection_rule') {
        const valid = new Set(DETECTION_KEYS.map((k) => k.key));
        if (!valid.has(subKey)) {
          diags.push({ line: lineNum, severity: 'warning', message: `Unknown detection_rule field "${subKey}".` });
        }
        if (subKey === 'type' && subVal && !VALID_DETECTION_TYPES.includes(subVal)) {
          diags.push({
            line: lineNum,
            severity: 'error',
            message: `Invalid detection_rule.type "${subVal}". Expected: ${VALID_DETECTION_TYPES.join(' | ')}.`,
          });
        }
      }
    }
  });

  // Required top-level checks
  if (!topValues.get('slug')) {
    diags.push({ line: 1, severity: 'error', message: 'Missing required field "slug".' });
  }
  if (!topValues.get('name')) {
    diags.push({ line: 1, severity: 'error', message: 'Missing required field "name".' });
  }
  const kind = topValues.get('kind') || 'package';
  if (kind === 'package' && !topValues.get('download_url') && !topValues.get('winget_id')) {
    diags.push({
      line: 1,
      severity: 'warning',
      message: 'Package templates normally specify either "download_url" or "winget_id".',
    });
  }

  return diags.sort((a, b) => a.line - b.line || (a.severity === 'error' ? -1 : 1));
}

function detectSectionAtLine(lines: string[], cursorLineIdx: number): string {
  for (let i = cursorLineIdx - 1; i >= 0; i--) {
    const ln = lines[i];
    if (!ln.trim() || ln.trim().startsWith('#')) continue;
    const indent = ln.match(/^(\s*)/)?.[1].length ?? 0;
    if (indent === 0) {
      const m = ln.match(/^([A-Za-z_][A-Za-z0-9_.-]*)\s*:/);
      if (m) return m[1];
    }
  }
  return '';
}

export function getYamlCompletions(
  yamlText: string,
  cursorPos: number,
  knownTemplates: { slug: string; name: string; kind: string }[],
): { items: YamlCompletionItem[]; replaceStart: number; replaceEnd: number } {
  const before = yamlText.slice(0, cursorPos);
  const lines = before.split('\n');
  const lineIdx = lines.length - 1;
  const currentLine = lines[lineIdx];

  // 1. Triggered on {{ macro
  const macroMatch = currentLine.match(/(\{\{[A-Za-z0-9_.]*)$/);
  if (macroMatch) {
    const prefix = macroMatch[1].toLowerCase();
    const items = BUILTIN_MACROS.filter((m) => m.macro.toLowerCase().includes(prefix.slice(2)))
      .map((m) => ({ label: m.macro, insertText: m.macro, detail: m.detail, kind: 'macro' as const }));
    return { items, replaceStart: cursorPos - macroMatch[1].length, replaceEnd: cursorPos };
  }

  const indent = currentLine.match(/^(\s*)/)?.[1].length ?? 0;
  const section = detectSectionAtLine(yamlText.split('\n'), lineIdx);

  // 2. Completing a value after "key: "
  const valMatch = currentLine.match(/^\s*(?:-\s*)?([A-Za-z_][A-Za-z0-9_.-]*)\s*:\s*([A-Za-z0-9_.-]*)$/);
  if (valMatch) {
    const key = valMatch[1];
    const partial = valMatch[2].toLowerCase();
    const start = cursorPos - valMatch[2].length;
    let pool: YamlCompletionItem[] = [];

    if (key === 'extends') {
      pool = knownTemplates
        .filter((t) => t.kind === 'installer' || t.slug !== partial)
        .sort((a, b) => (a.kind === 'installer' ? -1 : 1) - (b.kind === 'installer' ? -1 : 1) || a.slug.localeCompare(b.slug))
        .map((t) => ({ label: t.slug, insertText: t.slug, detail: `${t.kind} — ${t.name}`, kind: 'template' }));
    } else if (key === 'kind') {
      pool = VALID_KINDS.map((v) => ({ label: v, insertText: v, detail: 'Template kind', kind: 'value' }));
    } else if (key === 'installer_type') {
      pool = VALID_INSTALLER_TYPES.map((v) => ({ label: v, insertText: v, detail: 'Installer engine', kind: 'value' }));
    } else if (key === 'provider' && section === 'upstream') {
      pool = VALID_UPSTREAM_PROVIDERS.map((v) => ({ label: v, insertText: v, detail: 'Upstream discovery provider', kind: 'value' }));
    } else if (key === 'type' && section === 'detection_rule') {
      pool = VALID_DETECTION_TYPES.map((v) => ({ label: v, insertText: v, detail: 'Detection check strategy', kind: 'value' }));
    } else if (key === 'required' || key === 'omit_if_empty' || key === 'replace_silent_args') {
      pool = ['true', 'false'].map((v) => ({ label: v, insertText: v, detail: 'Boolean', kind: 'value' }));
    }

    const items = pool.filter((i) => i.label.toLowerCase().includes(partial));
    return { items, replaceStart: start, replaceEnd: cursorPos };
  }

  // 3. Top-level key completion
  if (indent === 0) {
    const keyPart = currentLine.match(/^([A-Za-z_][A-Za-z0-9_.-]*)?$/);
    if (keyPart) {
      const partial = (keyPart[1] || '').toLowerCase();
      const items = TOP_LEVEL_KEYS.filter((k) => k.key.toLowerCase().includes(partial)).map((k) => ({
        label: k.key,
        insertText: k.snippet,
        detail: k.detail,
        kind: 'key' as const,
      }));
      return { items, replaceStart: cursorPos - partial.length, replaceEnd: cursorPos };
    }
  }

  // 4. Nested section key completion
  const nestedKeyMatch = currentLine.match(/^\s*(?:-\s*)?([A-Za-z_][A-Za-z0-9_.-]*)?$/);
  if (indent > 0 && nestedKeyMatch) {
    const partial = (nestedKeyMatch[1] || '').toLowerCase();
    const defs =
      section === 'upstream'
        ? UPSTREAM_KEYS
        : section === 'detection_rule'
          ? DETECTION_KEYS
          : section === 'parameters'
            ? PARAM_KEYS
            : [];
    const items = defs
      .filter((k) => k.key.toLowerCase().includes(partial))
      .map((k) => ({ label: k.key, insertText: k.snippet, detail: k.detail, kind: 'key' as const }));
    return { items, replaceStart: cursorPos - partial.length, replaceEnd: cursorPos };
  }

  return { items: [], replaceStart: cursorPos, replaceEnd: cursorPos };
}
