<script>
  import { api } from './state.svelte.js';

  let tables = $state([]);
  let filter = $state('');

  $effect(() => {
    const load = () => api('/api/v1/protocols').then((t) => (tables = t)).catch(() => {});
    load();
    const timer = setInterval(load, 5000);
    return () => clearInterval(timer);
  });

  const matches = (table) => !filter || `${table.protocol} ${table.title} ${table.rows?.flat().join(' ') ?? ''} ${table.raw ?? ''}`.toLowerCase().includes(filter.toLowerCase());
  let protocols = $derived(
    Object.entries(Object.groupBy(tables.filter(matches), (t) => t.protocol)),
  );

  function visibleColumns(table) {
    return table.columns.map((name, i) => ({ name, i })).filter(({ i }) => table.rows.some((row) => row[i] !== ''));
  }

  const healthy = (table, cell, i) => table.session?.state && table.columns[i] === table.session.state && table.session.up.some((up) => up.toLowerCase() === cell.toLowerCase());
  const unhealthy = (table, cell, i) => table.session?.state && table.columns[i] === table.session.state && !healthy(table, cell, i);
</script>

<div class="wrap">
  <input bind:value={filter} placeholder="filter protocols, neighbors, prefixes…" />
  {#each protocols as [protocol, group]}
    <h3>{protocol}</h3>
    {#each group as table}
      <section>
        <h4>{table.title}</h4>
        {#if table.raw}
          <pre>{table.raw}</pre>
        {:else}
          <div class="scroll">
            <table>
              <thead><tr>{#each visibleColumns(table) as c}<th>{c.name}</th>{/each}</tr></thead>
              <tbody>
                {#each table.rows as row}
                  <tr>
                    {#each visibleColumns(table) as c}
                      <td class:good={healthy(table, row[c.i], c.i)} class:bad={unhealthy(table, row[c.i], c.i)}>{row[c.i]}</td>
                    {/each}
                  </tr>
                {/each}
              </tbody>
            </table>
          </div>
        {/if}
      </section>
    {/each}
  {:else}
    <p class="muted">
      {tables.length ? 'Nothing matches.' : 'No protocol tables yet. They appear for daemons FRR is running (LDP, PIM, VRRP, EIGRP, Babel, NHRP, EVPN, VRF BGP, …).'}
    </p>
  {/each}
</div>

<style>
  .wrap {
    padding: 16px 20px;
    height: 100%;
    overflow: auto;
    box-sizing: border-box;
  }
  input {
    width: min(420px, 100%);
  }
  h3 {
    margin-top: 20px;
    padding-bottom: 4px;
    border-bottom: 1px solid var(--border);
  }
  section {
    margin-bottom: 14px;
  }
  .scroll {
    overflow-x: auto;
  }
  td {
    white-space: nowrap;
  }
  .good {
    color: #34d399;
  }
  .bad {
    color: #f87171;
  }
  pre {
    background: var(--bg-card);
    border: 1px solid var(--border);
    border-radius: var(--radius);
    padding: 10px;
    font-size: 12px;
    overflow-x: auto;
  }
</style>
