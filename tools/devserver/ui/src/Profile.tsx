import { useEffect, useMemo, useState } from 'react';
import { FlameNode, TraceProfile, getTraceProfile } from './api';

// useProfile reads a request's CPU profile until it is no longer pending: the dev server records
// the plugin's CPU a second at a time, so it is ready up to a second after the request ends.
function useProfile(id: string, running: boolean) {
  const [profile, setProfile] = useState<TraceProfile>();
  const [error, setError] = useState<string>();
  useEffect(() => {
    let stopped = false;
    let timer: ReturnType<typeof setTimeout>;
    let reads = 0;
    const read = async () => {
      try {
        const p = await getTraceProfile(id);
        if (stopped) return;
        setProfile(p);
        setError(undefined);
        if (p.state !== 'pending' && !running) return;
      } catch (e) {
        if (!stopped) setError(String(e));
        return;
      }
      if (!stopped && reads++ < 600) timer = setTimeout(read, 300);
    };
    timer = setTimeout(read, 0);
    return () => {
      stopped = true;
      clearTimeout(timer);
    };
  }, [id, running]);
  return { profile, error };
}

function ms(ns: number): string {
  const v = ns / 1e6;
  return v < 10 ? `${v.toFixed(1)} ms` : v < 1000 ? `${v.toFixed(0)} ms` : `${(v / 1000).toFixed(2)} s`;
}

// packageOf is the package of a Go function name, such as net/http for net/http.(*conn).serve.
function packageOf(name: string): string {
  const slash = name.lastIndexOf('/');
  const dot = name.indexOf('.', slash + 1);
  return dot < 0 ? name : name.slice(0, dot);
}

// hue gives each package a color of its own.
function hue(s: string): number {
  let h = 0;
  for (let i = 0; i < s.length; i++) h = (h * 31 + s.charCodeAt(i)) >>> 0;
  return h % 360;
}

// shortName drops the package path, keeping the package name: testapp.runQuery.
function shortName(name: string): string {
  return name.slice(name.lastIndexOf('/') + 1);
}

// ProfileView shows the plugin's CPU profile for a request as a flame graph: the call tree, root
// at the top, each function as wide as its share of the CPU time. Click a function to zoom in.
export function ProfileView({ id, running }: { id: string; running: boolean }) {
  const { profile, error } = useProfile(id, running);
  if (error) return <p className="error small">CPU profile: {error}</p>;
  if (!profile) return null;
  return (
    <div className="profile">
      <p className="trace-head">
        <strong>CPU profile</strong>{' '}
        {profile.state === 'pending' && <span className="muted">recording…</span>}
        {profile.state === 'ready' && (
          <>
            {ms(profile.cpuNs)} of CPU in {profile.samples} samples, while the profiler ran for {ms(profile.profiledMs * 1e6)}{' '}
            · <a href={`/api/traces/${encodeURIComponent(id)}/pprof`}>download for go tool pprof</a>
          </>
        )}
      </p>
      {profile.message && <p className="muted small">{profile.message}</p>}
      {profile.state === 'ready' && profile.root && profile.root.total > 0 && <FlameGraph root={profile.root} />}
    </div>
  );
}

interface Bar {
  node: FlameNode;
  depth: number;
  // left and width are fractions of the focused node's total.
  left: number;
  width: number;
}

// minWidth is the narrowest bar drawn, as a fraction of the graph.
const minWidth = 0.002;

function FlameGraph({ root }: { root: FlameNode }) {
  // path is the focused node and its ancestors, from the root.
  const [path, setPath] = useState<FlameNode[]>([root]);
  useEffect(() => setPath([root]), [root]);
  const focus = path[path.length - 1];
  const bars = useMemo(() => {
    const out: Bar[] = [];
    const visit = (node: FlameNode, depth: number, left: number) => {
      const width = node.total / focus.total;
      if (width < minWidth) return;
      out.push({ node, depth, left, width });
      let x = left;
      for (const child of node.children ?? []) {
        visit(child, depth + 1, x);
        x += child.total / focus.total;
      }
    };
    visit(focus, path.length - 1, 0);
    return out;
  }, [focus, path.length]);
  const depth = Math.max(...bars.map((b) => b.depth)) + 1;
  const rowHeight = 18;
  return (
    <div className="flame" style={{ height: depth * rowHeight }} role="img" aria-label="CPU flame graph">
      {path.slice(0, -1).map((node, i) => (
        <button
          key={`a${i}`}
          className="flame-bar ancestor"
          style={{ top: i * rowHeight, left: 0, width: '100%' }}
          title={`${node.name}: ${ms(node.total)}`}
          onClick={() => setPath(path.slice(0, i + 1))}
        >
          {shortName(node.name)}
        </button>
      ))}
      {bars.map(({ node, depth, left, width }, i) => (
        <button
          key={i}
          className="flame-bar"
          style={{
            top: depth * rowHeight,
            left: `${left * 100}%`,
            width: `${width * 100}%`,
            background: node === root ? undefined : `hsl(${hue(packageOf(node.name))} 55% 62%)`,
          }}
          title={`${node.name}\n${ms(node.total)} (${((100 * node.total) / root.total).toFixed(1)}%), self ${ms(node.self ?? 0)}`}
          onClick={() => setPath(node === focus ? path : [...path, ...pathTo(focus, node)])}
        >
          {shortName(node.name)}
        </button>
      ))}
    </div>
  );
}

// pathTo returns the nodes from below from to node, or [] if node is not under from.
function pathTo(from: FlameNode, node: FlameNode): FlameNode[] {
  for (const child of from.children ?? []) {
    if (child === node) return [child];
    const rest = pathTo(child, node);
    if (rest.length > 0) return [child, ...rest];
  }
  return [];
}
