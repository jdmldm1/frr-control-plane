<script>
  import { app, api, select } from './state.svelte.js';
  import { fmtMs, fmtPct } from './util.js';

  let reach = $state(null);
  let lastFetch = 0;
  $effect(() => {
    app.topo;
    if (Date.now() - lastFetch < 1500) return;
    lastFetch = Date.now();
    api('/api/v1/reachability').then((r) => (reach = r)).catch(() => {});
  });

  function cls(r) {
    if (!r.reachable) return 'no';
    if (r.lossPct > 0 || !r.route) return 'warn';
    return 'yes';
  }
</script>

<div class="wrap">
  {#if reach}
    <h3>Reachability from {reach.self}</h3>
    <p class="muted">
      End-to-end UDP probes from this node to each router ID, next to this node's own route to it. Other nodes' reachability
      is on their own dashboards.
    </p>
    <table>
      <thead>
        <tr><th>destination</th><th>reachable</th><th>route</th><th>next hops</th><th>rtt</th><th>one-way</th><th>loss →/←</th><th>IPv6</th><th>in view</th></tr>
      </thead>
      <tbody>
        {#each reach.rows as r (r.node)}
          <tr class="click" onclick={() => select('node', r.node)}>
            <td><b>{r.node}</b><br /><small>{r.routerId}</small></td>
            <td><span class="pill {cls(r)}">{r.reachable ? 'yes' : 'no'}</span>{#if r.probed == null}<br /><small>not probed</small>{/if}</td>
            <td>{#if r.route}{r.route.protocol}<br /><small>{r.route.prefix} · metric {r.route.metric}</small>{:else}<span class="bad">no route</span>{/if}</td>
            <td>
              {#each r.route?.nextHops ?? [] as nh, i}<div>{r.route.vias?.[i] ?? ''} <small>{nh}</small></div>{:else}{r.route ? 'connected' : '–'}{/each}
              {#if r.route?.nextHops?.length > 1}<small class="ecmp">ECMP</small>{/if}
            </td>
            <td>{fmtMs(r.latencyMs)}</td>
            <td>{fmtMs(r.oneWayMs)}</td>
            <td>{fmtPct(r.lossPct)}{#if r.forwardLossPct != null}<br /><small>{fmtPct(r.forwardLossPct)} / {fmtPct(r.reverseLossPct)}</small>{/if}</td>
            <td>
              {#if r.reachable6 == null}<small class="muted">–</small>
              {:else}<span class="pill {r.reachable6 ? 'yes' : 'no'}">{r.reachable6 ? 'yes' : 'no'}</span><br /><small>{fmtMs(r.latency6Ms)}{r.route6 ? ` · ${r.route6.protocol}` : ''}</small>{/if}
            </td>
            <td title="a path exists over non-down links in this node's view">{r.graph ? 'path' : 'no path'}</td>
          </tr>
        {:else}
          <tr><td colspan="9" class="muted">No other routers known yet.</td></tr>
        {/each}
      </tbody>
    </table>
  {:else}
    <div class="muted">Waiting for data…</div>
  {/if}
</div>

<style>
  .wrap {
    padding: 20px;
    overflow: auto;
    height: 100%;
    box-sizing: border-box;
  }
  table {
    max-width: 980px;
  }
  td {
    padding: 8px 6px;
  }
  .pill {
    display: inline-block;
    border-radius: 10px;
    padding: 1px 9px;
    font-weight: 600;
    color: #0f172a;
  }
  .yes {
    background: #22c55e;
  }
  .warn {
    background: #eab308;
  }
  .no {
    background: #ef4444;
  }
  .ecmp {
    color: #38bdf8;
    font-weight: 600;
  }
  .bad {
    color: #f87171;
  }
</style>
