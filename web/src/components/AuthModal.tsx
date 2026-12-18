import React, { useState } from 'react';
import {
  Button,
  ComposedModal,
  InlineNotification,
  ModalBody,
  ModalFooter,
  ModalHeader,
  PasswordInput,
  Stack,
  TextInput,
} from '@carbon/react';
import { Login } from '@carbon/icons-react';
import { apiJSON } from '../api/client';
import { useConsole } from '../context/ConsoleContext';
import { useI18n } from '../i18n';

export function AuthModal() {
  const { authModalOpen, setAuthModalOpen, authStatus, refreshAll, notify } = useConsole();
  const { t } = useI18n();
  const [email, setEmail] = useState('admin@rmm.local');
  const [password, setPassword] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [err, setErr] = useState('');

  const required = Boolean(authStatus?.enforce_auth && !authStatus?.authenticated);
  const providers = authStatus?.enabled_providers ?? [];
  const allowLocal = authStatus?.allow_local_login ?? true;

  const handleSubmit = async (e?: React.FormEvent) => {
    if (e) e.preventDefault();
    setErr('');
    if (!email.trim() || !password) {
      setErr(t('auth.modal.required_fields'));
      return;
    }
    setSubmitting(true);
    try {
      await apiJSON('/api/v1/auth/login', {
        method: 'POST',
        body: JSON.stringify({ email: email.trim(), password }),
      });
      setPassword('');
      setAuthModalOpen(false);
      notify('success', t('auth.modal.signed_in'), t('auth.modal.authenticated_as', { email: email.trim() }));
      await refreshAll();
    } catch (ex) {
      setErr(ex instanceof Error ? ex.message : t('auth.modal.login_failed'));
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <ComposedModal
      open={authModalOpen}
      onClose={() => {
        if (!required) setAuthModalOpen(false);
      }}
      preventCloseOnClickOutside={required}
      size="sm"
    >
      <ModalHeader
        label={t('auth.modal.label')}
        title={t('auth.modal.title')}
        closeModal={required ? undefined : () => setAuthModalOpen(false)}
      />
      <ModalBody>
        <Stack gap={5}>
          {err && (
            <InlineNotification
              kind="error"
              title={t('auth.modal.failed')}
              subtitle={err}
              lowContrast
              hideCloseButton
            />
          )}

          {providers.length > 0 && (
            <Stack gap={3}>
              <div style={{ fontSize: '0.75rem', color: 'var(--cds-text-secondary)' }}>
                {t('auth.modal.oidc_heading')}
              </div>
              {providers.map((p) => (
                <Button
                  key={p.id}
                  kind="tertiary"
                  renderIcon={Login}
                  onClick={() => {
                    window.location.href = `/api/v1/auth/oidc/${encodeURIComponent(p.slug)}/login`;
                  }}
                >
                  {t('auth.modal.continue_with', { provider: p.name })}
                </Button>
              ))}
            </Stack>
          )}

          {allowLocal && (
            <form onSubmit={handleSubmit}>
              <Stack gap={4}>
                <TextInput
                  id="auth-email"
                  labelText={t('auth.modal.email')}
                  value={email}
                  onChange={(e) => setEmail(e.target.value)}
                  autoComplete="username"
                />
                <PasswordInput
                  id="auth-password"
                  labelText={t('auth.modal.password')}
                  value={password}
                  onChange={(e) => setPassword(e.target.value)}
                  autoComplete="current-password"
                />
              </Stack>
            </form>
          )}
        </Stack>
      </ModalBody>
      {allowLocal && (
        <ModalFooter>
          {!required && (
            <Button kind="secondary" onClick={() => setAuthModalOpen(false)}>
              {t('auth.modal.cancel')}
            </Button>
          )}
          <Button kind="primary" disabled={submitting} onClick={() => void handleSubmit()}>
            {submitting ? t('auth.modal.signing_in') : t('auth.modal.submit')}
          </Button>
        </ModalFooter>
      )}
    </ComposedModal>
  );
}
