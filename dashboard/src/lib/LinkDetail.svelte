<script>
  import { app, api, select, configMarkers } from './state.svelte.js';
  import { stateColor, severityColor, seenLabel, fmtMs, fmtPct, fmtBps, fmtDur, fmtTime, ago } from './util.js';
  import Sparkline from './Sparkline.svelte';
  import RangePicker from './RangePicker.svelte';

  let { id } = $props();
  let history = $state([]);
  let simMsg = $state('');

  let link = $derived(app.topo?.links.find((l) => l.id === id));
  let reverse = $derived(link && app.topo.links.find((l) => l.source === link.target && l.target === link.source && l.protocol === link.protocol));
  let events = $derived(app.events.filter((e) => e.subject === id).slice(0, 20));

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

  // Fault injection is only available when the backend runs with -simulate.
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
      {#if link.bfd}<span>BFD</span><b style="color:{link.bfd === "up" ? "#22c55e" : "#ef4444"}">{link.bfd}</b>{/if}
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
    <Sparkline times={history.map((h) => new Date(h.t).getTime())} markers={configMarkers()} label="one-way delay" values={history.map((h) => h.oneWayMs ?? null)} color="#38bdf8" format={fmtMs} />
    <Sparkline times={history.map((h) => new Date(h.t).getTime())} markers={configMarkers()} label="round trip" values={history.map((h) => h.latencyMs ?? null)} color="#0ea5e9" format={fmtMs} />
    <Sparkline times={history.map((h) => new Date(h.t).getTime())} markers={configMarkers()} label="jitter" values={history.map((h) => h.jitterMs ?? null)} color="#a78bfa" format={fmtMs} />
    <Sparkline times={history.map((h) => new Date(h.t).getTime())} markers={configMarkers()} label="loss" values={history.map((h) => h.lossPct ?? null)} color="#f87171" format={fmtPct} />
    <Sparkline times={history.map((h) => new Date(h.t).getTime())} markers={configMarkers()} label="throughput" values={history.map((h) => h.throughputBps)} color="#22c55e" format={fmtBps} />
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
    <h4>Recent events</h4>
    {#each events as e}
      <div class="ev"><small>{fmtTime(e.time)}</small> <span style="color:{severityColor[e.severity]}">{e.details}</span></div>
    {:else}<div class="muted">no events</div>{/each}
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
  .ev {
    font-size: 12px;
    padding: 3px 0;
    border-bottom: 1px solid #1e293b;
  }
</style>
