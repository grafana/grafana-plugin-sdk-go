import { useMemo } from 'react';

// maxCells bounds the diff's table, lines before times lines after. Larger objects show only
// the new one.
const maxCells = 4_000_000;

// canonical is v as indented JSON with sorted keys, so two objects diff by content, not by the
// order the plugin wrote their keys in.
export function canonical(v: unknown): string {
  return JSON.stringify(sortKeys(v), null, 2);
}

function sortKeys(v: unknown): unknown {
  if (Array.isArray(v)) {
    return v.map(sortKeys);
  }
  if (v && typeof v === 'object') {
    return Object.fromEntries(
      Object.keys(v)
        .sort()
        .map((k) => [k, sortKeys((v as Record<string, unknown>)[k])])
    );
  }
  return v;
}

type Line = { op: ' ' | '-' | '+'; text: string };

// diffLines is a line diff of a and b, from their longest common subsequence.
function diffLines(a: string[], b: string[]): Line[] | undefined {
  if (a.length * b.length > maxCells) {
    return undefined;
  }
  // lcs[i][j] is the length of the longest common subsequence of a[i:] and b[j:].
  const lcs = Array.from({ length: a.length + 1 }, () => new Uint32Array(b.length + 1));
  for (let i = a.length - 1; i >= 0; i--) {
    for (let j = b.length - 1; j >= 0; j--) {
      lcs[i][j] = a[i] === b[j] ? lcs[i + 1][j + 1] + 1 : Math.max(lcs[i + 1][j], lcs[i][j + 1]);
    }
  }
  const out: Line[] = [];
  let i = 0;
  let j = 0;
  while (i < a.length && j < b.length) {
    if (a[i] === b[j]) {
      out.push({ op: ' ', text: a[i++] });
      j++;
    } else if (lcs[i + 1][j] >= lcs[i][j + 1]) {
      out.push({ op: '-', text: a[i++] });
    } else {
      out.push({ op: '+', text: b[j++] });
    }
  }
  while (i < a.length) {
    out.push({ op: '-', text: a[i++] });
  }
  while (j < b.length) {
    out.push({ op: '+', text: b[j++] });
  }
  return out;
}

// Diff shows how after differs from before, as canonical JSON.
export function Diff({ before, after }: { before: unknown; after: unknown }) {
  const lines = useMemo(
    () => diffLines(canonical(before).split('\n'), canonical(after).split('\n')),
    [before, after]
  );
  if (!lines) {
    return <pre className="body">{canonical(after)}</pre>;
  }
  const changed = lines.filter((l) => l.op !== ' ').length;
  return (
    <>
      <p className="muted small">
        {changed === 0 ? 'No changes.' : `${changed} changed ${changed === 1 ? 'line' : 'lines'}.`}
      </p>
      <pre className="body diff">
        {lines.map((l, i) => (
          <div key={i} className={l.op === '+' ? 'add' : l.op === '-' ? 'del' : undefined}>
            {l.op} {l.text}
          </div>
        ))}
      </pre>
    </>
  );
}
