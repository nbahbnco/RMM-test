import { Button } from '@carbon/react';
import { Book } from '@carbon/icons-react';
import type { ViewId } from '../api/types';
import { useConsole } from '../context/ConsoleContext';
import { useI18n } from '../i18n';

export function PageHelpLink({ viewId }: { viewId: Exclude<ViewId, 'docs'> }) {
  const { openDocsFor } = useConsole();
  const { t } = useI18n();

  return (
    <Button
      kind="ghost"
      size="sm"
      renderIcon={Book}
      data-help-link={viewId}
      onClick={() => openDocsFor(viewId)}
    >
      {t('docs.open_manual')}
    </Button>
  );
}
