<script>
  import { onMount } from 'svelte';
  import { app, api } from './state.svelte.js';

  let versions = $state([]);
  let selected = $state(null); // version id
  let mode = $state('diff'); // diff | full
  let lines = $state([]);
  let text = $state('');

  onMount(() => {
    const load = () => api('/api/v1/config/versions').then((v) => (versions = v)).catch(() => {});
    load();
    const t = setInterval(load, 5000);
    return () => clearInterval(t);
  });

  let current = $derived(versions.find((v) => v.id === selected) ?? versions[0]);
  let previous = $derived(current ? versions[versions.indexOf(current) + 1] : null);

  $effect(() => {
    if (!current) return;
    if (mode === 'diff' && previous) {
      api(`/api/v1/config/diff?from=${previous.id}&to=${current.id}`).then((d) => (lines = d.lines)).catch(() => {});
    } else {
      api(`/api/v1/config/versions/${current.id}`).then((v) => (text = v.text)).catch(() => {});
    }
  });

  // Unchanged lines far from any change are folded away in the diff.
  let hunks = $derived.by(() => {
    const keep = lines.map((l, i) => lines.slice(Math.max(0, i - 3), i + 4).some((x) => x.op !== ' '));
    const out = [];
    let skipped = 0;
    lines.forEach((l, i) => {
      if (keep[i]) {
        if (skipped) out.push({ op: '…', text: `${skipped} unchanged lines` });
        skipped = 0;
        out.push(l);
      } else skipped++;
    });
    if (skipped) out.push({ op: '…', text: `${skipped} unchanged lines` });
    return out;
  });
  const when = (t) => new Date(t).toLocaleString([], { hour12: false, month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit', second: '2-digit' });
</script>

<div class="wrap">
  <aside class="versions">
    <h3>Config history · {app.topo?.self}</h3>
    {#each versions as v, i (v.id)}
      <button class="ver" class:sel={current?.id === v.id} onclick={() => (selected = v.id)}>
        <b>v{v.id}</b>{i === 0 ? ' · running' : ''}<br />
        <small>{when(v.time)}</small><br />
        {#if v.added || v.removed}<small><span class="add">+{v.added}</span> <span class="del">−{v.removed}</span></small>{:else}<small class="muted">baseline</small>{/if}
      </button>
    {:else}
      <p class="muted">No config captured yet.</p>
    {/each}
  </aside>
  <section class="body">
    {#if current}
      <div class="tabs">
        <button class:active={mode === 'diff'} disabled={!previous} onclick={() => (mode = 'diff')}>diff vs v{previous?.id ?? '–'}</button>
        <button class:active={mode === 'full' || !previous} onclick={() => (mode = 'full')}>full config</button>
      </div>
      {#if mode === 'diff' && previous}
        <pre>{#each hunks as l}<div class="l {l.op === '+' ? 'add' : l.op === '-' ? 'del' : l.op === '…' ? 'fold' : ''}">{l.op === '…' ? '  ⋯ ' : l.op + ' '}{l.text}</div>{/each}</pre>
      {:else}
        <pre>{text}</pre>
      {/if}
      <p class="muted">
        Every change of <code>show running-config</code> is kept (100 versions) and marked on the history charts, so you can see what a change did.
      </p>
    {/if}
  </section>
</div>

<style>
  .wrap {
    display: grid;
    grid-template-columns: 220px 1fr;
    height: 100%;
    min-height: 0;
  }
  .versions {
    border-right: 1px solid #1e293b;
    overflow: auto;
    padding: 14px;
  }
  .ver {
    display: block;
    width: 100%;
    text-align: left;
    margin-bottom: 6px;
  }
  .ver.sel {
    border-color: #38bdf8;
    background: #0c4a6e;
  }
  .body {
    overflow: auto;
    padding: 14px 18px;
  }
  pre {
    background: #0b1222;
    border: 1px solid #1e293b;
    border-radius: 6px;
    padding: 10px;
    font-size: 12px;
    line-height: 1.45;
    overflow: auto;
  }
  .l {
    white-space: pre;
  }
  .add {
    color: #4ade80;
  }
  .l.add {
    background: #14532d66;
  }
  .del {
    color: #f87171;
  }
  .l.del {
    background: #7f1d1d66;
  }
  .fold {
    color: #64748b;
  }
  .tabs button:disabled {
    opacity: 0.4;
  }
</style>
