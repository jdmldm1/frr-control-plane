<script>
  // Tiny inline line chart. values: array of numbers (null = gap).
  let { values = [], color = '#38bdf8', height = 36, label = '', format = (v) => v } = $props();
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
</script>

<div class="spark">
  <div class="head"><span>{label}</span><span>{last == null ? '–' : format(last)} <small>max {format(peak)}</small></span></div>
  <svg viewBox="0 0 {width} {height}" preserveAspectRatio="none" style="height:{height}px">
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
    color: #94a3b8;
  }
  small {
    color: #64748b;
  }
  svg {
    width: 100%;
    background: #0b1222;
    border-radius: 4px;
  }
</style>
