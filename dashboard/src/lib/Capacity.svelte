<script>
  import { api } from './state.svelte.js';
  import { fmtBps } from './util.js';

  let loads = $state([]);

  $effect(() => {
    const load = () => api('/api/v1/capacity').then((l) => (loads = l)).catch(() => {});
    load();
    const timer = setInterval(load, 3000);
    return () => clearInterval(timer);
  });

  const level = (pct) => (pct >= 80 ? 'hot' : pct >= 50 ? 'warm' : 'cool');
</script>

<div class="wrap">
  <table>
    <thead><tr><th>interface</th><th>capacity</th><th>in</th><th>out</th><th>peak</th><th class="bar">utilization</th><th>errors</th></tr></thead>
    <tbody>
      {#each loads as l (l.name)}
        <tr>
          <td>{l.name}</td>
          <td>{l.speedMbps ? `${l.speedMbps} Mbps` : '–'}</td>
          <td>{fmtBps(l.rxBps)}</td>
          <td>{fmtBps(l.txBps)}</td>
          <td>{fmtBps(l.peakBps)}</td>
          <td class="bar">
            {#if l.speedMbps}
              <div class="track"><div class="fill {level(l.utilizationPct)}" style="width:{Math.min(l.utilizationPct, 100)}%"></div></div>
              <small>{l.utilizationPct}%</small>
            {:else}<span class="muted">capacity unknown</span>{/if}
          </td>
          <td class:bad={l.errors}>{l.errors || ''}</td>
        </tr>
      {:else}
        <tr><td colspan="7" class="muted">No interface counters yet.</td></tr>
      {/each}
    </tbody>
  </table>
  <p class="muted">Sorted by load. Capacity comes from the link speed the kernel reports; virtual interfaces report none.</p>
</div>

<style>
  .wrap {
    padding: 16px 20px;
    height: 100%;
    overflow: auto;
    box-sizing: border-box;
  }
  .bar {
    min-width: 180px;
  }
  .track {
    display: inline-block;
    width: 120px;
    height: 8px;
    margin-right: 8px;
    background: var(--bg-card);
    border-radius: 4px;
    overflow: hidden;
    vertical-align: middle;
  }
  .fill {
    height: 100%;
  }
  .cool {
    background: #10b981;
  }
  .warm {
    background: #f59e0b;
  }
  .hot {
    background: #ef4444;
  }
  .bad {
    color: #f87171;
  }
</style>
