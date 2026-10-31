<script>
  import { app, refreshPath, select } from './state.svelte.js';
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
    background: #0c4a6e;
    border-color: #38bdf8;
  }
  .hop {
    background: none;
    border: none;
    color: #94a3b8;
    font-size: 11px;
    padding: 0 2px;
  }
  .bad {
    color: #f87171;
  }
</style>
