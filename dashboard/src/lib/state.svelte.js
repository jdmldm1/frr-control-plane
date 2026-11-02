export const views = ['graph', 'incidents', 'reachability', 'links', 'protocols', 'capacity', 'routes', 'compare', 'config', 'events', 'fleet'];

function initialView() {
  const hash = location.hash.slice(1);
  return views.includes(hash) ? hash : 'graph';
}

export const app = $state({
  topo: null,
  events: [],
  connected: false,
  selected: null,
  pathQuery: { src: '', dst: '', metric: 'cost' },
  path: null,
  historyRange: '10m',
  showV6: false,
  live: null,
  replay: null,
  trace: null,
  traceBusy: false,
  view: initialView(),
  routeQuery: '',
  compare: null,
  palette: false,
  help: false,
  menu: false,
  sheet: false,
  locked: false,
  notice: '',
});

const MAX_EVENTS = 500;

const TOKEN_KEY = 'frr-token';
const token = () => localStorage.getItem(TOKEN_KEY) ?? '';

export function notify(message) {
  app.notice = message;
  setTimeout(() => (app.notice = ''), 4000);
}

export function authedUrl(path) {
  return token() ? `${path}${path.includes('?') ? '&' : '?'}token=${encodeURIComponent(token())}` : path;
}

export function unlock(value) {
  localStorage.setItem(TOKEN_KEY, value.trim());
  location.reload();
}

export async function api(path, opts = {}) {
  const headers = token() ? { ...opts.headers, Authorization: `Bearer ${token()}` } : opts.headers;
  const res = await fetch(path, { ...opts, headers });
  if (res.status === 401) app.locked = true;
  if (res.status === 403) notify('This action needs the admin token.');
  if (!res.ok) throw new Error(`${res.status} ${await res.text()}`);
  return res.status === 204 ? null : res.json();
}

export function connect() {
  api('/api/v1/events?limit=200').then((ev) => (app.events = ev)).catch(() => {});
  let es;
  const open = () => {
    es = new EventSource(token() ? `/api/v1/stream?token=${encodeURIComponent(token())}` : '/api/v1/stream');
    es.onopen = () => (app.connected = true);
    es.onerror = () => {
      app.connected = false;
      es.close();
      if (!app.locked) setTimeout(open, 2000);
    };
    es.onmessage = (m) => {
      const msg = JSON.parse(m.data);
      if (msg.type === 'topology') {
        app.live = msg.topology;
        if (!app.replay) app.topo = msg.topology;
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
  app.sheet = Boolean(id);
}

export const isV6Link = (l) => /6$/.test(l.protocol);
export const linkVisible = (l) => app.showV6 || !isV6Link(l);

export function pathEdges() {
  const ids = app.path?.found ? app.path.path.edges : [];
  return new Set(app.showV6 ? ids : ids.map((id) => id.replace(/:(ospf|bgp|static)6$/, ':$1')));
}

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

export function tracePairs() {
  const pairs = new Set();
  for (const p of app.trace?.paths ?? []) for (let i = 1; i < p.length; i++) pairs.add(`${p[i - 1]}>${p[i]}`);
  return pairs;
}

let fetchSeq = 0;
async function showFrame(t) {
  const seq = ++fetchSeq;
  const [topo, events] = await Promise.all([
    api(`/api/v1/replay/at?t=${Math.round(t)}`),
    api(`/api/v1/events?limit=40&until=${Math.round(t)}`),
  ]);
  if (seq !== fetchSeq || !app.replay) return;
  app.topo = topo;
  app.replay.events = events;
}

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

export function configMarkers() {
  return app.events.filter((e) => e.type === 'config-change').map((e) => ({ t: new Date(e.time).getTime(), label: e.details }));
}

export function openRoute(query) {
  app.routeQuery = query;
  app.view = 'routes';
}

export function openCompare(a, b) {
  app.compare = { a, b };
  app.view = 'compare';
}
