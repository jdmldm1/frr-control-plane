<script>
  import { app, api, select, configMarkers } from './state.svelte.js';
  import { stateColor, severityColor, seenLabel, fmtMs, fmtPct, fmtBytes, fmtDur, fmtTime, ago } from './util.js';
  import Sparkline from './Sparkline.svelte';
  import RangePicker from './RangePicker.svelte';

  let { id } = $props();
  let detail = $state(null);
  let history = $state([]);
  let picked = $state(null);

  // Refresh the detail payload whenever a new topology arrives (about once a
  // second); long history windows change slowly, so refresh those less often.
  let lastFetch = 0;
  let lastHistory = 0;
  let fetchedRange = '';
  $effect(() => {
    app.topo;
    const range = app.historyRange;
    const now = Date.now();
    const want = id;
    if (now - lastFetch >= 1500 || detail?.node.id !== id) {
      lastFetch = now;
      api(`/api/v1/nodes/${encodeURIComponent(want)}`).then((d) => want === id && (detail = d)).catch(() => (detail = null));
    }
    if (range !== fetchedRange || now - lastHistory >= (range === '10m' ? 1500 : 15000)) {
      lastHistory = now;
      fetchedRange = range;
      api(`/api/v1/nodes/${encodeURIComponent(want)}/history?range=${range}`).then((h) => want === id && (history = h)).catch(() => {});
    }
  });

  let node = $derived(app.topo?.nodes.find((n) => n.id === id));
  let snap = $derived(detail?.snapshot);
  let selectedRoutes = $derived((snap?.routes ?? []).filter((r) => r.selected));
  // Other routers only have what this node sees of them: links and events.
  let tabs = $derived(
    node?.self
      ? ['neighbors', 'links', 'interfaces', 'routes', 'probes', ...(snap?.bfdPeers?.length ? ['bfd'] : []), 'events']
      : ['links', 'events'],
  );
  // "frr-worker 10.10.12.2, frr-worker3 10.10.14.4": every next hop of an ECMP route.
  const hopList = (r) =>
    r.nextHops?.length ? r.nextHops.map((nh, i) => `${r.vias?.[i] ?? ''} ${nh}`.trim()).join(', ') : 'connected';
  let tab = $derived(tabs.includes(picked) ? picked : tabs[0]);
</script>

{#if node}
  <section>
    <div class="title">
      <span class="dot" style="background:{stateColor[node.status]}"></span>
      <h3>{node.id}{node.self ? ' (this node)' : ''}</h3>
      <button class="x" onclick={() => select(null)}>✕</button>
    </div>
    {#if !node.self}
      <div class="kv">
        <span>Status</span><b style="color:{stateColor[node.status]}">{node.status}</b>
        <span>Router ID</span><b>{node.routerId}</b>
        <span>Known via</span><b>{node.sources.join(', ')}</b>
        <span>Route</span><b>{node.route ? `${node.route.prefix} · ${node.route.protocol} · metric ${node.route.metric}` : 'none'}</b>
        <span>Next hop{node.route?.nextHops?.length > 1 ? 's (ECMP)' : ''}</span><b>{node.route ? hopList(node.route) : '–'}</b>
        <span>Probe RTT</span><b>{fmtMs(node.probeLatencyMs)}</b>
        <span>One-way</span><b>{fmtMs(node.probeOneWayMs)}</b>
        <span>Probe loss</span><b>{fmtPct(node.probeLossPct)}</b>
        {#if node.route6 || node.probeLoss6Pct != null}
          <span>IPv6 route</span><b>{node.route6 ? `${node.route6.prefix} · ${node.route6.protocol} via ${hopList(node.route6)}` : 'none'}</b>
          <span>IPv6 probe</span><b>{fmtMs(node.probeLatency6Ms)} · loss {fmtPct(node.probeLoss6Pct)}</b>
        {/if}
        <span>Position</span><b>{node.position ? `${node.position.lat.toFixed(3)}, ${node.position.lng.toFixed(3)}` : '–'}</b>
      </div>
      {#if node.reasons?.length}
        <ul class="reasons">{#each node.reasons as r}<li>{r}</li>{/each}</ul>
      {/if}
      <RangePicker />
      <Sparkline times={history.map((h) => new Date(h.t).getTime())} markers={configMarkers()} label="end-to-end RTT from this node" values={history.map((h) => h.latencyMs ?? null)} color="#38bdf8" format={fmtMs} />
      <p class="muted">Seen from this node only: its routes, probes and the OSPF database. This router's own dashboard has its full detail.</p>
    {:else}
    <div class="kv">
      <span>Health</span><b style="color:{stateColor[node.status]}">{node.health} · {node.status}</b>
      <span>Router ID</span><b>{node.routerId || '–'}</b>
      <span>Last seen</span><b>{ago(node.lastSeen)}</b>
      <span>Position</span><b>{node.position ? `${node.position.lat.toFixed(3)}, ${node.position.lng.toFixed(3)}` : '–'}</b>
      <span>Neighbors</span><b>{node.neighborsUp}/{node.neighborCount} up</b>
      <span>Routes</span><b>{node.routeCount}{snap?.ospfLsaCount ? ` · ${snap.ospfLsaCount} LSAs` : ''}</b>
      <span>Link probes</span><b>{fmtMs(node.probeLatencyMs)} · loss {fmtPct(node.probeLossPct)}</b>
    </div>
    {#if node.reasons?.length}
      <ul class="reasons">{#each node.reasons as r}<li>{r}</li>{/each}</ul>
    {/if}
    {#if node.clock === 'unsynced'}
      <p class="warn">Clocks disagree with some peers, so one-way delays are hidden there and round trip is used. Sync the nodes with NTP or PTP.</p>
    {/if}
    <div class="chips">{#each node.daemons as d}<span class="chip">{d}</span>{/each}</div>
    <RangePicker />
    <Sparkline times={history.map((h) => new Date(h.t).getTime())} markers={configMarkers()} label="health" values={history.map((h) => h.health)} color="#22c55e" />
    <Sparkline times={history.map((h) => new Date(h.t).getTime())} markers={configMarkers()} label="route count" values={history.map((h) => h.routeCount)} color="#a78bfa" />
    {/if}
  </section>

  <section>
    <div class="tabs">
      {#each tabs as t}
        <button class:active={tab === t} onclick={() => (picked = t)}>{t}</button>
      {/each}
    </div>
    {#if !detail || (node.self && !snap)}
      <div class="muted">loading…</div>
    {:else if tab === 'neighbors'}
      <table>
        <thead><tr><th>proto</th><th>neighbor</th><th>state</th><th>uptime</th><th>pfx</th></tr></thead>
        <tbody>
          {#each snap.ospfNeighbors ?? [] as n}
            <tr><td>OSPF</td><td>{n.routerId}<br /><small>{n.address} {n.interface}</small></td>
              <td style="color:{n.state.startsWith('Full') ? '#22c55e' : '#eab308'}">{n.state}</td><td>{fmtDur(n.uptimeSec)}</td><td></td></tr>
          {/each}
          {#each snap.ospf6Neighbors ?? [] as n}
            <tr><td>OSPFv3</td><td>{n.routerId}<br /><small>{n.interface}</small></td>
              <td style="color:{n.state.startsWith('Full') ? '#22c55e' : '#eab308'}">{n.state}</td><td>{fmtDur(n.uptimeSec)}</td><td></td></tr>
          {/each}
          {#each snap.bgpPeers ?? [] as p}
            <tr><td>BGP</td><td>{p.hostname || p.routerId || p.address}<br /><small>{p.address} · AS {p.remoteAs}</small></td>
              <td style="color:{p.state === 'Established' ? '#22c55e' : '#ef4444'}">{p.state}</td><td>{fmtDur(p.uptimeSec)}</td><td>{p.prefixesReceived}</td></tr>
          {/each}
        </tbody>
      </table>
      {#if !(snap.ospfNeighbors?.length || snap.bgpPeers?.length)}<div class="muted">no dynamic routing neighbors</div>{/if}
    {:else if tab === 'links'}
      <table>
        <thead><tr><th>link</th><th>state</th><th>latency</th><th>loss</th><th>flaps</th></tr></thead>
        <tbody>
          {#each detail.links as l}
            <tr class="click" onclick={() => select('link', l.id)}>
              <td>{l.source === id ? "→" : "←"} {l.source === id ? l.target : l.source}<br /><small>{l.protocol} · {seenLabel[l.seen]}</small></td>
              <td style="color:{stateColor[l.state]}">{l.state}</td><td>{fmtMs(l.latencyMs)}</td><td>{fmtPct(l.lossPct)}</td><td>{l.flaps}</td>
            </tr>
          {/each}
        </tbody>
      </table>
    {:else if tab === 'interfaces'}
      <table>
        <thead><tr><th>if</th><th>state</th><th>address</th><th>rx</th><th>tx</th></tr></thead>
        <tbody>
          {#each snap.interfaces as i}
            <tr>
              <td>{i.name}<br /><small>mtu {i.mtu}{i.ospfCost ? ` · cost ${i.ospfCost}` : ''}</small></td>
              <td style="color:{i.up ? '#22c55e' : '#ef4444'}">{i.up ? 'up' : 'down'}</td>
              <td><small>{(i.addresses ?? []).join(' ')}</small></td>
              <td>{fmtBytes(i.rxBytes)}<br /><small>{i.rxPackets} pk{i.rxErrors ? ` · ${i.rxErrors} err` : ''}</small></td>
              <td>{fmtBytes(i.txBytes)}<br /><small>{i.txPackets} pk{i.txErrors ? ` · ${i.txErrors} err` : ''}</small></td>
            </tr>
          {/each}
        </tbody>
      </table>
    {:else if tab === 'routes'}
      <table>
        <thead><tr><th>prefix</th><th>proto</th><th>next hop</th><th>metric</th></tr></thead>
        <tbody>
          {#each selectedRoutes as r}
            <tr><td>{r.prefix}</td><td>{r.protocol}</td>
              <td>{#each (r.nextHops ?? []).filter((nh) => nh.active) as nh}<div>{nh.ip || 'connected'} <small>{nh.interface ?? ''}</small></div>{:else}{r.connected ? 'connected' : '–'}{/each}</td>
              <td>{r.distance}/{r.metric}</td></tr>
          {/each}
        </tbody>
      </table>
      {#if snap.bgpRoutes?.length}
        <h4>BGP best paths</h4>
        <table>
          <thead><tr><th>prefix</th><th>next hop</th><th>AS path</th></tr></thead>
          <tbody>{#each snap.bgpRoutes as r}<tr><td>{r.prefix}</td><td>{r.nextHop}</td><td>{r.asPath || 'local'}</td></tr>{/each}</tbody>
        </table>
      {/if}
    {:else if tab === 'bfd'}
      <table>
        <thead><tr><th>peer</th><th>status</th><th>uptime</th><th>timers</th></tr></thead>
        <tbody>
          {#each snap.bfdPeers as b}
            <tr><td>{b.peer}<br /><small>{b.interface}</small></td>
              <td style="color:{b.status === 'up' ? '#22c55e' : '#ef4444'}">{b.status}</td><td>{fmtDur(b.uptimeSec)}</td>
              <td><small>{b.txMs}/{b.rxMs} ms ×{b.multiplier}<br />detect {b.rxMs * b.multiplier} ms</small></td></tr>
          {/each}
        </tbody>
      </table>
    {:else if tab === 'probes'}
      <table>
        <thead><tr><th>target</th><th>kind</th><th>rtt</th><th>one-way</th><th>loss →/←</th></tr></thead>
        <tbody>
          {#each snap.probes ?? [] as p}
            <tr><td>{p.address}</td><td>{p.kind}</td><td>{p.received ? fmtMs(p.latencyMs) : '–'}{#if p.received > 1}<br /><small>±{fmtMs(p.jitterMs)}</small>{/if}</td><td>{fmtMs(p.forwardMs)}{#if p.clock === 'unsynced'}<br /><small class="warn">clock skew</small>{/if}</td>
              <td style="color:{p.lossPct >= 50 ? '#ef4444' : p.lossPct > 0 ? '#eab308' : 'inherit'}">{fmtPct(p.lossPct)}{#if p.forwardLossPct != null}<br /><small>{fmtPct(p.forwardLossPct)} / {fmtPct(p.reverseLossPct)}</small>{/if}</td></tr>
          {/each}
        </tbody>
      </table>
    {:else if tab === 'events'}
      {#each detail.events as e}
        <div class="ev"><small>{fmtTime(e.time)}</small> <span style="color:{severityColor[e.severity]}">{e.type}</span> {e.details}</div>
      {:else}<div class="muted">no events</div>{/each}
    {/if}
    {#if snap?.errors?.length}
      <h4>Collector errors</h4>
      {#each snap.errors as err}<div class="bad"><small>{err}</small></div>{/each}
    {/if}
  </section>
{:else}
  <section><div class="muted">Node {id} not found.</div></section>
{/if}

<style>
  .warn {
    color: #fbbf24;
    font-size: 12px;
  }
  .reasons {
    margin: 6px 0;
    padding-left: 18px;
    color: #fbbf24;
    font-size: 12px;
  }
  .ev {
    font-size: 12px;
    padding: 3px 0;
    border-bottom: 1px solid #1e293b;
  }
  .bad {
    color: #f87171;
  }
</style>
