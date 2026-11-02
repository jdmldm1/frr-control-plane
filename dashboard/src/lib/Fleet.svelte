<script>
  import { api } from './state.svelte.js';
  import { stateColor } from './util.js';

  let peers = $state([]);

  $effect(() => {
    const load = () => api('/api/v1/fleet').then((p) => (peers = p)).catch(() => {});
    load();
    const timer = setInterval(load, 5000);
    return () => clearInterval(timer);
  });

  const order = ['healthy', 'degraded', 'down', 'unknown'];
  const linkOrder = ['up', 'degraded', 'down'];
</script>

<div class="wrap">
  {#each peers as peer (peer.url)}
    <a class="card" class:failed={!peer.ok} href={peer.url} target="_blank" rel="noreferrer">
      <h3>{peer.name || peer.url}</h3>
      {#if peer.ok}
        <div class="row">
          {#each order as s}{#if peer.nodes?.[s]}<span class="pill" style="background:{stateColor[s]}">{peer.nodes[s]} {s}</span>{/if}{/each}
          <small class="muted">routers</small>
        </div>
        <div class="row">
          {#each linkOrder as s}{#if peer.links?.[s]}<span class="pill" style="background:{stateColor[s]}">{peer.links[s]} {s}</span>{/if}{/each}
          <small class="muted">links</small>
        </div>
        {#if peer.openIncidents}<div class="incident">{peer.openIncidents} open incident{peer.openIncidents > 1 ? 's' : ''}</div>{/if}
        <small class="muted">{peer.url}{peer.frrVersion ? ` · FRR ${peer.frrVersion}` : ''}</small>
      {:else}
        <p class="bad">{peer.error || 'checking…'}</p>
        <small class="muted">{peer.url}</small>
      {/if}
    </a>
  {:else}
    <p class="muted">
      No other nodes configured. Start this agent with <code>PEERS=http://node-a:8080,http://node-b:8080</code> (and <code>PEER_TOKEN</code> if they require one) to see them all here.
      Each card links to that node's own dashboard.
    </p>
  {/each}
</div>

<style>
  .wrap {
    padding: 16px 20px;
    height: 100%;
    overflow: auto;
    box-sizing: border-box;
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(260px, 1fr));
    gap: 14px;
    align-content: start;
  }
  .card {
    display: block;
    padding: 14px;
    color: inherit;
    text-decoration: none;
    background: var(--bg-card);
    border: 1px solid var(--border);
    border-radius: 12px;
  }
  .card:hover {
    border-color: var(--border-strong);
  }
  .failed {
    border-color: rgba(239, 68, 68, 0.5);
  }
  .row {
    display: flex;
    gap: 6px;
    align-items: center;
    margin: 6px 0;
    flex-wrap: wrap;
  }
  .pill {
    color: #030712;
    border-radius: 10px;
    padding: 1px 8px;
    font-size: 11px;
    font-weight: 600;
  }
  .incident {
    color: #fca5a5;
    margin: 6px 0;
  }
  .bad {
    color: #f87171;
  }
</style>
