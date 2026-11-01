<script>
  import { app, select } from './state.svelte.js';
  import { stateColor, seenLabel, fmtMs, fmtPct, fmtBps, fmtDur } from './util.js';

  let sortKey = $state('id');
  let asc = $state(true);
  const order = { down: 0, degraded: 1, up: 2 };

  const sortValue = (l, key) => (key === 'state' ? order[l.state] : key === 'bfd' ? (l.bfd?.detectMs ?? -1) : (l[key] ?? -1));

  let links = $derived(
    [...(app.topo?.links ?? [])].sort((a, b) => {
      const va = sortValue(a, sortKey);
      const vb = sortValue(b, sortKey);
      return (va < vb ? -1 : va > vb ? 1 : 0) * (asc ? 1 : -1);
    }),
  );

  function sortBy(k) {
    if (sortKey === k) asc = !asc;
    else (sortKey = k), (asc = true);
  }

  const cols = [
    ['id', 'link'],
    ['protocol', 'proto'],
    ['seen', 'known via'],
    ['state', 'state'],
    ['cost', 'cost'],
    ['latencyMs', 'rtt'],
    ['oneWayMs', 'one-way'],
    ['jitterMs', 'jitter'],
    ['lossPct', 'loss'],
    ['throughputBps', 'throughput'],
    ['bfd', 'bfd detect'],
    ['uptimeSec', 'uptime'],
    ['flaps', 'flaps'],
  ];
</script>

<div class="wrap">
  <table>
    <thead>
      <tr>
        {#each cols as [k, label]}
          <th class="click" onclick={() => sortBy(k)}>{label}{sortKey === k ? (asc ? ' ▲' : ' ▼') : ''}</th>
        {/each}
      </tr>
    </thead>
    <tbody>
      {#each links as l (l.id)}
        <tr class="click" class:sel={app.selected?.id === l.id} onclick={() => select('link', l.id)}>
          <td>{l.source} → {l.target}</td>
          <td>{l.protocol}</td>
          <td class="muted">{seenLabel[l.seen]}</td>
          <td><span class="dot" style="background:{stateColor[l.state]}"></span>{l.state}{#if l.reason || l.note}<br /><small class="muted">{l.reason || l.note}</small>{/if}</td>
          <td>{l.cost}</td>
          <td>{fmtMs(l.latencyMs)}</td>
          <td>{fmtMs(l.oneWayMs)}</td>
          <td>{fmtMs(l.jitterMs)}</td>
          <td>{fmtPct(l.lossPct)}</td>
          <td>{fmtBps(l.throughputBps)}</td>
          <td style="color:{l.bfd?.status === 'up' ? '#22c55e' : l.bfd ? '#ef4444' : 'inherit'}">{l.bfd ? `${l.bfd.status} · ${l.bfd.detectMs} ms` : '–'}</td>
          <td>{fmtDur(l.uptimeSec)}</td>
          <td>{l.flaps}</td>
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
  .sel {
    background: #1e3a5f;
  }
</style>
