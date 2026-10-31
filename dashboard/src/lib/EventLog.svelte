<script>
  import { app, select } from './state.svelte.js';
  import { severityColor } from './util.js';

  let filter = $state('');
  let minSeverity = $state('info');
  const rank = { info: 0, warning: 1, error: 2 };

  let shown = $derived(
    app.events.filter(
      (e) =>
        rank[e.severity] >= rank[minSeverity] &&
        (!filter || `${e.subject} ${e.type} ${e.details}`.toLowerCase().includes(filter.toLowerCase())),
    ),
  );

  function open(e) {
    if (e.kind === 'link') select('link', e.subject);
    else if (e.subject !== 'cluster') select('node', e.subject);
  }

  const fmt = (t) => new Date(t).toLocaleString([], { hour12: false, month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit', second: '2-digit' });
</script>

<div class="wrap">
  <div class="bar">
    <input placeholder="filter (node, link, type, text)…" bind:value={filter} />
    <select bind:value={minSeverity}>
      <option value="info">all</option>
      <option value="warning">warnings and errors</option>
      <option value="error">errors only</option>
    </select>
    <span class="muted">{shown.length} events</span>
  </div>
  <table>
    <thead><tr><th>time</th><th>severity</th><th>subject</th><th>type</th><th>details</th></tr></thead>
    <tbody>
      {#each shown as e (e.id)}
        <tr class="click" onclick={() => open(e)}>
          <td class="nowrap">{fmt(e.time)}</td>
          <td><span class="sev" style="background:{severityColor[e.severity]}">{e.severity}</span></td>
          <td class="nowrap">{e.subject}</td>
          <td class="nowrap">{e.type}</td>
          <td>{e.details}</td>
        </tr>
      {/each}
    </tbody>
  </table>
</div>

<style>
  .wrap {
    padding: 16px;
    height: 100%;
    overflow: auto;
    box-sizing: border-box;
  }
  .bar {
    display: flex;
    gap: 8px;
    align-items: center;
    margin-bottom: 10px;
  }
  .bar input {
    flex: 1;
    max-width: 360px;
  }
  .nowrap {
    white-space: nowrap;
  }
  .sev {
    color: #0f172a;
    border-radius: 4px;
    padding: 1px 6px;
    font-size: 11px;
    font-weight: 600;
  }
</style>
