// Global app state, fed by the backend's Server-Sent Events stream.

export const app = $state({
  topo: null, // latest Topology from the backend
  events: [], // newest first
  connected: false,
  selected: null, // { type: 'node' | 'link', id }
  pathQuery: { src: '', dst: '', metric: 'cost' },
  path: null, // { found, path: { nodes, edges, cost } }
  historyRange: '10m', // history window for charts: 10m, 1h, 6h, 24h, 168h
  showV6: false, // draw IPv6 sessions (ospf6, bgp6, static6) next to their IPv4 twins
  live: null, // latest topology from the stream (topo shows a replayed one during replay)
  replay: null, // { t, from, to, frames, playing, speed, events } while replaying
  trace: null, // last traceroute result, drawn on graph and map
  traceBusy: false,
  view: location.hash.slice(1) || 'graph', // current tab
});

const MAX_EVENTS = 500;

export async function api(path, opts) {
  const res = await fetch(path, opts);
  if (!res.ok) throw new Error(`${res.status} ${await res.text()}`);
  return res.json();
}

export function connect() {
  api('/api/v1/events?limit=200').then((ev) => (app.events = ev)).catch(() => {});
  let es;
  const open = () => {
    es = new EventSource('/api/v1/stream');
    es.onopen = () => (app.connected = true);
    es.onerror = () => {
      app.connected = false;
      es.close();
      setTimeout(open, 2000);
    };
    es.onmessage = (m) => {
      const msg = JSON.parse(m.data);
      if (msg.type === 'topology') {
        app.live = msg.topology;
        if (!app.replay) app.topo = msg.topology;
        // Paths start at this node unless the user picks another source.
        if (!app.pathQuery.src) app.pathQuery.src = msg.topology.self;
        refreshPath();
      } else if (msg.type === 'events') {
        const seen = new Set(app.events.map((e) => e.id));
        const fresh = msg.events.filter((e) => !seen.has(e.id)).reverse();
        app.events = [...fresh, ...app.events].slice(0, MAX_EVENTS);
      }
    };
  };
  open();
}

let pathInFlight = false;
export async function refreshPath() {
  const { src, dst, metric } = app.pathQuery;
  if (!src || !dst) {
    app.path = null;
    return;
  }
  if (pathInFlight) return;
  pathInFlight = true;
  try {
    const q = new URLSearchParams({ src, dst, metric });
    app.path = await api(`/api/v1/path?${q}`);
  } catch {
    app.path = null;
  } finally {
    pathInFlight = false;
  }
}

export function select(type, id) {
  app.selected = id ? { type, id } : null;
}

// IPv6 sessions run alongside IPv4 ones on the same links; graph and map hide
// them unless asked, to keep each link drawn once.
export const isV6Link = (l) => /6$/.test(l.protocol);
export const linkVisible = (l) => app.showV6 || !isV6Link(l);

// Set of link ids on the highlighted shortest path. With IPv6 sessions
// hidden, a path over one is shown on its IPv4 twin.
export function pathEdges() {
  const ids = app.path?.found ? app.path.path.edges : [];
  return new Set(app.showV6 ? ids : ids.map((id) => id.replace(/:(ospf|bgp|static)6$/, ':$1')));
}

// Real traceroute from this node; the traced paths are drawn on the views.
export async function runTrace(dst) {
  app.traceBusy = true;
  try {
    app.trace = await api(`/api/v1/trace?dst=${encodeURIComponent(dst)}&flows=4`);
  } catch (e) {
    app.trace = { dst, error: String(e.message ?? e).replace(/^\d+ /, '') };
  } finally {
    app.traceBusy = false;
  }
}

// Node pairs ("a>b") along the traced paths, for highlighting.
export function tracePairs() {
  const pairs = new Set();
  for (const p of app.trace?.paths ?? []) for (let i = 1; i < p.length; i++) pairs.add(`${p[i - 1]}>${p[i]}`);
  return pairs;
}

// ---- Replay: scrub through stored topology frames ----

let fetchSeq = 0;
async function showFrame(t) {
  const seq = ++fetchSeq;
  const [topo, events] = await Promise.all([
    api(`/api/v1/replay/at?t=${Math.round(t)}`),
    api(`/api/v1/events?limit=40&until=${Math.round(t)}`),
  ]);
  if (seq !== fetchSeq || !app.replay) return; // a newer request superseded this one
  app.topo = topo;
  app.replay.events = events;
}

// startReplay opens the last windowMs of frames, positioned at `at` (and
// playing) or at the start of the window.
export async function startReplay(at, windowMs = 60 * 60 * 1000) {
  const to = Date.now();
  const frames = await api(`/api/v1/replay/frames?from=${to - windowMs}&to=${to}`);
  if (!frames.length) return false;
  const t = Math.min(Math.max(at ?? frames[0], frames[0]), frames[frames.length - 1]);
  app.replay = { t, from: frames[0], to: frames[frames.length - 1], frames, playing: at != null, speed: 4, events: [] };
  await showFrame(t);
  return true;
}

export function seekReplay(t) {
  if (!app.replay) return;
  app.replay.t = t;
  showFrame(t).catch(() => {});
}

export function stopReplay() {
  app.replay = null;
  app.topo = app.live;
}

// Playback: advance replay time by speed x real time, a few frames a second.
let lastTick = 0;
function tick(now) {
  requestAnimationFrame(tick);
  const r = app.replay;
  if (!r || !r.playing) {
    lastTick = now;
    return;
  }
  if (now - lastTick < 250) return;
  const t = Math.min(r.t + (now - lastTick) * r.speed, r.to);
  lastTick = now;
  if (t >= r.to) r.playing = false;
  seekReplay(t);
}
if (typeof window !== 'undefined') requestAnimationFrame(tick);

// Config changes as chart markers ({ t, label }), from the event log.
export function configMarkers() {
  return app.events.filter((e) => e.type === 'config-change').map((e) => ({ t: new Date(e.time).getTime(), label: e.details }));
}
