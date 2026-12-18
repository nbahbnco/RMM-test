/**
 * Distinct shield-with-lock emblem rendered whenever BitLocker or full-disk
 * encryption is active on an endpoint or volume.
 */
export function DiskEncryptionBadge({
  label = 'Encrypted',
  title = 'BitLocker / Disk Encryption enabled',
  compact = false,
}: {
  label?: string;
  title?: string;
  compact?: boolean;
}) {
  return (
    <span
      title={title}
      aria-label={title}
      data-testid="disk-encryption-badge"
      style={{
        display: 'inline-flex',
        alignItems: 'center',
        gap: compact ? '0.2rem' : '0.3rem',
        padding: compact ? '0.1rem 0.4rem' : '0.15rem 0.5rem',
        borderRadius: '999px',
        fontSize: '0.75rem',
        fontWeight: 600,
        lineHeight: 1.3,
        letterSpacing: '0.01em',
        backgroundColor: 'rgba(15, 98, 254, 0.14)',
        color: 'var(--cds-link-primary, #0f62fe)',
        border: '1px solid rgba(15, 98, 254, 0.45)',
        whiteSpace: 'nowrap',
      }}
    >
      <svg
        width={compact ? 12 : 14}
        height={compact ? 12 : 14}
        viewBox="0 0 24 24"
        fill="none"
        xmlns="http://www.w3.org/2000/svg"
        aria-hidden="true"
        style={{ flexShrink: 0 }}
      >
        <path
          d="M12 2L4 5.5V11.5C4 16.74 7.41 21.62 12 23C16.59 21.62 20 16.74 20 11.5V5.5L12 2Z"
          fill="currentColor"
          fillOpacity="0.18"
          stroke="currentColor"
          strokeWidth="1.9"
          strokeLinejoin="round"
        />
        <rect
          x="8.5"
          y="11"
          width="7"
          height="5.5"
          rx="1"
          fill="currentColor"
        />
        <path
          d="M9.75 11V9.5C9.75 8.26 10.76 7.25 12 7.25C13.24 7.25 14.25 8.26 14.25 9.5V11"
          stroke="currentColor"
          strokeWidth="1.7"
          strokeLinecap="round"
        />
      </svg>
      {!compact && <span>{label}</span>}
    </span>
  );
}
