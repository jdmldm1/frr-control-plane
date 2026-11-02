<script>
  import { app, api, select } from './state.svelte.js';
  import { fmtTime, severityColor } from './util.js';

  let prefixes = $state([]);
  let vrfs = $state(['default']);
  let vrf = $state('default');
  let result = $state(null);
  let history = $state([]);
  let missing = $state('');
  let input = $state(app.routeQuery);

  $effect(() => {
    const table = vrf;
    const load = () => {
      api('/api/v1/vrfs').then((v) => (vrfs = v)).catch(() => {});
      api(`/api/v1/routes?vrf=${encodeURIComponent(table)}`).then((p) => (prefixes = p)).catch(() => {});
    };
    load();
    const timer = setInterval(load, 5000);
    return () => clearInterval(timer);
  });

  $effect(() => {
    const query = app.routeQuery.trim();
    const table = vrf;
    input = app.routeQuery;
    missing = '';
    if (!query) {
      result = null;
      return;
    }
    api(`/api/v1/routes/lookup?q=${encodeURIComponent(query)}&vrf=${encodeURIComponent(table)}`)
      .then((r) => {
        result = r;
        api(`/api/v1/events?q=${encodeURIComponent(r.prefix)}&limit=30`).then((e) => (history = e)).catch(() => (history = []));
      })
      .catch(() => {
        result = null;
        missing = `no route covers ${query}`;
      });
  });

  const submit = (event) => {
    event.preventDefault();
    app.routeQuery = input;
  };
</script>

<div class="wrap">
  <form onsubmit={submit}>
    {#if vrfs.length > 1}
      <select bind:value={vrf} aria-label="VRF">{#each vrfs as v}<option>{v}</option>{/each}</select>
    {/if}
    <input list="prefixes" bind:value={input} placeholder="address or prefix, e.g. 10.255.0.3 or fd00:255::/64" />
    <datalist id="prefixes">{#each prefixes as p}<option value={p.prefix}></option>{/each}</datalist>
    <button>explore</button>
  </form>

  {#if result}
    <h3>{result.prefix}</h3>
    {#each result.candidates as c}
      <article class:won={c.selected}>
        <header>
          <b>{c.selected ? '✓' : '✕'} {c.protocol}</b>
          <span class="muted">distance {c.distance} · metric {c.metric}</span>
          <span class="verdict">{c.verdict}</span>
        </header>
        {#each c.nextHops as hop}
          <div class="hop" class:inactive={!hop.active}>
            {#if hop.via}<button class="link" onclick={() => select('node', hop.via)}>{hop.via}</button>{/if}
            <span>{hop.ip || 'connected'}</span><small class="muted">{hop.interface}</small>
            {#if !hop.active}<small class="bad">inactive</small>{/if}
          </div>
        {:else}
          <div class="muted">no next hop</div>
        {/each}
      </article>
    {/each}
    <h4>History of {result.prefix}</h4>
    {#each history as e (e.id)}
      <div class="past"><small>{new Date(e.time).toLocaleString([], { hour12: false })}</small> <span style="color:{severityColor[e.severity]}">●</span> {e.details}</div>
    {:else}
      <p class="muted">No changes recorded for this prefix since the agent started(persist history with HISTORY_DB to keep them across restarts).</p>
    {/each}
  {:else if missing}
    <p class="bad">{missing}</p>
  {/if}

  <h4>All routes ({prefixes.length})</h4>
  <table>
    <thead><tr><th>prefix</th><th>protocol</th><th>next hops</th><th>candidates</th></tr></thead>
    <tbody>
      {#each prefixes as p (p.prefix)}
        <tr class="click" class:sel={result?.prefix === p.prefix} onclick={() => (app.routeQuery = p.prefix)}>
          <td>{p.prefix}</td><td>{p.protocol}</td><td>{p.nextHops || 'connected'}</td><td>{p.candidates > 1 ? p.candidates : ''}</td>
        </tr>
      {/each}
    </tbody>
  </table>
</div>

<style>
  .wrap {
    padding: 16px 20px;
    height: 100%;
    overflow: auto;
    box-sizing: border-box;
  }
  form {
    display: flex;
    gap: 8px;
    max-width: 640px;
  }
  input {
    flex: 1;
  }
  article {
    max-width: 760px;
    background: #0f1623;
    border: 1px solid #1f2937;
    border-left: 4px solid #475569;
    border-radius: 8px;
    padding: 8px 12px;
    margin: 8px 0;
  }
  article.won {
    border-left-color: #10b981;
  }
  header {
    display: flex;
    gap: 14px;
    align-items: baseline;
  }
  .verdict {
    margin-left: auto;
    font-size: 12px;
    color: #9ca3af;
  }
  .hop {
    display: flex;
    gap: 10px;
    align-items: baseline;
    padding: 2px 0 2px 16px;
    font-size: 12px;
  }
  .hop.inactive {
    opacity: 0.6;
  }
  .link {
    padding: 0 6px;
    font-size: 12px;
  }
  .bad {
    color: #f87171;
  }
  tr.sel {
    background: #172554;
  }
  .past {
    font-size: 12px;
    padding: 3px 0;
    border-bottom: 1px solid var(--border);
  }
</style>
