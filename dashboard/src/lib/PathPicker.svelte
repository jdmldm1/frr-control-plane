<script>
  import { app, refreshPath, select, runTrace } from './state.svelte.js';
  import { fmtMs } from './util.js';

  let nodes = $derived(app.topo ? app.topo.nodes.map((n) => n.id) : []);
  let linkById = $derived(Object.fromEntries((app.topo?.links ?? []).map((l) => [l.id, l])));

  function clear() {
    app.pathQuery = { src: app.topo?.self ?? '', dst: '', metric: app.pathQuery.metric };
    app.path = null;
  }
</script>

<section>
  <h3>Shortest path</h3>
  <div class="row">
    <select bind:value={app.pathQuery.src} onchange={refreshPath}>
      <option value="">source…</option>
      {#each nodes as n}<option value={n}>{n}</option>{/each}
    </select>
    <span>→</span>
    <select bind:value={app.pathQuery.dst} onchange={refreshPath}>
      <option value="">destination…</option>
      {#each nodes as n}<option value={n}>{n}</option>{/each}
    </select>
  </div>
  <div class="row">
    <label><input type="radio" bind:group={app.pathQuery.metric} value="cost" onchange={refreshPath} /> routing cost</label>
    <label><input type="radio" bind:group={app.pathQuery.metric} value="latency" onchange={refreshPath} /> latency</label>
    {#if app.pathQuery.src || app.pathQuery.dst}<button onclick={clear}>clear</button>{/if}
  </div>
  {#if app.path}
    {#if app.path.found}
      <div class="result">
        <div class="hops">
          {#each app.path.path.nodes as n, i}
            {#if i > 0}
              {@const l = linkById[app.path.path.edges[i - 1]]}
              <button class="hop" onclick={() => select('link', l?.id)}>→ {l?.protocol ?? '?'}{l?.latencyMs != null ? ` ${fmtMs(l.latencyMs)}` : ''} →</button>
            {/if}
            <button class="node" onclick={() => select('node', n)}>{n}</button>
          {/each}
        </div>
        <div class="muted">
          {app.path.path.nodes.length - 1} hops · total {app.pathQuery.metric === 'latency' ? fmtMs(app.path.path.cost) : `cost ${app.path.path.cost}`}
        </div>
      </div>
    {:else}
      <div class="bad">No path: {app.pathQuery.dst} is unreachable from {app.pathQuery.src}.</div>
    {/if}
  {/if}
  {#if app.pathQuery.dst && app.pathQuery.src === app.topo?.self && !app.replay}
    <div class="row trace-row">
      <button class="trace-btn" disabled={app.traceBusy} onclick={() => runTrace(app.pathQuery.dst)}>
        {app.traceBusy ? 'tracing…' : '⌁ trace actual path'}
      </button>
      {#if app.trace}<button onclick={() => (app.trace = null)}>hide</button>{/if}
    </div>
  {/if}
  {#if app.trace}
    <div class="trace">
      {#if app.trace.error}
        <div class="bad">{app.trace.error}</div>
      {:else}
        <div class={app.trace.matches ? 'ok' : 'bad'}>
          {app.trace.matches ? '✓ traffic follows the routing table' : '✕ traffic does not leave via the route'}
          {#if app.trace.routeVias.length > 1}({app.trace.routeVias.length} ECMP next hops){/if}
        </div>
        {#if app.trace.paths?.length > 1}<div class="muted">{app.trace.paths.length} different paths across {app.trace.flows.length} flows (ECMP)</div>{/if}
        {#each app.trace.flows as f}
          <div class="flow">
            <small class="muted">flow :{f.srcPort}{f.reached ? '' : ' · did not reach'}{f.incomplete ? ' · a hop did not answer (ICMP rate limit), not compared' : ''}</small>
            {#each f.hops as h}
              <div class="hop-row">
                <span class="ttl">{h.ttl}</span>
                <span>{h.node || h.address || '*'}</span>
                <small class="muted">{h.node ? h.address : ''}</small>
                <span class="rtt">{h.address ? fmtMs(h.rttMs) : 'no answer'}</span>
              </div>
            {/each}
          </div>
        {/each}
        {#if app.trace.predicted.length && app.trace.paths?.[0]?.join('>') !== app.trace.predicted.join('>')}
          <div class="muted">predicted in this view: {app.trace.predicted.join(' → ')}</div>
        {/if}
      {/if}
    </div>
  {/if}
</section>

<style>
  .row {
    display: flex;
    gap: 6px;
    align-items: center;
    margin-bottom: 6px;
    flex-wrap: wrap;
  }
  select {
    flex: 1;
  }
  .hops {
    display: flex;
    flex-wrap: wrap;
    gap: 3px;
    align-items: center;
  }
  .node {
    background: #1e3a8a;
    border-color: #3b82f6;
  }
  .hop {
    background: none;
    border: none;
    color: #9ca3af;
    font-size: 11px;
    padding: 0 2px;
  }
  .trace {
    margin-top: 6px;
    font-size: 12px;
  }
  .trace .ok {
    color: #34d399;
  }
  .trace-btn {
    border-color: #a855f7;
    color: #d8b4fe;
  }
  .flow {
    margin-top: 4px;
    padding-left: 6px;
    border-left: 2px solid #a855f7;
  }
  .hop-row {
    display: flex;
    gap: 8px;
  }
  .ttl {
    width: 14px;
    color: #6b7280;
  }
  .rtt {
    margin-left: auto;
  }
  .bad {
    color: #f87171;
  }
</style>
