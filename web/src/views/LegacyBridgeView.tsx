import { useEffect, useRef } from 'react';
import type { ViewId } from '../api/types';
import { useConsole } from '../context/ConsoleContext';

/**
 * Seamless chromeless IBM Carbon bridge for specialist views pending
 * native @carbon/react migration (Phases 2.3–2.4 in docs/design/branding-carbon.md).
 * Keeps 100% of existing console features working inside the Carbon UIShell
 * while automatically synchronizing g10/g100 color mode.
 */
export function LegacyBridgeView({ view }: { view: ViewId }) {
  const { mode } = useConsole();
  const iframeRef = useRef<HTMLIFrameElement | null>(null);

  useEffect(() => {
    const win = iframeRef.current?.contentWindow;
    if (win) {
      win.postMessage({ type: 'rmm:set-mode', mode }, window.location.origin);
    }
  }, [mode]);

  return (
    <iframe
      ref={iframeRef}
      key={view}
      title={`RMM Console — ${view}`}
      className="rmm-legacy-frame"
      src={`/legacy?view=${encodeURIComponent(view)}&embed=1&mode=${encodeURIComponent(mode)}`}
    />
  );
}
