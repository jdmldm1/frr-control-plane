<script>
  let { values = [], times = [], markers = [], color = '#3b82f6', height = 36, label = '', format = (v) => v } = $props();
  const width = 260;

  let finite = $derived(values.filter((v) => v != null));
  let peak = $derived(Math.max(...finite, 0));
  let max = $derived(peak || 1);
  let points = $derived(
    values
      .map((v, i) => (v == null ? null : `${(i / Math.max(values.length - 1, 1)) * width},${height - (v / max) * (height - 4) - 2}`))
      .filter(Boolean)
      .join(' '),
  );
  let last = $derived(finite.length ? finite[finite.length - 1] : null);
  let marks = $derived.by(() => {
    if (times.length < 2) return [];
    const t0 = times[0],
      t1 = times[times.length - 1];
    return markers.filter((m) => m.t >= t0 && m.t <= t1).map((m) => ({ ...m, x: ((m.t - t0) / (t1 - t0)) * width }));
  });
</script>

<div class="spark">
  <div class="head"><span>{label}</span><span>{last == null ? '–' : format(last)} <small>max {format(peak)}</small></span></div>
  <svg viewBox="0 0 {width} {height}" preserveAspectRatio="none" style="height:{height}px">
    {#each marks as m}
      <line x1={m.x} x2={m.x} y1="0" y2={height} stroke="#f59e0b" stroke-width="1.5" stroke-dasharray="3 2" vector-effect="non-scaling-stroke"><title>{m.label}</title></line>
    {/each}
    <polyline {points} fill="none" stroke={color} stroke-width="1.5" vector-effect="non-scaling-stroke" />
  </svg>
</div>

<style>
  .spark {
    margin: 6px 0;
  }
  .head {
    display: flex;
    justify-content: space-between;
    font-size: 11px;
    color: #9ca3af;
  }
  small {
    color: #6b7280;
  }
  svg {
    width: 100%;
    background: #0b101a;
    border-radius: 4px;
  }
</style>
