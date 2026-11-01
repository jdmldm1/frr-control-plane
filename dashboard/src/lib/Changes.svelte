<script>
  import { app, api } from './state.svelte.js';
  import { severityColor, fmtTime } from './util.js';

  let { kind, id } = $props();
  const windows = ['5m', '15m', '1h', '6h'];
  let range = $state('15m');
  let changes = $state(null);

  $effect(() => {
    app.events[0]?.id;
    const want = `${kind}/${id}`;
    api(`/api/v1/changes?kind=${kind}&id=${encodeURIComponent(id)}&range=${range}`)
      .then((c) => want === `${kind}/${id}` && (changes = c))
      .catch(() => (changes = null));
  });

  const count = (lines, op) => lines.filter((l) => l.op === op).length;
  let events = $derived((changes?.events ?? []).filter((e) => e.type !== 'config-change'));
</script>

<h4>What changed</h4>
<div class="windows">
  {#each windows as w}
    <button class:active={range === w} onclick={() => (range = w)}>{w}</button>
  {/each}
</div>
{#if changes}
  {#each changes.configs as c (c.version)}
    <details>
      <summary>
        <small>{fmtTime(c.time)}</small> config v{c.version}
        <span class="add">+{count(c.lines, '+')}</span> <span class="del">−{count(c.lines, '-')}</span>
      </summary>
      {#each c.lines as l}<div class="line {l.op === '+' ? 'add' : 'del'}">{l.op} {l.text}</div>{/each}
    </details>
  {/each}
  {#each events as e (e.id)}
    <div class="ev"><small>{fmtTime(e.time)}</small> <span style="color:{severityColor[e.severity]}">{e.type}</span> {e.details}</div>
  {/each}
  {#if !changes.configs.length && !events.length}<div class="muted">nothing changed in the last {range}</div>{/if}
{/if}

<style>
  .windows {
    display: flex;
    gap: 3px;
    margin-bottom: 6px;
  }
  .windows button {
    padding: 0 7px;
    font-size: 11px;
  }
  .windows button.active {
    background: #0c4a6e;
    border-color: #38bdf8;
  }
  .ev,
  summary {
    font-size: 12px;
    padding: 3px 0;
    border-bottom: 1px solid #1e293b;
  }
  summary {
    cursor: pointer;
  }
  .line {
    font-family: ui-monospace, monospace;
    font-size: 11px;
    white-space: pre-wrap;
    padding: 0 6px;
  }
  .add {
    color: #4ade80;
  }
  .del {
    color: #f87171;
  }
  .line.add {
    background: #14532d66;
  }
  .line.del {
    background: #7f1d1d66;
  }
</style>
