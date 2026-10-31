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
        app.topo = msg.topology;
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
