<script>
  import { app, api, select, configMarkers } from './state.svelte.js';
  import { stateColor, seenLabel, fmtMs, fmtPct, fmtBps, fmtDur, ago } from './util.js';
  import Sparkline from './Sparkline.svelte';
  import RangePicker from './RangePicker.svelte';
  import Changes from './Changes.svelte';

  let { id } = $props();
  let history = $state([]);
  let simMsg = $state('');

  let link = $derived(app.topo?.links.find((l) => l.id === id));
  let reverse = $derived(link && app.topo.links.find((l) => l.source === link.target && l.target === link.source && l.protocol === link.protocol));

  let lastFetch = 0;
  let fetchedId = '';
  $effect(() => {
    app.topo;
    const range = app.historyRange;
    if (Date.now() - lastFetch < (range === "10m" ? 1500 : 15000) && fetchedId === id + range) return;
    lastFetch = Date.now();
    fetchedId = id + range;
    const want = id;
    api(`/api/v1/links/history?id=${encodeURIComponent(want)}&range=${range}`).then((h) => want === id && (history = h)).catch(() => {});
  });

  async function fault(kind, value = 0) {
    try {
      const r = await api('/api/v1/sim/fault', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ a: link.source, b: link.target, kind, value }),
      });
      simMsg = r.ok;
    } catch (e) {
      simMsg = String(e).includes('404') ? 'Fault API needs -simulate; on kind use scripts/fault.sh' : String(e);
    }
  }
</script>

{#if link}
  <section>
    <div class="title">
      <span class="dot" style="background:{stateColor[link.state]}"></span>
      <h3>{link.source} → {link.target}</h3>
      <button class="x" onclick={() => select(null)}>✕</button>
    </div>
    <div class="kv">
      <span>State</span><b style="color:{stateColor[link.state]}">{link.state}{link.reason ? ` (${link.reason})` : ''}</b>
      <span>Protocol</span><b>{link.protocol}</b>
      <span>Known via</span><b>{seenLabel[link.seen]}</b>
      <span>Cost</span><b>{link.cost}</b>
      <span>Interface</span><b>{link.interface || '–'} → {link.peerAddress}</b>
      <span>Latency (RTT)</span><b>{fmtMs(link.latencyMs)}</b>
      <span>One-way delay</span><b>{fmtMs(link.oneWayMs)}</b>
      <span>Jitter</span><b>{fmtMs(link.jitterMs)}</b>
      <span>Loss ({link.seen === "local" ? "this direction" : "round trip"})</span><b>{fmtPct(link.lossPct)}</b>
      {#if link.bfd}
        <span>BFD</span><b style="color:{link.bfd.status === 'up' ? '#10b981' : '#ef4444'}">{link.bfd.status}</b>
        <span>BFD detects in</span><b>{link.bfd.detectMs} ms <small class="muted">({link.bfd.txMs}/{link.bfd.rxMs} ms × {link.bfd.multiplier})</small></b>
        {#if link.bfd.uptimeSec}<span>BFD uptime</span><b>{fmtDur(link.bfd.uptimeSec)}</b>{/if}
      {/if}
      {#if link.bgp}
        <span>BGP AS</span><b>{link.bgp.localAs}{link.bgp.external ? ' (eBGP)' : ' (iBGP)'}</b>
        <span>Prefixes</span><b>{link.bgp.prefixesAccepted} received · {link.bgp.prefixesSent} sent</b>
        <span>Timers</span><b>hold {link.bgp.holdSec}s · keepalive {link.bgp.keepaliveSec}s</b>
        <span>Established</span><b>{link.bgp.connectionsEstablished}× · dropped {link.bgp.connectionsDropped}×</b>
        {#if link.bgp.lastResetReason}<span>Last reset</span><b>{link.bgp.lastResetReason}</b>{/if}
        <span>Notifications</span><b>{link.bgp.notificationsReceived} received · {link.bgp.notificationsSent} sent</b>
      {/if}
      {#if link.note}<span>Note</span><b>{link.note}</b>{/if}
      <span>Throughput</span><b>{fmtBps(link.throughputBps)}</b>
      <span>Session uptime</span><b>{fmtDur(link.uptimeSec)}</b>
      <span>Flaps</span><b>{link.flaps}</b>
      <span>Last change</span><b>{ago(link.lastChange)}</b>
    </div>
    <div class="row">
      <button onclick={() => select('node', link.source)}>{link.source}</button>
      <button onclick={() => select('node', link.target)}>{link.target}</button>
      {#if reverse}<button onclick={() => select('link', reverse.id)}>reverse direction</button>{/if}
    </div>
    {#if link.seen === 'local'}
    <RangePicker />
    <Sparkline times={history.map((h) => new Date(h.t).getTime())} markers={configMarkers()} label="one-way delay" values={history.map((h) => h.oneWayMs ?? null)} color="#3b82f6" format={fmtMs} />
    <Sparkline times={history.map((h) => new Date(h.t).getTime())} markers={configMarkers()} label="round trip" values={history.map((h) => h.latencyMs ?? null)} color="#2563eb" format={fmtMs} />
    <Sparkline times={history.map((h) => new Date(h.t).getTime())} markers={configMarkers()} label="jitter" values={history.map((h) => h.jitterMs ?? null)} color="#a78bfa" format={fmtMs} />
    <Sparkline times={history.map((h) => new Date(h.t).getTime())} markers={configMarkers()} label="loss" values={history.map((h) => h.lossPct ?? null)} color="#f87171" format={fmtPct} />
    <Sparkline times={history.map((h) => new Date(h.t).getTime())} markers={configMarkers()} label="throughput" values={history.map((h) => h.throughputBps)} color="#10b981" format={fmtBps} />
    {:else}
      <p class="muted">{link.seen === 'lsdb' ? 'Advertised in the OSPF database. Neither end is this node, so it is not measured from here.' : 'Inferred: this node routes to the target via the source, but cannot see how the source gets there.'}</p>
    {/if}
  </section>

  <section>
    <h4>Fault injection (simulator)</h4>
    <div class="row">
      <button onclick={() => fault('down')}>down</button>
      <button onclick={() => fault('latency', 100)}>+100 ms</button>
      <button onclick={() => fault('cost', 100)} title="changes the OSPF cost in the simulated config">cost 100</button>
      <button onclick={() => fault('loss', 20)}>20% loss</button>
      <button onclick={() => fault('clear')}>clear</button>
    </div>
    {#if simMsg}<div class="muted">{simMsg}</div>{/if}
  </section>

  <section>
    <Changes kind="link" {id} />
  </section>
{:else}
  <section><div class="muted">Link {id} not found.</div></section>
{/if}

<style>
  .row {
    display: flex;
    gap: 6px;
    flex-wrap: wrap;
    margin: 8px 0;
  }
</style>
