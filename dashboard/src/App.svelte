<script>
  import { onMount } from 'svelte';
  import { app, connect, select } from './lib/state.svelte.js';
  import { stateColor, severityColor, fmtTime, fmtMs } from './lib/util.js';
  import Reach from './lib/Reach.svelte';
  import Incidents from './lib/Incidents.svelte';
  import Config from './lib/Config.svelte';
  import ReplayBar from './lib/ReplayBar.svelte';
  import { startReplay } from './lib/state.svelte.js';
  import LinkTable from './lib/LinkTable.svelte';
  import EventLog from './lib/EventLog.svelte';
  import PathPicker from './lib/PathPicker.svelte';
  import NodeDetail from './lib/NodeDetail.svelte';
  import LinkDetail from './lib/LinkDetail.svelte';

  const views = ['graph', 'map', 'incidents', 'reachability', 'links', 'config', 'events'];
  // The current tab lives in app state so other views (e.g. incident replay) can switch it.
  $effect(() => {
    location.hash = app.view;
  });

  onMount(connect);

  const count = (xs, key, v) => xs.filter((x) => x[key] === v).length;
  let nodes = $derived(app.topo?.nodes ?? []);
  let links = $derived(app.topo?.links ?? []);
  let self = $derived(nodes.find((n) => n.self));
</script>

<div class="app">
  <header>
    <h1>
      FRR Node Monitor{#if app.topo}<span class="self">&nbsp;· {app.topo.self}</span>{/if}
      {#if self}<small>{self.routerId}</small>{/if}
    </h1>
    <div class="stats">
      <span title="nodes">
        <b>{nodes.length}</b> nodes
        {#each ['healthy', 'degraded', 'down', 'unknown'] as s}
          {#if count(nodes, 'status', s)}<span class="pill" style="background:{stateColor[s]}">{count(nodes, 'status', s)} {s}</span>{/if}
        {/each}
      </span>
      <span title="directed links">
        <b>{links.length}</b> links
        {#each ['up', 'degraded', 'down'] as s}
          {#if count(links, 'state', s)}<span class="pill" style="background:{stateColor[s]}">{count(links, 'state', s)} {s}</span>{/if}
        {/each}
      </span>
      {#if app.topo?.lastConvergenceMs != null}<span>last convergence <b>{app.topo.lastConvergenceMs === 0 && app.topo.convergenceTiming === "poll" ? "within 1 poll" : fmtMs(app.topo.lastConvergenceMs)}</b>
        <small class="muted" title="kernel = netlink timestamps (ms precision); poll = snapshot diffs">({app.topo.convergenceTiming})</small></span>{/if}
    </div>
    {#if app.live?.openIncidents}
      <button class="inc" onclick={() => (app.view = 'incidents')}>⚠ {app.live.openIncidents} open incident{app.live.openIncidents > 1 ? 's' : ''}</button>
    {/if}
    {#if app.replay}
      <span class="replaying">REPLAY</span>
    {:else}
      <button onclick={() => startReplay(null)} title="scrub through the last hour as this node saw it">⏮ replay</button>
    {/if}
    <span class="conn" class:ok={app.connected}>{app.connected ? 'live' : 'reconnecting…'}</span>
  </header>

  <nav>
    {#each views as v}
      <button class:active={app.view === v} onclick={() => (app.view = v)}>{v}</button>
    {/each}
  </nav>

  <main>
    <div class="view">
      <!-- Cytoscape and Leaflet are loaded only when their view is opened. -->
      {#if app.view === 'graph'}{#await import('./lib/GraphView.svelte') then m}<m.default />{/await}
      {:else if app.view === 'map'}{#await import('./lib/MapView.svelte') then m}<m.default />{/await}
      {:else if app.view === 'reachability'}<Reach />
      {:else if app.view === 'incidents'}<Incidents />
      {:else if app.view === 'config'}<Config />
      {:else if app.view === 'links'}<LinkTable />
      {:else}<EventLog />{/if}
      {#if (app.view === 'graph' || app.view === 'map') && app.topo}
        <div class="legend">
          <span><i style="background:{stateColor.up}"></i>up</span>
          <span><i style="background:{stateColor.degraded}"></i>degraded</span>
          <span><i style="background:{stateColor.down}"></i>down</span>
          <span><i style="background:{stateColor.unknown}"></i>unknown</span>
          <label class="v6"><input type="checkbox" bind:checked={app.showV6} /> IPv6 sessions</label>
          <span class="muted">solid = measured here · faint = OSPF database · dotted = inferred from routes · arrow = direction · thickness = throughput</span>
        </div>
      {/if}
      {#if app.view === 'graph' || app.view === 'map'}<ReplayBar />{/if}
    </div>

    <aside>
      <PathPicker />
      {#if app.selected?.type === 'node'}
        {#key app.selected.id}<NodeDetail id={app.selected.id} />{/key}
      {:else if app.selected?.type === 'link'}
        {#key app.selected.id}<LinkDetail id={app.selected.id} />{/key}
      {:else}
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

<style>
  .app {
    display: grid;
    grid-template-rows: auto auto 1fr;
    height: 100vh;
  }
  header {
    display: flex;
    align-items: center;
    gap: 24px;
    padding: 10px 16px;
    background: #0b1222;
    border-bottom: 1px solid #1e293b;
  }
  h1 {
    font-size: 17px;
    margin: 0;
    white-space: nowrap;
  }
  h1 .self {
    color: #38bdf8;
  }
  h1 small {
    margin-left: 6px;
    font-size: 12px;
    font-weight: 400;
    color: #64748b;
  }
  .stats {
    display: flex;
    gap: 20px;
    flex: 1;
    flex-wrap: wrap;
    font-size: 13px;
  }
  .pill {
    color: #0f172a;
    border-radius: 10px;
    padding: 1px 7px;
    margin-left: 4px;
    font-size: 11px;
    font-weight: 600;
  }
  .inc {
    background: #7f1d1d;
    border-color: #ef4444;
    animation: blink 1.4s infinite;
  }
  @keyframes blink {
    50% {
      opacity: 0.6;
    }
  }
  .replaying {
    color: #a5b4fc;
    font-weight: 700;
    letter-spacing: 1px;
  }
  .conn {
    font-size: 12px;
    color: #f87171;
  }
  .conn.ok {
    color: #22c55e;
  }
  nav {
    display: flex;
    gap: 2px;
    padding: 0 12px;
    background: #0b1222;
    border-bottom: 1px solid #1e293b;
  }
  nav button {
    border: none;
    background: none;
    border-bottom: 2px solid transparent;
    border-radius: 0;
    padding: 8px 14px;
    text-transform: capitalize;
  }
  nav button.active {
    border-bottom-color: #38bdf8;
    color: #f8fafc;
  }
  main {
    display: grid;
    grid-template-columns: 1fr 400px;
    min-height: 0;
  }
  .view {
    position: relative;
    min-height: 0;
    overflow: hidden;
  }
  aside {
    border-left: 1px solid #1e293b;
    overflow-y: auto;
    background: #0b1222;
  }
  .legend {
    position: absolute;
    left: 12px;
    bottom: 12px;
    z-index: 1000;
    display: flex;
    gap: 12px;
    font-size: 12px;
    background: #0f172add;
    padding: 6px 10px;
    border-radius: 6px;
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
    border-bottom: 1px solid #1e293b;
    border-radius: 0;
    padding: 4px 0;
    font-size: 12px;
  }
  @media (max-width: 900px) {
    main {
      grid-template-columns: 1fr;
      grid-template-rows: 60vh auto;
    }
  }
</style>
