<script>
  import { api, select } from './state.svelte.js';

  let hints = $state([]);

  $effect(() => {
    const load = () => api('/api/v1/hints').then((h) => (hints = h)).catch(() => {});
    load();
    const timer = setInterval(load, 10000);
    return () => clearInterval(timer);
  });
</script>

{#if hints.length}
  <section>
    <h3>Hints</h3>
    {#each hints as hint}
      <div class="hint {hint.severity}">
        <button class="subject" onclick={() => select('node', hint.subject)}>{hint.subject}</button>
        {hint.message}
      </div>
    {/each}
  </section>
{/if}

<style>
  .hint {
    padding: 6px 8px;
    margin-bottom: 6px;
    font-size: 12px;
    border-left: 3px solid #3b82f6;
    background: var(--bg-card);
    border-radius: 0 var(--radius) var(--radius) 0;
  }
  .warning {
    border-left-color: #f59e0b;
  }
  .subject {
    background: none;
    border: none;
    padding: 0;
    color: #93c5fd;
    font-weight: 600;
  }
</style>
