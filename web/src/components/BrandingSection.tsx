import { useEffect, useRef, useState } from 'react';
import { Button, Stack, Tag, TextInput, Tile } from '@carbon/react';
import { Reset, Save, TrashCan, Upload } from '@carbon/icons-react';
import { apiJSON } from '../api/client';
import type { UIBranding } from '../api/types';
import { useConsole } from '../context/ConsoleContext';
import { useI18n } from '../i18n';
import { contrastText, DEFAULT_BRANDING, isValidHex } from './brandingTheme';

function ColorField({
  id,
  label,
  value,
  onChange,
}: {
  id: string;
  label: string;
  value: string;
  onChange: (next: string) => void;
}) {
  const valid = isValidHex(value);
  return (
    <div style={{ display: 'flex', alignItems: 'flex-end', gap: '0.5rem' }}>
      <input
        type="color"
        aria-label={`${label} picker`}
        value={valid ? value : '#000000'}
        onChange={(e) => onChange(e.target.value)}
        style={{
          width: '2.5rem',
          height: '2.5rem',
          padding: '2px',
          border: '1px solid var(--cds-border-strong-01)',
          background: 'var(--cds-field-01)',
          cursor: 'pointer',
          flexShrink: 0,
        }}
      />
      <div style={{ flex: 1 }}>
        <TextInput
          id={id}
          labelText={label}
          value={value}
          invalid={!valid}
          invalidText="Use #RRGGBB hex format"
          onChange={(e) => onChange(e.target.value)}
          className="rmm-mono"
        />
      </div>
    </div>
  );
}

export function BrandingSection() {
  const { t } = useI18n();
  const { branding, setBranding, notify } = useConsole();

  const [lightPrimary, setLightPrimary] = useState(branding.light_primary);
  const [lightSecondary, setLightSecondary] = useState(branding.light_secondary);
  const [darkPrimary, setDarkPrimary] = useState(branding.dark_primary);
  const [darkSecondary, setDarkSecondary] = useState(branding.dark_secondary);
  const [busy, setBusy] = useState(false);

  const iconInputRef = useRef<HTMLInputElement | null>(null);
  const favInputRef = useRef<HTMLInputElement | null>(null);

  useEffect(() => {
    setLightPrimary(branding.light_primary);
    setLightSecondary(branding.light_secondary);
    setDarkPrimary(branding.dark_primary);
    setDarkSecondary(branding.dark_secondary);
  }, [branding]);

  const colorsValid =
    isValidHex(lightPrimary) &&
    isValidHex(lightSecondary) &&
    isValidHex(darkPrimary) &&
    isValidHex(darkSecondary);

  const handleSaveColors = async () => {
    if (!colorsValid) {
      notify('warning', t('settings.branding.invalid_hex'), t('settings.branding.invalid_hex_detail'));
      return;
    }
    setBusy(true);
    try {
      const updated = await apiJSON<UIBranding>('/api/v1/ui/branding', {
        method: 'POST',
        body: JSON.stringify({
          light_primary: lightPrimary,
          light_secondary: lightSecondary,
          dark_primary: darkPrimary,
          dark_secondary: darkSecondary,
        }),
      });
      setBranding(updated);
      notify('success', t('settings.branding.notify_saved'), 'Applied live across Light (g10) and Dark (g100) modes.');
    } catch (ex) {
      notify('error', t('settings.branding.notify_save_failed'), ex instanceof Error ? ex.message : String(ex));
    } finally {
      setBusy(false);
    }
  };

  const handleResetColors = async () => {
    setBusy(true);
    try {
      const updated = await apiJSON<UIBranding>('/api/v1/ui/branding', {
        method: 'POST',
        body: JSON.stringify({ reset: true }),
      });
      setBranding(updated);
      notify('success', t('settings.branding.reset'), t('settings.branding.reset_detail'));
    } catch (ex) {
      notify('error', t('settings.branding.notify_reset_failed'), ex instanceof Error ? ex.message : String(ex));
    } finally {
      setBusy(false);
    }
  };

  const handleUploadAsset = async (kind: 'icon' | 'favicon', file: File | null) => {
    if (!file) return;
    if (file.size > 512 * 1024) {
      notify('warning', t('settings.branding.notify_file_too_large'), t('settings.branding.file_too_large_detail'));
      return;
    }
    const fd = new FormData();
    fd.append('file', file);
    setBusy(true);
    try {
      const updated = await apiJSON<UIBranding>(`/api/v1/ui/branding/${kind}`, {
        method: 'POST',
        body: fd,
      });
      setBranding(updated);
      notify(
        'success',
        kind === 'icon' ? 'Brand icon uploaded' : 'Favicon uploaded',
        'Updated immediately across the console.',
      );
    } catch (ex) {
      notify('error', `Failed to upload ${kind}`, ex instanceof Error ? ex.message : String(ex));
    } finally {
      setBusy(false);
      if (kind === 'icon' && iconInputRef.current) iconInputRef.current.value = '';
      if (kind === 'favicon' && favInputRef.current) favInputRef.current.value = '';
    }
  };

  const handleDeleteAsset = async (kind: 'icon' | 'favicon') => {
    setBusy(true);
    try {
      const updated = await apiJSON<UIBranding>(`/api/v1/ui/branding/${kind}`, {
        method: 'DELETE',
      });
      setBranding(updated);
      notify('info', kind === 'icon' ? 'Brand icon removed' : 'Favicon removed');
    } catch (ex) {
      notify('error', `Failed to remove ${kind}`, ex instanceof Error ? ex.message : String(ex));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Tile data-testid="branding-section">
      <Stack gap={5}>
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: '0.5rem' }}>
          <div>
            <h2 className="rmm-section-title" style={{ margin: 0 }}>
              Branding &amp; Custom Theme
            </h2>
            <p style={{ margin: '0.25rem 0 0', fontSize: '0.8125rem', color: 'var(--cds-text-secondary)' }}>
              {t('settings.branding.section_hint')}
            </p>
          </div>
          <Tag size="sm" type="blue">
            Global · Pre-login
          </Tag>
        </div>

        {/* Icon & Favicon Upload Row */}
        <div className="rmm-grid-2">
          <div style={{ border: '1px solid var(--cds-border-subtle-01)', padding: '0.85rem', background: 'var(--cds-layer-02)' }}>
            <Stack gap={3}>
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                <strong>{t('settings.branding.icon')}</strong>
                <Tag size="sm" type={branding.has_icon ? 'green' : 'cool-gray'}>
                  {branding.has_icon ? 'Custom' : 'None'}
                </Tag>
              </div>
              <div className="rmm-row" style={{ gap: '0.75rem' }}>
                <div
                  style={{
                    width: '44px',
                    height: '44px',
                    display: 'flex',
                    alignItems: 'center',
                    justifyContent: 'center',
                    background: '#f4f4f4',
                    border: '1px solid #c6c6c6',
                  }}
                  title={t('settings.branding.preview_light')}
                >
                  {branding.has_icon && branding.icon_url ? (
                    <img src={branding.icon_url} alt="Brand icon light" style={{ maxWidth: '30px', maxHeight: '30px', objectFit: 'contain' }} />
                  ) : (
                    <span style={{ fontSize: '0.65rem', color: '#6f6f6f' }}>—</span>
                  )}
                </div>
                <div
                  style={{
                    width: '44px',
                    height: '44px',
                    display: 'flex',
                    alignItems: 'center',
                    justifyContent: 'center',
                    background: '#161616',
                    border: '1px solid #393939',
                  }}
                  title={t('settings.branding.preview_dark')}
                >
                  {branding.has_icon && branding.icon_url ? (
                    <img src={branding.icon_url} alt="Brand icon dark" style={{ maxWidth: '30px', maxHeight: '30px', objectFit: 'contain' }} />
                  ) : (
                    <span style={{ fontSize: '0.65rem', color: '#8d8d8d' }}>—</span>
                  )}
                </div>
                <input
                  ref={iconInputRef}
                  type="file"
                  accept="image/png,image/svg+xml,image/x-icon,image/vnd.microsoft.icon,image/webp,image/jpeg,.ico"
                  style={{ display: 'none' }}
                  onChange={(e) => void handleUploadAsset('icon', e.target.files?.[0] || null)}
                />
                <Button
                  kind="secondary"
                  size="sm"
                  renderIcon={Upload}
                  disabled={busy}
                  onClick={() => iconInputRef.current?.click()}
                >
                  Upload Icon
                </Button>
                {branding.has_icon && (
                  <Button
                    kind="danger--ghost"
                    size="sm"
                    renderIcon={TrashCan}
                    disabled={busy}
                    onClick={() => void handleDeleteAsset('icon')}
                  >
                    Remove
                  </Button>
                )}
              </div>
            </Stack>
          </div>

          <div style={{ border: '1px solid var(--cds-border-subtle-01)', padding: '0.85rem', background: 'var(--cds-layer-02)' }}>
            <Stack gap={3}>
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                <strong>{t('settings.branding.favicon')}</strong>
                <Tag size="sm" type={branding.has_favicon ? 'green' : 'cool-gray'}>
                  {branding.has_favicon ? 'Custom' : 'Default'}
                </Tag>
              </div>
              <div className="rmm-row" style={{ gap: '0.75rem' }}>
                <div
                  style={{
                    width: '44px',
                    height: '44px',
                    display: 'flex',
                    alignItems: 'center',
                    justifyContent: 'center',
                    background: 'var(--cds-layer-01)',
                    border: '1px solid var(--cds-border-subtle-01)',
                  }}
                  title={t('settings.branding.favicon_preview')}
                >
                  <img
                    src={branding.has_favicon && branding.favicon_url ? branding.favicon_url : '/favicon.svg'}
                    alt="Favicon preview"
                    style={{ width: '24px', height: '24px', objectFit: 'contain' }}
                  />
                </div>
                <input
                  ref={favInputRef}
                  type="file"
                  accept="image/png,image/svg+xml,image/x-icon,image/vnd.microsoft.icon,image/webp,image/jpeg,.ico"
                  style={{ display: 'none' }}
                  onChange={(e) => void handleUploadAsset('favicon', e.target.files?.[0] || null)}
                />
                <Button
                  kind="secondary"
                  size="sm"
                  renderIcon={Upload}
                  disabled={busy}
                  onClick={() => favInputRef.current?.click()}
                >
                  Upload Favicon
                </Button>
                {branding.has_favicon && (
                  <Button
                    kind="danger--ghost"
                    size="sm"
                    renderIcon={TrashCan}
                    disabled={busy}
                    onClick={() => void handleDeleteAsset('favicon')}
                  >
                    Remove
                  </Button>
                )}
              </div>
            </Stack>
          </div>
        </div>

        {/* Light & Dark Color Pickers Row */}
        <div className="rmm-grid-2">
          <div style={{ border: '1px solid var(--cds-border-subtle-01)', padding: '0.85rem', background: 'var(--cds-layer-02)' }}>
            <Stack gap={3}>
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                <strong>{t('settings.branding.light_colors')}</strong>
                <span className="rmm-mono" style={{ fontSize: '0.72rem', color: 'var(--cds-text-secondary)' }}>
                  default {DEFAULT_BRANDING.light_primary} / {DEFAULT_BRANDING.light_secondary}
                </span>
              </div>
              <ColorField id="brand-light-primary" label="Light Primary" value={lightPrimary} onChange={setLightPrimary} />
              <ColorField id="brand-light-secondary" label="Light Secondary" value={lightSecondary} onChange={setLightSecondary} />
              <div
                style={{
                  background: '#f4f4f4',
                  padding: '0.6rem 0.75rem',
                  border: '1px solid #c6c6c6',
                  display: 'flex',
                  alignItems: 'center',
                  gap: '0.5rem',
                }}
              >
                <span
                  style={{
                    background: isValidHex(lightPrimary) ? lightPrimary : DEFAULT_BRANDING.light_primary,
                    color: contrastText(isValidHex(lightPrimary) ? lightPrimary : DEFAULT_BRANDING.light_primary),
                    padding: '0.25rem 0.65rem',
                    fontSize: '0.75rem',
                    fontWeight: 500,
                  }}
                >
                  Primary
                </span>
                <span
                  style={{
                    background: isValidHex(lightSecondary) ? lightSecondary : DEFAULT_BRANDING.light_secondary,
                    color: contrastText(isValidHex(lightSecondary) ? lightSecondary : DEFAULT_BRANDING.light_secondary),
                    padding: '0.25rem 0.65rem',
                    fontSize: '0.75rem',
                    fontWeight: 500,
                  }}
                >
                  Secondary
                </span>
                <span
                  style={{
                    color: isValidHex(lightPrimary) ? lightPrimary : DEFAULT_BRANDING.light_primary,
                    fontSize: '0.75rem',
                    textDecoration: 'underline',
                  }}
                >
                  Link
                </span>
              </div>
            </Stack>
          </div>

          <div style={{ border: '1px solid var(--cds-border-subtle-01)', padding: '0.85rem', background: 'var(--cds-layer-02)' }}>
            <Stack gap={3}>
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                <strong>{t('settings.branding.dark_colors')}</strong>
                <span className="rmm-mono" style={{ fontSize: '0.72rem', color: 'var(--cds-text-secondary)' }}>
                  default {DEFAULT_BRANDING.dark_primary} / {DEFAULT_BRANDING.dark_secondary}
                </span>
              </div>
              <ColorField id="brand-dark-primary" label="Dark Primary" value={darkPrimary} onChange={setDarkPrimary} />
              <ColorField id="brand-dark-secondary" label="Dark Secondary" value={darkSecondary} onChange={setDarkSecondary} />
              <div
                style={{
                  background: '#161616',
                  padding: '0.6rem 0.75rem',
                  border: '1px solid #393939',
                  display: 'flex',
                  alignItems: 'center',
                  gap: '0.5rem',
                }}
              >
                <span
                  style={{
                    background: isValidHex(darkPrimary) ? darkPrimary : DEFAULT_BRANDING.dark_primary,
                    color: contrastText(isValidHex(darkPrimary) ? darkPrimary : DEFAULT_BRANDING.dark_primary),
                    padding: '0.25rem 0.65rem',
                    fontSize: '0.75rem',
                    fontWeight: 500,
                  }}
                >
                  Primary
                </span>
                <span
                  style={{
                    background: isValidHex(darkSecondary) ? darkSecondary : DEFAULT_BRANDING.dark_secondary,
                    color: contrastText(isValidHex(darkSecondary) ? darkSecondary : DEFAULT_BRANDING.dark_secondary),
                    padding: '0.25rem 0.65rem',
                    fontSize: '0.75rem',
                    fontWeight: 500,
                  }}
                >
                  Secondary
                </span>
                <span
                  style={{
                    color: isValidHex(darkPrimary) ? darkPrimary : DEFAULT_BRANDING.dark_primary,
                    fontSize: '0.75rem',
                    textDecoration: 'underline',
                  }}
                >
                  Link
                </span>
              </div>
            </Stack>
          </div>
        </div>

        <div className="rmm-row">
          <Button
            kind="primary"
            size="md"
            renderIcon={Save}
            disabled={busy || !colorsValid}
            onClick={() => void handleSaveColors()}
          >
            Save Colors
          </Button>
          <Button
            kind="ghost"
            size="md"
            renderIcon={Reset}
            disabled={busy}
            onClick={() => void handleResetColors()}
          >
            {t('settings.branding.reset')}
          </Button>
        </div>
      </Stack>
    </Tile>
  );
}
