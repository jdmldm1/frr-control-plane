<script>
  import { onMount } from 'svelte';
  import cytoscape from 'cytoscape';
  import { app, select, pathEdges, linkVisible, tracePairs } from './state.svelte.js';
  import { stateColor, widthFor, fmtMs, fmtBps, flowSpeed, PATH_COLOR, SELF_COLOR, INFERRED_COLOR, TRACE_COLOR } from './util.js';

  let container;
  let cy;
  let layoutKey = '';

  const style = [
    {
      selector: 'node',
      style: {
        'background-color': 'data(color)',
        label: 'data(label)',
        color: '#e5e7eb',
        'font-size': 12,
        'text-valign': 'bottom',
        'text-wrap': 'wrap',
        'text-margin-y': 6,
        width: 34,
        height: 34,
        'border-width': 2,
        'border-color': '#030712',
      },
    },
    { selector: 'node[?self]', style: { width: 46, height: 46, 'border-color': SELF_COLOR, 'border-width': 4, 'font-weight': 'bold' } },
    { selector: 'node.selected', style: { 'border-color': '#f3f4f6', 'border-width': 4 } },
    { selector: 'node.onpath', style: { 'border-color': PATH_COLOR, 'border-width': 5 } },
    {
      selector: 'edge',
      style: {
        'curve-style': 'bezier',
        'control-point-step-size': 40,
        width: 'data(width)',
        'line-color': 'data(color)',
        'target-arrow-color': 'data(color)',
        'target-arrow-shape': 'triangle',
        'arrow-scale': 1.1,
        label: 'data(label)',
        'font-size': 9,
        color: '#9ca3af',
        'text-rotation': 'autorotate',
        'text-background-color': '#030712',
        'text-background-opacity': 0.8,
        'text-background-padding': 2,
      },
    },
    { selector: 'edge[seen = "lsdb"]', style: { opacity: 0.65 } },
    { selector: 'edge[seen = "route"]', style: { 'line-style': 'dotted', opacity: 0.8 } },
    { selector: 'edge[?standby]', style: { 'line-style': 'dashed', opacity: 0.6 } },
    { selector: 'edge[state = "down"]', style: { 'line-style': 'dashed' } },
    { selector: 'edge.selected', style: { 'underlay-color': '#f3f4f6', 'underlay-opacity': 0.25, 'underlay-padding': 4 } },
    {
      selector: 'edge.onpath',
      style: { 'underlay-color': PATH_COLOR, 'underlay-opacity': 0.55, 'underlay-padding': 5, 'z-index': 10 },
    },
    {
      selector: 'edge.traced',
      style: { 'underlay-color': TRACE_COLOR, 'underlay-opacity': 0.6, 'underlay-padding': 7, 'z-index': 11 },
    },
    { selector: 'node.traced', style: { 'border-color': TRACE_COLOR, 'border-width': 5 } },
    { selector: '.dimmed', style: { opacity: 0.25 } },
  ];

  let raf;
  function animate(now) {
    raf = requestAnimationFrame(animate);
    if (!cy) return;
    cy.batch(() => {
      cy.edges().forEach((e) => {
        const bps = e.data('bps');
        if (bps > 0 && e.data('state') !== 'down' && !e.data('standby')) {
          e.style({ 'line-style': 'dashed', 'line-dash-pattern': [9, 5], 'line-dash-offset': -((now / 1000) * flowSpeed(bps)) % 1400 });
        } else if (e.style('line-dash-offset') !== '0') {
          e.removeStyle('line-style line-dash-pattern line-dash-offset');
        }
      });
    });
  }

  onMount(() => {
    cy = cytoscape({ container, style, minZoom: 0.3, maxZoom: 3, wheelSensitivity: 0.3 });
    cy.on('tap', 'node', (e) => select('node', e.target.id()));
    cy.on('tap', 'edge', (e) => select('link', e.target.id()));
    cy.on('tap', (e) => e.target === cy && select(null));
    update();
    raf = requestAnimationFrame(animate);
    return () => {
      cancelAnimationFrame(raf);
      cy.destroy();
    };
  });

  $effect(() => {
    app.topo;
    app.selected;
    app.path;
    app.showV6;
    app.trace;
    update();
  });

  function update() {
    if (!cy || !app.topo) return;
    const { nodes, links } = app.topo;
    const onPath = pathEdges();
    const pathNodes = new Set(app.path?.found ? app.path.path.nodes : []);
    const sel = app.selected;
    const want = new Set();

    const neighbors = new Set(links.filter((l) => l.seen === 'local').flatMap((l) => [l.source, l.target]));

    cy.batch(() => {
      for (const n of nodes) {
        want.add(n.id);
        const label = n.self
          ? `${n.id} (this node)\n${n.health}`
          : n.probeLatencyMs != null
            ? `${n.id}\n${fmtMs(n.probeLatencyMs)}`
            : n.id;
        const data = { id: n.id, self: n.self, label, ring: ringOf(n, neighbors), color: stateColor[n.status] ?? '#6b7280' };
        const el = cy.getElementById(n.id);
        if (el.empty()) cy.add({ group: 'nodes', data });
        else el.data(data);
      }
      for (const l of links.filter(linkVisible)) {
        want.add(l.id);
        const data = {
          id: l.id,
          source: l.source,
          target: l.target,
          state: l.state,
          seen: l.seen,
          bps: l.throughputBps,
          standby: !!l.note?.startsWith('standby'),
          color: (l.seen === 'route' || l.note?.startsWith('standby')) && l.state !== 'down' ? INFERRED_COLOR : stateColor[l.state],
          width: widthFor(l.throughputBps),
          label: `${l.protocol} ${l.oneWayMs != null ? fmtMs(l.oneWayMs) : l.latencyMs != null ? fmtMs(l.latencyMs) : ''} ${l.throughputBps ? fmtBps(l.throughputBps) : ''}`.trim(),
        };
        const el = cy.getElementById(l.id);
        if (el.empty()) cy.add({ group: 'edges', data });
        else el.data(data);
      }
      cy.elements().forEach((el) => {
        if (!want.has(el.id())) el.remove();
      });
      cy.elements().removeClass('selected onpath dimmed traced');
      for (const pair of tracePairs()) {
        const [a, b] = pair.split('>');
        cy.getElementById(a).addClass('traced');
        cy.getElementById(b).addClass('traced');
        const e = cy.edges().filter((e) => e.data('source') === a && e.data('target') === b && e.data('state') !== 'down').first();
        e.addClass('traced');
      }
      if (sel) cy.getElementById(sel.id).addClass('selected');
      if (onPath.size) {
        cy.elements().addClass('dimmed');
        for (const id of onPath) cy.getElementById(id).removeClass('dimmed').addClass('onpath');
        for (const id of pathNodes) cy.getElementById(id).removeClass('dimmed').addClass('onpath');
      }
    });

    const key = nodes.map((n) => n.id).join(',');
    if (key !== layoutKey) {
      layoutKey = key;
      spread();
    }
  }

  const ringOf = (n, neighbors) => (n.self ? 0 : neighbors.has(n.id) ? 1 : 2);

  const TAU = 2 * Math.PI;

  function ringPositions() {
    const rings = [[], [], []];
    cy.nodes().forEach((n) => rings[n.data('ring')].push(n));
    const positions = {};
    rings.forEach((members, level) => {
      members.sort((a, b) => a.id().localeCompare(b.id()));
      const radius = level * 240 + Math.max(0, members.length - 4) * 30;
      const step = TAU / (members.length + (members.length < 4 ? 1 : 0));
      const start = Math.PI / 6 + level * 0.5 + (level === 2 ? step / 2 : 0);
      members.forEach((n, i) => {
        const angle = start + i * step;
        positions[n.id()] = { x: radius * Math.cos(angle), y: radius * Math.sin(angle) };
      });
    });
    return positions;
  }

  function spread() {
    const positions = ringPositions();
    cy.layout({ name: 'preset', positions: (n) => positions[n.id()], fit: true, padding: 90 }).run();
    if (cy.zoom() > 1.2) {
      cy.zoom(1.2);
      cy.center();
    }
  }
</script>

<div class="wrap">
  <div class="graph" bind:this={container}></div>
  <button class="spread" onclick={spread} title="re-run the layout to spread the routers out">⟳ spread nodes</button>
</div>

<style>
  .wrap {
    position: relative;
    width: 100%;
    height: 100%;
  }
  .spread {
    position: absolute;
    top: 10px;
    right: 12px;
  }
  .graph {
    width: 100%;
    height: 100%;
    background: radial-gradient(circle at 50% 40%, #1f2937, #030712 70%);
  }
</style>
