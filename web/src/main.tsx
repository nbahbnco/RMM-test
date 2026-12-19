import React from 'react';
import ReactDOM from 'react-dom/client';
import '@ibm/plex-sans/css/ibm-plex-sans-default.min.css';
import '@ibm/plex-mono/css/ibm-plex-mono-default.min.css';
import './styles/intel-one-mono.css';
import './styles/font-cascadia-mono.css';
import './styles/font-inconsolata.css';
import './styles/font-jetbrains-mono.css';
import '@carbon/styles/css/styles.min.css';
import '@xterm/xterm/css/xterm.css';
import './styles/app.css';
import { applyMonoFont } from './monoFonts';
import { App } from './App';

// Apply the persisted monospace font choice before first paint.
applyMonoFont();

ReactDOM.createRoot(document.getElementById('root')!).render(
  <React.StrictMode>
    <App />
  </React.StrictMode>,
);
