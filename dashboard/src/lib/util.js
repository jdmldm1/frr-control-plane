export const stateColor = {
  up: '#22c55e',
  degraded: '#eab308',
  down: '#ef4444',
  healthy: '#22c55e',
  stale: '#6b7280',
  unknown: '#6b7280',
};

export const severityColor = { info: '#60a5fa', warning: '#eab308', error: '#ef4444' };

export const PATH_COLOR = '#38bdf8';
export const SELF_COLOR = '#f8fafc';
export const INFERRED_COLOR = '#94a3b8';

export const seenLabel = { local: 'measured here', lsdb: 'OSPF database', route: 'inferred from routes' };

export function fmtBps(bps) {
  if (bps == null) return '–';
  const units = ['bps', 'kbps', 'Mbps', 'Gbps'];
  let i = 0;
  while (bps >= 1000 && i < units.length - 1) {
    bps /= 1000;
    i++;
  }
  return `${bps.toFixed(bps < 10 && i > 0 ? 1 : 0)} ${units[i]}`;
}

export function fmtBytes(b) {
  if (b == null) return '–';
  const units = ['B', 'KB', 'MB', 'GB', 'TB'];
  let i = 0;
  while (b >= 1024 && i < units.length - 1) {
    b /= 1024;
    i++;
  }
  return `${b.toFixed(i ? 1 : 0)} ${units[i]}`;
}

export const fmtMs = (v) => (v == null ? '–' : `${v.toFixed(v < 10 ? 2 : 1)} ms`);
export const fmtPct = (v) => (v == null ? '–' : `${v.toFixed(v % 1 ? 1 : 0)}%`);

export function fmtDur(sec) {
  if (sec == null || sec <= 0) return '–';
  const d = Math.floor(sec / 86400),
    h = Math.floor((sec % 86400) / 3600),
    m = Math.floor((sec % 3600) / 60),
    s = Math.floor(sec % 60);
  if (d) return `${d}d ${h}h`;
  if (h) return `${h}h ${m}m`;
  if (m) return `${m}m ${s}s`;
  return `${s}s`;
}

export const fmtTime = (t) => new Date(t).toLocaleTimeString([], { hour12: false });

export function ago(t) {
  const s = (Date.now() - new Date(t).getTime()) / 1000;
  return s < 2 ? 'just now' : `${fmtDur(s)} ago`;
}

// Edge width from throughput: 2px at idle, up to ~10px at 100 Mbps+.
export function widthFor(bps) {
  if (!bps || bps <= 0) return 2;
  return Math.min(10, 2 + 1.6 * Math.log10(1 + bps / 1e5));
}

export function linkLabel(l) {
  return `${l.source} → ${l.target} (${l.protocol})`;
}

export const TRACE_COLOR = '#d946ef';

// Animation speed (px/s) of the traffic dashes for a throughput.
export function flowSpeed(bps) {
  return 12 + 22 * Math.log10(1 + bps / 1e5);
}
