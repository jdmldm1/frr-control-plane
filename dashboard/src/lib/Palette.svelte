<script>
  import { onMount } from 'svelte';
  import { app, api, select, views, openRoute } from './state.svelte.js';

  let query = $state('');
  let index = $state(0);
  let prefixes = $state([]);
  let input;

  onMount(() => {
    input.focus();
    api('/api/v1/routes').then((p) => (prefixes = p)).catch(() => {});
  });

  $effect(() => {
    query;
    index = 0;
  });

  const close = () => (app.palette = false);
  const looksLikeAddress = (text) => /^[0-9a-f:.]+(\/\d+)?$/i.test(text) && /[.:]/.test(text);

  let items = $derived.by(() => {
    const q = query.trim().toLowerCase();
    const match = (text) => !q || text.toLowerCase().includes(q);
    const explore = looksLikeAddress(q) ? [{ group: 'Routes', label: `explore route for ${q}`, hint: 'longest match', run: () => openRoute(q) }] : [];
    const routers = (app.topo?.nodes ?? [])
      .filter((n) => match(`${n.id} ${n.routerId} ${n.loopback6 ?? ''}`))
      .map((n) => ({ group: 'Routers', label: n.id, hint: n.routerId, run: () => select('node', n.id) }));
    const links = (app.topo?.links ?? [])
      .filter((l) => match(`${l.source} ${l.target} ${l.protocol}`))
      .map((l) => ({ group: 'Links', label: `${l.source} → ${l.target}`, hint: l.protocol, run: () => select('link', l.id) }));
    const routes = prefixes.filter((p) => match(p.prefix)).map((p) => ({ group: 'Routes', label: p.prefix, hint: p.protocol, run: () => openRoute(p.prefix) }));
    const pages = views.filter(match).map((v) => ({ group: 'Go to', label: v, hint: '', run: () => (app.view = v) }));
    return [...explore, ...routers, ...links, ...routes, ...pages].slice(0, 40);
  });

  function choose(item) {
    close();
    item?.run();
  }

  function onKey(event) {
    if (event.key === 'ArrowDown') index = Math.min(index + 1, items.length - 1);
    else if (event.key === 'ArrowUp') index = Math.max(index - 1, 0);
    else if (event.key === 'Enter') choose(items[index]);
    else return;
    event.preventDefault();
  }
</script>

<div class="backdrop" onclick={close} role="presentation">
  <div class="box" onclick={(e) => e.stopPropagation()} role="dialog" aria-label="search" tabindex="-1" onkeydown={onKey}>
    <input bind:this={input} bind:value={query} placeholder="search routers, links, routes, pages…" />
    <ul>
      {#each items as item, i}
        {#if i === 0 || items[i - 1].group !== item.group}<li class="group">{item.group}</li>{/if}
        <li>
          <button class:active={i === index} onclick={() => choose(item)} onmousemove={() => (index = i)}>
            <span>{item.label}</span><small class="muted">{item.hint}</small>
          </button>
        </li>
      {:else}
        <li class="muted empty">nothing matches</li>
      {/each}
    </ul>
  </div>
</div>

<style>
  .backdrop {
    position: fixed;
    inset: 0;
    z-index: 2000;
    background: #020617aa;
    display: flex;
    justify-content: center;
    padding-top: 12vh;
  }
  .box {
    width: 560px;
    max-height: 60vh;
    display: flex;
    flex-direction: column;
    background: #030712;
    border: 1px solid #374151;
    border-radius: 10px;
    overflow: hidden;
    align-self: flex-start;
  }
  input {
    border: none;
    border-bottom: 1px solid #374151;
    border-radius: 0;
    padding: 12px 14px;
    font-size: 15px;
  }
  ul {
    list-style: none;
    margin: 0;
    padding: 4px 0;
    overflow: auto;
  }
  .group {
    padding: 6px 14px 2px;
    font-size: 11px;
    text-transform: uppercase;
    letter-spacing: 0.06em;
    color: #6b7280;
  }
  li button {
    display: flex;
    justify-content: space-between;
    width: 100%;
    border: none;
    border-radius: 0;
    text-align: left;
    background: none;
    padding: 6px 14px;
  }
  li button.active {
    background: #1e3a8a;
  }
  .empty {
    padding: 12px 14px;
  }
</style>
