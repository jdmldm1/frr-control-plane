<script>
  import { app, api, seekReplay, stopReplay } from './state.svelte.js';
  import { severityColor } from './util.js';

  let incidents = $state([]);
  $effect(() => {
    if (app.replay) api('/api/v1/incidents?limit=100').then((i) => (incidents = i)).catch(() => {});
  });

  let r = $derived(app.replay);
  let span = $derived(r ? Math.max(r.to - r.from, 1) : 1);
  const fmt = (t) => new Date(t).toLocaleTimeString([], { hour12: false });
  const pct = (t) => ((t - r.from) / span) * 100;
  let marks = $derived(r ? incidents.filter((i) => new Date(i.start) >= r.from && new Date(i.start) <= r.to) : []);
</script>

{#if r}
  <div class="bar">
    <button class="play" onclick={() => (r.playing = !r.playing)} title={r.playing ? 'pause' : 'play'}>{r.playing ? '❚❚' : '▶'}</button>
    <select bind:value={r.speed} title="playback speed">
      {#each [1, 4, 16, 60] as s}<option value={s}>{s}×</option>{/each}
    </select>
    <span class="time">{fmt(r.t)}</span>
    <div class="track">
      {#each marks as m (m.id)}
        <button
          class="mark"
          style="left:{pct(new Date(m.start))}%; background:{severityColor[m.severity]}"
          title="{fmt(new Date(m.start))} {m.title}"
          onclick={() => seekReplay(new Date(m.start).getTime() - 3000)}
        ></button>
      {/each}
      <input type="range" min={r.from} max={r.to} step="1000" value={r.t} oninput={(e) => seekReplay(+e.target.value)} />
    </div>
    <span class="time muted">{fmt(r.to)}</span>
    <button class="live" onclick={stopReplay}>● back to live</button>
  </div>
{/if}

<style>
  .bar {
    position: absolute;
    left: 12px;
    right: 12px;
    top: 10px;
    z-index: 1001;
    display: flex;
    gap: 8px;
    align-items: center;
    background: #1e1b4bee;
    border: 1px solid #6366f1;
    border-radius: 8px;
    padding: 6px 10px;
  }
  .track {
    flex: 1;
    position: relative;
    display: flex;
    align-items: center;
  }
  input {
    width: 100%;
    accent-color: #a5b4fc;
  }
  .mark {
    position: absolute;
    top: -9px;
    width: 4px;
    height: 8px;
    padding: 0;
    border: none;
    border-radius: 2px;
    transform: translateX(-2px);
    cursor: pointer;
  }
  .time {
    font-variant-numeric: tabular-nums;
    font-size: 12px;
  }
  .play {
    width: 34px;
  }
  .live {
    background: #7f1d1d;
    border-color: #ef4444;
  }
</style>
