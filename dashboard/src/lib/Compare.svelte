<script>
  import { onMount } from 'svelte';
  import { app, api, select } from './state.svelte.js';
  import { stateColor, severityColor, fmtMs, fmtPct, fmtBps, fmtTime } from './util.js';

  const HOUR = 3600 * 1000;
  let frames = $state([]);
  let incidents = $state([]);
  let a = $state(null);
  let b = $state(null);
  let before = $state(null);
  let after = $state(null);
  let events = $state([]);
  let configDiff = $state([]);
  let changedOnly = $state(true);

  const nearest = (t) => frames.reduce((best, f, i) => (Math.abs(f - t) < Math.abs(frames[best] - t) ? i : best), 0);

  onMount(async () => {
    const now = Date.now();
    frames = await api(`/api/v1/replay/frames?from=${now - 6 * HOUR}&to=${now}`);
    incidents = await api('/api/v1/incidents?limit=30');
    const last = frames[frames.length - 1];
    const start = app.compare ?? { a: frames.find((f) => f >= last - 10 * 60 * 1000) ?? frames[0], b: last };
    a = frames[nearest(start.a)];
    b = frames[nearest(start.b)];
    app.compare = null;
  });

  $effect(() => {
    const [from, to] = [a, b];
    if (from == null || to == null) return;
    const timer = setTimeout(() => load(from, to), 150);
    return () => clearTimeout(timer);
  });

  async function load(from, to) {
    const [topoA, topoB, recent, versions] = await Promise.all([
      api(`/api/v1/replay/at?t=${from}`),
      api(`/api/v1/replay/at?t=${to}`),
      api(`/api/v1/events?limit=300&until=${to}`),
      api('/api/v1/config/versions'),
    ]);
    const versionAt = (t) => versions.find((v) => new Date(v.time) <= t) ?? versions[versions.length - 1];
    const [vA, vB] = [versionAt(from), versionAt(to)];
    configDiff = vA && vB && vA.id !== vB.id ? (await api(`/api/v1/config/diff?from=${vA.id}&to=${vB.id}`)).lines.filter((l) => l.op !== ' ') : [];
    before = topoA;
    after = topoB;
    events = recent.filter((e) => new Date(e.time) > from).reverse();
  }

  const moved = (x, y, floor = 1) => (x == null) !== (y == null) || (x != null && Math.abs(x - y) > Math.max(floor, 0.25 * Math.max(x, y)));
  const linkChanged = (x, y) =>
    !x || !y || x.state !== y.state || moved(x.latencyMs, y.latencyMs) || Math.abs((x.lossPct ?? 0) - (y.lossPct ?? 0)) >= 1 || moved(x.throughputBps, y.throughputBps, 1e5);
  const via = (n) => (n?.route?.vias ?? n?.route?.nextHops ?? []).join(' + ');
  const nodeChanged = (x, y) => !x || !y || x.status !== y.status || via(x) !== via(y) || moved(x.probeLatencyMs, y.probeLatencyMs);

  function rows(listA, listB, changed) {
    const mapA = Object.fromEntries((listA ?? []).map((o) => [o.id, o]));
    const mapB = Object.fromEntries((listB ?? []).map((o) => [o.id, o]));
    return [...new Set([...Object.keys(mapA), ...Object.keys(mapB)])]
      .sort()
      .map((id) => ({ id, a: mapA[id], b: mapB[id], changed: changed(mapA[id], mapB[id]) }));
  }

  let allLinks = $derived(rows(before?.links, after?.links, linkChanged));
  let allNodes = $derived(rows(before?.nodes, after?.nodes, nodeChanged));
  const visible = (list) => (changedOnly ? list.filter((r) => r.changed) : list);
  let linkRows = $derived(visible(allLinks));
  let nodeRows = $derived(visible(allNodes));
  const differing = (list) => list.filter((r) => r.changed).length;

  function jump(event) {
    const inc = incidents.find((i) => i.id === +event.target.value);
    if (!inc) return;
    a = frames[nearest(new Date(inc.start).getTime() - 5000)];
    b = frames[nearest(new Date(inc.end ?? inc.lastActivity).getTime() + 30000)];
  }
</script>

{#snippet pair(x, y, show)}
  <td class:differs={show(x) !== show(y)}>{show(x)}</td>
  <td class:differs={show(x) !== show(y)}>{show(y)}</td>
{/snippet}

<div class="wrap">
  {#if frames.length < 2}
    <p class="muted">Need at least two stored frames. Replay frames are recorded every poll.</p>
  {:else}
    <div class="controls">
      <label class="range">before <b>{a ? fmtTime(a) : ''}</b>
        <input type="range" min="0" max={frames.length - 1} value={nearest(a)} oninput={(e) => (a = frames[+e.target.value])} />
      </label>
      <label class="range">after <b>{b ? fmtTime(b) : ''}</b>
        <input type="range" min="0" max={frames.length - 1} value={nearest(b)} oninput={(e) => (b = frames[+e.target.value])} />
      </label>
      <select onchange={jump}>
        <option value="">around an incident…</option>
        {#each incidents as i}<option value={i.id}>{fmtTime(i.start)} {i.title}</option>{/each}
      </select>
      <label class="muted"><input type="checkbox" bind:checked={changedOnly} /> changed only</label>
    </div>

    {#if before && after}
      <p class="muted">{differing(allLinks)} of {allLinks.length} links and {differing(allNodes)} of {allNodes.length} routers differ, {events.length} events and {configDiff.length} config lines in between.</p>

      <h4>Routers</h4>
      <table>
        <thead><tr><th>router</th><th colspan="2">status</th><th colspan="2">reached via</th><th colspan="2">rtt</th></tr>
          <tr class="sub"><th></th><th>before</th><th>after</th><th>before</th><th>after</th><th>before</th><th>after</th></tr></thead>
        <tbody>
          {#each nodeRows as r (r.id)}
            <tr class="click" onclick={() => select('node', r.id)}>
              <td>{r.id}</td>
              {@render pair(r.a, r.b, (n) => n?.status ?? 'absent')}
              {@render pair(r.a, r.b, (n) => (n?.self ? 'this node' : via(n) || '–'))}
              {@render pair(r.a, r.b, (n) => fmtMs(n?.probeLatencyMs))}
            </tr>
          {:else}<tr><td colspan="7" class="muted">no router differs</td></tr>{/each}
        </tbody>
      </table>

      <h4>Links</h4>
      <table>
        <thead><tr><th>link</th><th colspan="2">state</th><th colspan="2">rtt</th><th colspan="2">loss</th><th colspan="2">throughput</th></tr>
          <tr class="sub"><th></th>{#each [1, 2, 3, 4] as _}<th>before</th><th>after</th>{/each}</tr></thead>
        <tbody>
          {#each linkRows as r (r.id)}
            <tr class="click" onclick={() => select('link', r.id)}>
              <td>{r.id}</td>
              {@render pair(r.a, r.b, (l) => l?.state ?? 'absent')}
              {@render pair(r.a, r.b, (l) => fmtMs(l?.latencyMs))}
              {@render pair(r.a, r.b, (l) => fmtPct(l?.lossPct))}
              {@render pair(r.a, r.b, (l) => fmtBps(l?.throughputBps))}
            </tr>
          {:else}<tr><td colspan="9" class="muted">no link differs</td></tr>{/each}
        </tbody>
      </table>

      {#if configDiff.length}
        <h4>Config changed between the two moments</h4>
        <pre>{#each configDiff as l}<div class={l.op === '+' ? 'add' : 'del'}>{l.op} {l.text}</div>{/each}</pre>
      {/if}

      <h4>Events in between</h4>
      {#each events as e (e.id)}
        <div class="ev"><small>{fmtTime(e.time)}</small> <span style="color:{severityColor[e.severity]}">{e.type}</span> <b>{e.subject}</b> {e.details}</div>
      {:else}<div class="muted">none</div>{/each}
    {/if}
  {/if}
</div>

<style>
  .wrap {
    padding: 16px 20px;
    height: 100%;
    overflow: auto;
    box-sizing: border-box;
  }
  .controls {
    display: flex;
    gap: 24px;
    align-items: center;
    flex-wrap: wrap;
  }
  .controls label.range {
    display: flex;
    flex-direction: column;
    gap: 2px;
    font-size: 12px;
  }
  .sub th {
    font-weight: 400;
    font-size: 11px;
  }
  .differs {
    background: #422006;
    color: #fde68a;
  }
  pre {
    background: #0b1222;
    border: 1px solid #1e293b;
    border-radius: 6px;
    padding: 8px;
    font-size: 12px;
  }
  .add {
    color: #4ade80;
  }
  .del {
    color: #f87171;
  }
  .ev {
    font-size: 12px;
    padding: 3px 0;
    border-bottom: 1px solid #1e293b;
  }
</style>
