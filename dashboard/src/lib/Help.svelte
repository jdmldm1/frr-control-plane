<script>
  import { app } from './state.svelte.js';

  const keys = [
    ['/  or  Ctrl+K', 'search routers, links, routes and pages'],
    ['g g', 'graph'],
    ['g i', 'incidents'],
    ['g r', 'reachability'],
    ['g l', 'links'],
    ['g o', 'protocols'],
    ['g u', 'capacity'],
    ['g f', 'fleet'],
    ['g p', 'route explorer'],
    ['g d', 'compare two moments'],
    ['g c', 'config history'],
    ['g e', 'events'],
    ['?', 'this help'],
    ['Esc', 'close, or clear the selection'],
  ];
</script>

<div class="backdrop" onclick={() => (app.help = false)} role="presentation">
  <div class="box" role="dialog" aria-label="keyboard shortcuts" tabindex="-1" onclick={(e) => e.stopPropagation()} onkeydown={() => {}}>
    <h3>Keyboard shortcuts</h3>
    <table>
      <tbody>
        {#each keys as [key, what]}
          <tr><td><kbd>{key}</kbd></td><td>{what}</td></tr>
        {/each}
      </tbody>
    </table>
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
    padding-top: 14vh;
  }
  .box {
    width: 420px;
    align-self: flex-start;
    background: #030712;
    border: 1px solid #374151;
    border-radius: 10px;
    padding: 16px 20px;
  }
  kbd {
    background: #1f2937;
    border: 1px solid #374151;
    border-radius: 4px;
    padding: 1px 6px;
    font-size: 12px;
  }
  td {
    padding: 5px 8px;
  }
</style>
