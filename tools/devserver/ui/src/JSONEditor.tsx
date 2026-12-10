import { ReactNode, useMemo } from 'react';

export type Parsed = { ok: true; value: unknown } | { ok: false; error: string };

export function parseJSON(text: string): Parsed {
  try {
    return { ok: true, value: JSON.parse(text) };
  } catch (e) {
    return { ok: false, error: e instanceof Error ? e.message : String(e) };
  }
}

interface Props {
  label: string;
  value: string;
  onChange: (value: string) => void;
  // onSubmit, if set, runs on ⌘/Ctrl+Enter.
  onSubmit?: () => void;
  onReset?: () => void;
  disabled?: boolean;
  extra?: ReactNode;
  className?: string;
}

// JSONEditor is a text area for JSON that shows whether its value parses.
export function JSONEditor({ label, value, onChange, onSubmit, onReset, disabled, extra, className }: Props) {
  const parsed = useMemo(() => parseJSON(value), [value]);
  return (
    <div className={['editor', disabled && 'disabled', className].filter(Boolean).join(' ')}>
      <div className="editor-head">
        <strong>{label}</strong>
        <span className="spacer" />
        {extra}
        {onReset && (
          <button className="link" onClick={onReset}>
            Reset
          </button>
        )}
      </div>
      <textarea
        spellCheck={false}
        value={value}
        disabled={disabled}
        onChange={(e) => onChange(e.target.value)}
        onKeyDown={(e) => {
          if (onSubmit && e.key === 'Enter' && (e.metaKey || e.ctrlKey)) {
            e.preventDefault();
            onSubmit();
          }
        }}
      />
      {!disabled && !parsed.ok && <p className="error small">{parsed.error}</p>}
    </div>
  );
}
