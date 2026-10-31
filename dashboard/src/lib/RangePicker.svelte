<script>
  import { app } from './state.svelte.js';
  const ranges = [
    ['10m', '10m'],
    ['1h', '1h'],
    ['6h', '6h'],
    ['24h', '24h'],
    ['168h', '7d'],
  ];
</script>

<div class="ranges" title="history window (persisted in SQLite on the node)">
  {#each ranges as [value, label]}
    <button class:active={app.historyRange === value} onclick={() => (app.historyRange = value)}>{label}</button>
  {/each}
</div>

<style>
  .ranges {
    display: flex;
    gap: 2px;
    margin: 6px 0 2px;
  }
  button {
    padding: 0 7px;
    font-size: 11px;
  }
  button.active {
    background: #0c4a6e;
    border-color: #38bdf8;
  }
</style>
