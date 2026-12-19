import React from 'react';
import { Button } from '@carbon/react';
import { Copy } from '@carbon/icons-react';

function renderWithMacros(text: string, baseClass: string, keyPrefix: string): React.ReactNode[] {
  const nodes: React.ReactNode[] = [];
  const re = /\{\{[^}]+\}\}/g;
  let last = 0;
  let m: RegExpExecArray | null;
  let idx = 0;
  while ((m = re.exec(text)) !== null) {
    if (m.index > last) {
      nodes.push(
        <span key={`${keyPrefix}-t-${idx++}`} className={baseClass}>
          {text.slice(last, m.index)}
        </span>,
      );
    }
    nodes.push(
      <span key={`${keyPrefix}-m-${idx++}`} className="rmm-yaml-macro">
        {m[0]}
      </span>,
    );
    last = m.index + m[0].length;
  }
  if (last < text.length) {
    nodes.push(
      <span key={`${keyPrefix}-end`} className={baseClass}>
        {text.slice(last)}
      </span>,
    );
  }
  return nodes;
}

function splitInlineComment(value: string): { code: string; comment: string } {
  let quote: '"' | "'" | null = null;
  for (let i = 0; i < value.length; i++) {
    const ch = value[i];
    if (quote) {
      if (quote === '"' && ch === '\\') {
        i++;
        continue;
      }
      if (ch === quote) {
        if (quote === "'" && value[i + 1] === "'") {
          i++;
          continue;
        }
        quote = null;
      }
    } else {
      if (ch === '"' || ch === "'") {
        quote = ch;
      } else if (ch === '#' && (i === 0 || /\s/.test(value[i - 1]))) {
        return { code: value.slice(0, i), comment: value.slice(i) };
      }
    }
  }
  return { code: value, comment: '' };
}

function renderScalar(val: string, keyPrefix: string): React.ReactNode {
  const leadMatch = val.match(/^(\s*)/);
  const trailMatch = val.match(/(\s*)$/);
  const lead = leadMatch ? leadMatch[1] : '';
  const core = val.trim();
  const trail = core.length > 0 && trailMatch ? trailMatch[1] : '';

  if (!core) return val;

  // Flow array e.g. [0, 3010] or ["1", ""]
  if (core.startsWith('[') && core.endsWith(']')) {
    const inner = core.slice(1, -1);
    const items = inner.split(/(\s*,\s*)/);
    return (
      <>
        {lead}
        <span className="rmm-yaml-punct">[</span>
        {items.map((part, i) => {
          if (/^\s*,\s*$/.test(part)) {
            return (
              <span key={`${keyPrefix}-c-${i}`} className="rmm-yaml-punct">
                {part}
              </span>
            );
          }
          return <React.Fragment key={`${keyPrefix}-i-${i}`}>{renderScalar(part, `${keyPrefix}-i-${i}`)}</React.Fragment>;
        })}
        <span className="rmm-yaml-punct">]</span>
        {trail}
      </>
    );
  }

  // Quoted string
  if ((core.startsWith('"') && core.endsWith('"') && core.length >= 2) ||
      (core.startsWith("'") && core.endsWith("'") && core.length >= 2)) {
    return (
      <>
        {lead}
        {renderWithMacros(core, 'rmm-yaml-string', `${keyPrefix}-qs`)}
        {trail}
      </>
    );
  }

  // Booleans / null
  if (/^(true|false|null|~|yes|no)$/i.test(core)) {
    return (
      <>
        {lead}
        <span className="rmm-yaml-bool">{core}</span>
        {trail}
      </>
    );
  }

  // Numeric
  if (/^-?\d+(?:\.\d+)?$/.test(core)) {
    return (
      <>
        {lead}
        <span className="rmm-yaml-number">{core}</span>
        {trail}
      </>
    );
  }

  // Plain string (highlight embedded {{macros}} and paths)
  return (
    <>
      {lead}
      {renderWithMacros(core, 'rmm-yaml-string', `${keyPrefix}-ps`)}
      {trail}
    </>
  );
}

export function highlightYamlLine(line: string, lineIndex: number): React.ReactNode {
  const kp = `l${lineIndex}`;
  if (line.length === 0) return ' ';

  // Pure comment line
  const commentOnly = line.match(/^(\s*)(#.*)$/);
  if (commentOnly) {
    return (
      <>
        {commentOnly[1]}
        <span className="rmm-yaml-comment">{commentOnly[2]}</span>
      </>
    );
  }

  // List item with key: value  e.g. "  - key: SERVER"
  const listKeyMatch = line.match(/^(\s*)(-)(\s+)([A-Za-z_][A-Za-z0-9_.-]*)(:)([\s\S]*)$/);
  if (listKeyMatch) {
    const [, indent, dash, sp, key, colon, rest] = listKeyMatch;
    const { code, comment } = splitInlineComment(rest);
    return (
      <>
        {indent}
        <span className="rmm-yaml-punct">{dash}</span>
        {sp}
        <span className="rmm-yaml-key">{key}</span>
        <span className="rmm-yaml-punct">{colon}</span>
        {renderScalar(code, `${kp}-lv`)}
        {comment && <span className="rmm-yaml-comment">{comment}</span>}
      </>
    );
  }

  // Plain list item  e.g. "  - /VERYSILENT"
  const listItemMatch = line.match(/^(\s*)(-)(\s+)([\s\S]*)$/);
  if (listItemMatch) {
    const [, indent, dash, sp, rest] = listItemMatch;
    const { code, comment } = splitInlineComment(rest);
    return (
      <>
        {indent}
        <span className="rmm-yaml-punct">{dash}</span>
        {sp}
        {renderScalar(code, `${kp}-li`)}
        {comment && <span className="rmm-yaml-comment">{comment}</span>}
      </>
    );
  }

  // Mapping key: value  e.g. "extends: msi"
  const keyMatch = line.match(/^(\s*)([A-Za-z_][A-Za-z0-9_.-]*)(:)([\s\S]*)$/);
  if (keyMatch) {
    const [, indent, key, colon, rest] = keyMatch;
    const { code, comment } = splitInlineComment(rest);
    return (
      <>
        {indent}
        <span className="rmm-yaml-key">{key}</span>
        <span className="rmm-yaml-punct">{colon}</span>
        {renderScalar(code, `${kp}-kv`)}
        {comment && <span className="rmm-yaml-comment">{comment}</span>}
      </>
    );
  }

  // Fallback (continuation or malformed line)
  const { code, comment } = splitInlineComment(line);
  return (
    <>
      {renderWithMacros(code, 'rmm-yaml-plain', `${kp}-raw`)}
      {comment && <span className="rmm-yaml-comment">{comment}</span>}
    </>
  );
}

export function YamlHighlightedText({ code }: { code: string }) {
  const lines = code.split('\n');
  return (
    <>
      {lines.map((line, i) => (
        <React.Fragment key={i}>
          {highlightYamlLine(line, i)}
          {i < lines.length - 1 ? '\n' : ''}
        </React.Fragment>
      ))}
    </>
  );
}

export function YamlCodeBlock({
  code,
  label = 'YAML',
  onCopy,
}: {
  code: string;
  label?: string;
  onCopy?: () => void;
}) {
  return (
    <div className="rmm-yaml-codeblock">
      <div className="rmm-yaml-codeblock-bar">
        <span className="rmm-mono">{label}</span>
        {onCopy && (
          <Button kind="ghost" size="sm" renderIcon={Copy} onClick={onCopy}>
            Copy YAML
          </Button>
        )}
      </div>
      <pre>
        <code>
          <YamlHighlightedText code={code} />
        </code>
      </pre>
    </div>
  );
}
