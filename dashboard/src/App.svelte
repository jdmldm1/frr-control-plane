<script>
  import { onMount } from 'svelte';
  import { app, authedUrl, connect, select, startReplay, unlock } from './lib/state.svelte.js';
  import { stateColor, severityColor, fmtTime, fmtMs } from './lib/util.js';
  import Reach from './lib/Reach.svelte';
  import Protocols from './lib/Protocols.svelte';
  import Capacity from './lib/Capacity.svelte';
  import Fleet from './lib/Fleet.svelte';
  import Incidents from './lib/Incidents.svelte';
  import Config from './lib/Config.svelte';
  import Routes from './lib/Routes.svelte';
  import Compare from './lib/Compare.svelte';
  import Palette from './lib/Palette.svelte';
  import Help from './lib/Help.svelte';
  import ReplayBar from './lib/ReplayBar.svelte';
  import LinkTable from './lib/LinkTable.svelte';
  import EventLog from './lib/EventLog.svelte';
  import PathPicker from './lib/PathPicker.svelte';
  import NodeDetail from './lib/NodeDetail.svelte';
  import LinkDetail from './lib/LinkDetail.svelte';
  import Icon from './lib/Icon.svelte';
  import Hints from './lib/Hints.svelte';

  const sections = [
    { title: 'Topology', items: ['graph', 'links', 'reachability', 'protocols', 'capacity'] },
    { title: 'Analyze', items: ['routes', 'compare', 'incidents'] },
    { title: 'System', items: ['config', 'events', 'fleet'] },
  ];
  const subtitles = {
    graph: 'The network as this node sees it',
    links: 'Every session and inferred hop, with BFD',
    reachability: 'End-to-end latency to every known router',
    protocols: 'What every running FRR daemon reports',
    capacity: 'Interface load against link capacity',
    fleet: 'Other nodes, one card each',
    routes: 'Every candidate route and why one won',
    compare: 'Two moments side by side',
    incidents: 'Grouped failures and their recovery',
    config: 'Running configuration history',
    events: 'Everything this node noticed',
  };
  const goKeys = { g: 'graph', i: 'incidents', r: 'reachability', l: 'links', p: 'routes', d: 'compare', c: 'config', e: 'events', o: 'protocols', u: 'capacity', f: 'fleet' };
  let lastG = 0;
  let token = $state('');

  $effect(() => {
    location.hash = app.view;
    app.menu = false;
  });

  onMount(connect);

  function dismiss() {
    if (app.palette || app.help) app.palette = app.help = false;
    else if (app.menu) app.menu = false;
    else select(null);
  }

  function onKey(event) {
    if (event.key === 'Escape') return dismiss();
    if ((event.ctrlKey || event.metaKey) && event.key === 'k') {
      event.preventDefault();
      app.palette = true;
      return;
    }
    if (event.ctrlKey || event.metaKey || event.altKey || event.target.matches?.('input, textarea, select')) return;
    if (event.key === '/') {
      event.preventDefault();
      app.palette = true;
    } else if (event.key === '?') app.help = !app.help;
    else if (Date.now() - lastG < 1000 && goKeys[event.key]) {
      app.view = goKeys[event.key];
      lastG = 0;
    } else if (event.key === 'g') lastG = Date.now();
  }

  const count = (xs, key, v) => xs.filter((x) => x[key] === v).length;
  let nodes = $derived(app.topo?.nodes ?? []);
  let links = $derived(app.topo?.links ?? []);
  let self = $derived(nodes.find((n) => n.self));
</script>

<svelte:window onkeydown={onKey} />

{#if app.notice}<div class="toast">{app.notice}</div>{/if}
{#if app.palette}<Palette />{/if}
{#if app.help}<Help />{/if}

{#if app.locked}
  <div class="lock">
    <form
      onsubmit={(e) => {
        e.preventDefault();
        unlock(token);
      }}
    >
      <h3>FRR Control Plane</h3>
      <p class="muted">This agent requires an access token.</p>
      <input type="password" bind:value={token} placeholder="access token" />
      <button class="primary">unlock</button>
    </form>
  </div>
{/if}

<div class="shell">
  <button class="scrim" class:open={app.menu} aria-label="close menu" onclick={() => (app.menu = false)}></button>
  <aside class="side" class:open={app.menu}>
    <div class="brand">
      <svg viewBox="0 0 32 32" width="30" height="30" aria-hidden="true">
        <defs>
          <linearGradient id="g" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#06b6d4" /><stop offset="1" stop-color="#a855f7" /></linearGradient>
        </defs>
        <rect x="0.5" y="0.5" width="31" height="31" rx="8" fill="#0b101a" stroke="url(#g)" />
        <path d="M9 21 16 9l7 12M11 21h10" fill="none" stroke="url(#g)" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" />
        <circle cx="16" cy="9" r="2.2" fill="#06b6d4" />
        <circle cx="9" cy="21" r="2.2" fill="#3b82f6" />
        <circle cx="23" cy="21" r="2.2" fill="#a855f7" />
      </svg>
      <div>
        <strong>FRR Control Plane</strong>
        <span class="badge">{app.topo?.self ?? 'connecting'}{#if app.topo?.frrVersion} · FRR {app.topo.frrVersion}{/if}</span>
      </div>
    </div>
    <nav>
      {#each sections as section}
        <h6>{section.title}</h6>
        {#each section.items as v}
          <button class:active={app.view === v} onclick={() => (app.view = v)}>
            <Icon name={v} />{v}
            {#if v === 'incidents' && app.live?.openIncidents}<span class="count">{app.live.openIncidents}</span>{/if}
          </button>
        {/each}
      {/each}
    </nav>
    <div class="foot">
      <span class="conn" class:ok={app.connected}>{app.connected ? 'live' : 'reconnecting…'}</span>
      {#if self}<small class="muted">{self.routerId}</small>{/if}
    </div>
  </aside>

  <div class="content">
    <header class="top">
      <button class="icon menu" onclick={() => (app.menu = true)} aria-label="menu"><Icon name="menu" size={18} /></button>
      <button class="search" onclick={() => (app.palette = true)} title="search routers, links and routes ( / )">
        <Icon name="search" size={14} /><span>Search…</span><kbd>/</kbd>
      </button>
      <div class="stats">
        <span title="routers"
          ><b>{nodes.length}</b> nodes
          {#each ['healthy', 'degraded', 'down', 'unknown'] as s}
            {#if count(nodes, 'status', s)}<span class="pill" style="background:{stateColor[s]}">{count(nodes, 'status', s)} {s}</span>{/if}
          {/each}
        </span>
        <span title="directed links"
          ><b>{links.length}</b> links
          {#each ['up', 'degraded', 'down'] as s}
            {#if count(links, 'state', s)}<span class="pill" style="background:{stateColor[s]}">{count(links, 'state', s)} {s}</span>{/if}
          {/each}
        </span>
        {#if app.topo?.lastConvergenceMs != null}
          <span class="wide" title="({app.topo.convergenceTiming})"
            >convergence <b>{app.topo.lastConvergenceMs === 0 && app.topo.convergenceTiming === 'poll' ? 'within 1 poll' : fmtMs(app.topo.lastConvergenceMs)}</b></span
          >
        {/if}
      </div>
      <div class="actions">
        {#if app.live?.openIncidents}
          <button class="inc" onclick={() => (app.view = 'incidents')}>
            <Icon name="incidents" size={14} /><span>{app.live.openIncidents}<span class="wide">&nbsp;open</span></span>
          </button>
        {/if}
        {#if app.replay}
          <span class="replaying">REPLAY</span>
        {:else}
          <button onclick={() => startReplay(null)} title="scrub through the last hour as this node saw it"><Icon name="replay" size={14} /><span class="wide">replay</span></button>
        {/if}
        <button class="icon" onclick={() => (app.help = true)} title="keyboard shortcuts ( ? )" aria-label="help"><Icon name="help" size={16} /></button>
        <button class="icon details" class:on={app.sheet} onclick={() => (app.sheet = !app.sheet)} aria-label="details"><Icon name="panel" size={16} /></button>
      </div>
    </header>

    <div class="page">
      <h2>{app.view}</h2>
      <span class="muted">{subtitles[app.view]}</span>
      <a class="export muted" href={authedUrl('/api/v1/report')} download="network-state.md" title="download this node's state as markdown">⤓ export state</a>
    </div>

    <main>
      <div class="view">
        {#if app.view === 'graph'}{#await import('./lib/GraphView.svelte') then m}<m.default />{/await}
        {:else if app.view === 'reachability'}<Reach />
        {:else if app.view === 'protocols'}<Protocols />
        {:else if app.view === 'capacity'}<Capacity />
        {:else if app.view === 'fleet'}<Fleet />
        {:else if app.view === 'incidents'}<Incidents />
        {:else if app.view === 'routes'}<Routes />
        {:else if app.view === 'compare'}<Compare />
        {:else if app.view === 'config'}<Config />
        {:else if app.view === 'links'}<LinkTable />
        {:else}<EventLog />{/if}
        {#if app.view === 'graph' && app.topo}
          <div class="legend">
            <span><i style="background:{stateColor.up}"></i>up</span>
            <span><i style="background:{stateColor.degraded}"></i>degraded</span>
            <span><i style="background:{stateColor.down}"></i>down</span>
            <span><i style="background:{stateColor.unknown}"></i>unknown</span>
            <label class="v6"><input type="checkbox" bind:checked={app.showV6} /> IPv6 sessions</label>
            <span class="muted hint">solid = measured here · faint = routing database · dotted = inferred from routes · arrow = direction · thickness = throughput</span>
          </div>
        {/if}
        {#if app.view === 'graph'}<ReplayBar />{/if}
      </div>

      <aside class="detail" class:open={app.sheet}>
        <button class="grab" onclick={() => (app.sheet = false)} aria-label="close details"><Icon name="close" size={16} /></button>
        <PathPicker />
        {#if app.selected?.type === 'node'}
          {#key app.selected.id}<NodeDetail id={app.selected.id} />{/key}
        {:else if app.selected?.type === 'link'}
          {#key app.selected.id}<LinkDetail id={app.selected.id} />{/key}
        {:else}
          <Hints />
          <section>
            <h3>{app.replay ? 'Events up to ' + new Date(app.replay.t).toLocaleTimeString([], { hour12: false }) : 'Recent events'}</h3>
            {#each (app.replay ? app.replay.events : app.events).slice(0, 25) as e (e.id)}
              <button class="ev" onclick={() => (e.kind === 'link' ? select('link', e.subject) : e.subject !== 'cluster' && select('node', e.subject))}>
                <small>{fmtTime(e.time)}</small>
                <span style="color:{severityColor[e.severity]}">●</span>
                <b>{e.subject}</b>
                {e.details}
              </button>
            {:else}
              <div class="muted">No events yet.</div>
            {/each}
            <p class="muted">Click a node or link for details.</p>
          </section>
        {/if}
      </aside>
    </main>
  </div>
</div>

<style>
  .shell {
    display: grid;
    grid-template-columns: 224px 1fr;
    height: 100vh;
    height: 100dvh;
  }
  .side {
    display: flex;
    flex-direction: column;
    background: var(--bg-panel);
    border-right: 1px solid var(--border);
    overflow-y: auto;
  }
  .brand {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 16px 16px 12px;
  }
  .brand strong {
    display: block;
    font-size: 15px;
    color: var(--text);
    letter-spacing: -0.01em;
  }
  .badge {
    display: block;
    font-size: 10px;
    letter-spacing: 0.06em;
    text-transform: uppercase;
    color: var(--muted);
    max-width: 150px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  nav {
    display: flex;
    flex-direction: column;
    gap: 2px;
    padding: 4px 10px;
    flex: 1;
  }
  nav h6 {
    margin: 16px 8px 4px;
    font-size: 10px;
    letter-spacing: 0.1em;
    text-transform: uppercase;
    color: #6b7280;
  }
  nav button {
    display: flex;
    align-items: center;
    gap: 10px;
    border: 1px solid transparent;
    background: none;
    color: var(--muted);
    text-align: left;
    text-transform: capitalize;
    padding: 8px 10px;
  }
  nav button:hover {
    background: rgba(55, 65, 81, 0.35);
    color: var(--text);
  }
  nav button.active {
    background: rgba(59, 130, 246, 0.14);
    border-color: rgba(59, 130, 246, 0.35);
    color: var(--text);
  }
  .count {
    margin-left: auto;
    background: #ef4444;
    color: #fff;
    border-radius: 10px;
    padding: 0 6px;
    font-size: 11px;
    font-weight: 600;
  }
  .foot {
    display: flex;
    justify-content: space-between;
    align-items: center;
    padding: 12px 16px;
    border-top: 1px solid var(--border);
    font-size: 12px;
  }
  .conn {
    color: #f87171;
  }
  .conn.ok {
    color: #10b981;
  }
  .conn::before {
    content: '●';
    margin-right: 6px;
  }
  .content {
    display: grid;
    grid-template-rows: auto auto 1fr;
    min-width: 0;
    min-height: 0;
  }
  .top {
    display: flex;
    align-items: center;
    gap: 16px;
    padding: 10px 20px;
    background: var(--bg-panel);
    border-bottom: 1px solid var(--border);
  }
  .search {
    display: flex;
    align-items: center;
    gap: 8px;
    min-width: 220px;
    color: var(--muted);
  }
  .search span {
    flex: 1;
    text-align: left;
  }
  kbd {
    font-size: 11px;
    border: 1px solid var(--border-strong);
    border-radius: 4px;
    padding: 0 5px;
  }
  .stats {
    display: flex;
    gap: 28px;
    flex: 1;
    justify-content: center;
    flex-wrap: wrap;
    font-size: 13px;
  }
  .actions {
    display: flex;
    align-items: center;
    gap: 8px;
  }
  .actions button {
    display: flex;
    align-items: center;
    gap: 6px;
  }
  .icon {
    padding: 6px 8px;
  }
  .menu,
  .details,
  .scrim,
  .grab {
    display: none;
  }
  .pill {
    color: #030712;
    border-radius: 10px;
    padding: 1px 7px;
    margin-left: 4px;
    font-size: 11px;
    font-weight: 600;
  }
  .inc {
    background: rgba(239, 68, 68, 0.15);
    border-color: rgba(239, 68, 68, 0.5);
    color: #fca5a5;
    animation: blink 1.6s infinite;
  }
  @keyframes blink {
    50% {
      opacity: 0.65;
    }
  }
  .replaying {
    color: #c084fc;
    font-weight: 700;
    letter-spacing: 1px;
  }
  .page {
    display: flex;
    align-items: baseline;
    gap: 12px;
    padding: 12px 20px 8px;
  }
  .export {
    margin-left: auto;
    font-size: 12px;
    text-decoration: none;
  }
  .page h2 {
    margin: 0;
    font-size: 18px;
    color: var(--text);
    text-transform: capitalize;
  }
  main {
    display: grid;
    grid-template-columns: 1fr 380px;
    min-height: 0;
    border-top: 1px solid var(--border);
  }
  .view {
    position: relative;
    min-height: 0;
    overflow: hidden;
  }
  .detail {
    border-left: 1px solid var(--border);
    overflow-y: auto;
    background: var(--bg-panel);
  }
  .legend {
    position: absolute;
    left: 12px;
    bottom: 12px;
    z-index: 5;
    display: flex;
    flex-wrap: wrap;
    gap: 6px 14px;
    font-size: 12px;
    background: rgba(17, 24, 39, 0.85);
    border: 1px solid var(--border);
    padding: 6px 10px;
    border-radius: var(--radius);
    width: fit-content;
    max-width: calc(100% - 24px);
  }
  .legend i {
    display: inline-block;
    width: 18px;
    height: 4px;
    margin-right: 4px;
    vertical-align: middle;
    border-radius: 2px;
  }
  .ev {
    display: block;
    width: 100%;
    text-align: left;
    background: none;
    border: none;
    border-bottom: 1px solid var(--border);
    border-radius: 0;
    padding: 6px 0;
    font-size: 12px;
  }
  .toast {
    position: fixed;
    right: 16px;
    bottom: 16px;
    z-index: 2500;
    padding: 10px 14px;
    background: var(--bg-card);
    border: 1px solid #f59e0b;
    border-radius: var(--radius);
  }
  .lock {
    position: fixed;
    inset: 0;
    z-index: 3000;
    display: grid;
    place-items: center;
    background: var(--bg-main);
  }
  .lock form {
    display: grid;
    gap: 10px;
    width: min(320px, 90vw);
    padding: 24px;
    background: var(--bg-card);
    border: 1px solid var(--border);
    border-radius: 12px;
  }
  .primary {
    background: var(--accent);
    border-color: var(--accent);
    color: #fff;
  }

  @media (max-width: 1100px) {
    .wide,
    .hint {
      display: none;
    }
    main {
      grid-template-columns: 1fr 320px;
    }
  }

  @media (max-width: 800px) {
    .shell {
      grid-template-columns: 1fr;
    }
    .side {
      position: fixed;
      inset: 0 auto 0 0;
      width: 260px;
      z-index: 1500;
      transform: translateX(-100%);
      transition: transform 0.2s ease;
    }
    .side.open {
      transform: none;
    }
    .scrim {
      display: block;
      position: fixed;
      inset: 0;
      z-index: 1400;
      background: rgba(3, 7, 18, 0.6);
      border: none;
      border-radius: 0;
      opacity: 0;
      pointer-events: none;
      transition: opacity 0.2s;
    }
    .scrim.open {
      opacity: 1;
      pointer-events: auto;
    }
    .menu,
    .details {
      display: inline-flex;
    }
    .details.on {
      border-color: var(--accent);
    }
    .top {
      gap: 8px;
      padding: 8px 12px;
      flex-wrap: wrap;
    }
    .search {
      min-width: 0;
      flex: 1;
    }
    .search kbd {
      display: none;
    }
    .stats {
      order: 5;
      flex-basis: 100%;
      justify-content: flex-start;
      gap: 14px;
      font-size: 12px;
    }
    .page {
      padding: 8px 12px 6px;
    }
    .page .muted {
      display: none;
    }
    main {
      grid-template-columns: 1fr;
    }
    .detail {
      position: fixed;
      inset: auto 0 0 0;
      max-height: 68vh;
      z-index: 1000;
      border-left: none;
      border-top: 1px solid var(--border-strong);
      border-radius: 14px 14px 0 0;
      box-shadow: 0 -12px 32px rgba(0, 0, 0, 0.6);
      transform: translateY(105%);
      transition: transform 0.2s ease;
    }
    .detail.open {
      transform: none;
    }
    .grab {
      display: flex;
      margin: 6px 8px 0 auto;
      padding: 4px 6px;
      background: none;
      border: none;
    }
  }
</style>
