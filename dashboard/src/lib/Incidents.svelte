<script>
  import { onMount } from 'svelte';
  import { app, api, select, startReplay, openCompare, authedUrl } from './state.svelte.js';
  import { severityColor, fmtDur } from './util.js';

  let incidents = $state([]);
  let showStartup = $state(false);

  onMount(() => {
    const load = () => api('/api/v1/incidents?limit=100').then((i) => (incidents = i)).catch(() => {});
    load();
    const t = setInterval(load, 2000);
    return () => clearInterval(t);
  });

  let shown = $derived(incidents.filter((i) => showStartup || i.title !== 'Agent started'));
  const time = (t) => new Date(t).toLocaleString([], { hour12: false, month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit', second: '2-digit' });
  function offset(inc, t) {
    const ms = new Date(t) - new Date(inc.start);
    return ms < 1000 ? `+${ms} ms` : `+${(ms / 1000).toFixed(ms < 10000 ? 1 : 0)} s`;
  }
  function duration(inc) {
    const end = inc.end ? new Date(inc.end) : new Date();
    return fmtDur((end - new Date(inc.start)) / 1000) || '<1s';
  }
  async function replay(inc) {
    const start = new Date(inc.start).getTime();
    if (await startReplay(start - 5000, Date.now() - start + 10 * 60 * 1000)) app.view = 'graph';
  }
  const compare = (inc) => openCompare(new Date(inc.start).getTime() - 5000, new Date(inc.end ?? inc.lastActivity).getTime() + 30000);
  function openSubject(s) {
    const [a, b] = s.split('–');
    if (b) {
      const l = app.topo?.links.find((l) => l.source === a && l.target === b);
      if (l) select('link', l.id);
    } else select('node', s);
  }
</script>

<div class="wrap">
  <div class="bar">
    <h3>Incidents on {app.topo?.self}</h3>
    <label class="muted"><input type="checkbox" bind:checked={showStartup} /> show agent restarts</label>
  </div>
  {#each shown as inc (inc.id)}
    <article class={inc.status} style="border-left-color:{severityColor[inc.severity]}">
      <header>
        <span class="status {inc.status}">{inc.status}</span>
        <h4>{inc.title}</h4>
        <button onclick={() => compare(inc)} title="compare the network before and after">⇄ compare</button>
        <button onclick={() => replay(inc)} title="replay this incident on the graph">▶ replay</button>
        <a class="button" href={authedUrl(`/api/v1/report?incident=${inc.id}`)} download="incident-{inc.id}.md" title="download as markdown">⤓ report</a>
      </header>
      <div class="meta">
        <span>{time(inc.start)}</span>
        <span>lasted {duration(inc)}</span>
        {#if inc.routeChanges}<span>{inc.routeChanges} route changes</span>{/if}
        {#if inc.convergenceMs != null}<span class="conv">{inc.convergenceMs === 0 ? "converged within 1 poll" : `converged in ${inc.convergenceMs < 10 ? inc.convergenceMs.toFixed(1) : Math.round(inc.convergenceMs)} ms`}</span>{/if}
        <span>{inc.eventCount} events</span>
      </div>
      {#if inc.subjects.length}
        <div class="chips">{#each inc.subjects as s}<button class="chip" onclick={() => openSubject(s)}>{s}</button>{/each}</div>
      {/if}
      <ol>
        {#each inc.steps as st}
          <li>
            <span class="off">{offset(inc, st.t)}</span>
            <span class="dot" style="background:{severityColor[st.severity]}"></span>
            <span>{st.text}{#if st.count > 1 && !st.text.includes('route change')}<small> (both directions)</small>{/if}</span>
          </li>
        {/each}
      </ol>
    </article>
  {:else}
    <p class="muted">No incidents. Try <code>scripts/fault.sh down a b</code>, or a link's fault buttons in simulation.</p>
  {/each}
</div>

<style>
  .wrap {
    padding: 16px 20px;
    height: 100%;
    overflow: auto;
    box-sizing: border-box;
  }
  .bar {
    display: flex;
    justify-content: space-between;
    align-items: center;
    max-width: 900px;
  }
  article {
    max-width: 900px;
    background: #0f1623;
    border: 1px solid #1f2937;
    border-left: 4px solid;
    border-radius: 8px;
    padding: 10px 14px;
    margin: 10px 0;
  }
  article.resolved {
    opacity: 0.8;
  }
  header {
    display: flex;
    gap: 10px;
    align-items: center;
  }
  h4 {
    margin: 0;
    flex: 1;
    font-size: 14px;
  }
  .status {
    font-size: 11px;
    font-weight: 700;
    text-transform: uppercase;
    border-radius: 4px;
    padding: 1px 6px;
    color: #030712;
    background: #6b7280;
  }
  .status.active {
    background: #ef4444;
    animation: pulse 1.2s infinite;
  }
  .status.ongoing {
    background: #f59e0b;
  }
  .status.resolved {
    background: #10b981;
  }
  @keyframes pulse {
    50% {
      opacity: 0.45;
    }
  }
  .meta {
    display: flex;
    gap: 14px;
    font-size: 12px;
    color: #9ca3af;
    margin: 4px 0;
  }
  .conv {
    color: #3b82f6;
    font-weight: 600;
  }
  .chip {
    border: none;
    cursor: pointer;
  }
  ol {
    list-style: none;
    padding: 0;
    margin: 6px 0 0;
    font-size: 12px;
  }
  li {
    display: flex;
    gap: 8px;
    align-items: baseline;
    padding: 2px 0;
  }
  .off {
    width: 64px;
    flex: none;
    text-align: right;
    color: #6b7280;
    font-variant-numeric: tabular-nums;
  }
  .dot {
    width: 7px;
    height: 7px;
    flex: none;
    margin: 0;
  }
  code {
    color: #d1d5db;
  }
</style>
