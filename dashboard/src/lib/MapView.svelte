<script>
  import { onMount } from 'svelte';
  import L from 'leaflet';
  import 'leaflet/dist/leaflet.css';
  import { app, select, pathEdges, linkVisible } from './state.svelte.js';
  import { stateColor, widthFor, fmtMs, fmtPct, fmtBps, PATH_COLOR, SELF_COLOR, INFERRED_COLOR, seenLabel } from './util.js';

  let container;
  let map;
  let tiles;
  let nodeLayer, linkLayer;
  let fitted = false;
  let showTiles = $state(true);

  onMount(() => {
    map = L.map(container, { zoomControl: true, worldCopyJump: true }).setView([39.5, -98.35], 4);
    tiles = L.tileLayer('https://{s}.tile.openstreetmap.org/{z}/{x}/{y}.png', {
      maxZoom: 18,
      attribution: '&copy; OpenStreetMap contributors',
    }).addTo(map);
    linkLayer = L.layerGroup().addTo(map);
    nodeLayer = L.layerGroup().addTo(map);
    // Link offsets are computed in screen space, so redraw after zooming.
    map.on('zoomend', draw);
    draw();
    return () => map.remove();
  });

  $effect(() => {
    if (!map) return;
    if (showTiles) tiles.addTo(map);
    else tiles.remove();
  });

  $effect(() => {
    app.topo;
    app.selected;
    app.path;
    app.showV6;
    draw();
  });

  // Offsets a segment perpendicular to its direction (in pixels) so the two
  // directions of a link pair are drawn side by side.
  function offsetLine(a, b, px) {
    const pa = map.latLngToLayerPoint(a),
      pb = map.latLngToLayerPoint(b);
    const dx = pb.x - pa.x,
      dy = pb.y - pa.y;
    const len = Math.hypot(dx, dy) || 1;
    const ox = (-dy / len) * px,
      oy = (dx / len) * px;
    return [
      map.layerPointToLatLng(L.point(pa.x + ox, pa.y + oy)),
      map.layerPointToLatLng(L.point(pb.x + ox, pb.y + oy)),
      (Math.atan2(dy, dx) * 180) / Math.PI,
    ];
  }

  function draw() {
    if (!map || !app.topo) return;
    const { nodes, links } = app.topo;
    const pos = Object.fromEntries(nodes.filter((n) => n.position).map((n) => [n.id, [n.position.lat, n.position.lng]]));
    const onPath = pathEdges();
    const pathNodes = new Set(app.path?.found ? app.path.path.nodes : []);
    const sel = app.selected;
    linkLayer.clearLayers();
    nodeLayer.clearLayers();

    for (const l of links.filter(linkVisible)) {
      const a = pos[l.source],
        b = pos[l.target];
      if (!a || !b) continue;
      const highlighted = onPath.has(l.id);
      const [p1, p2, angle] = offsetLine(a, b, 5);
      const standby = l.note?.startsWith('standby');
      const color = (l.seen === 'route' || standby) && l.state !== 'down' ? INFERRED_COLOR : stateColor[l.state];
      const weight = widthFor(l.throughputBps);
      const dim = onPath.size && !highlighted;
      if (highlighted) {
        L.polyline([p1, p2], { color: PATH_COLOR, weight: weight + 8, opacity: 0.6, interactive: false }).addTo(linkLayer);
      }
      const line = L.polyline([p1, p2], {
        color,
        weight,
        opacity: dim ? 0.25 : l.seen === 'lsdb' ? 0.6 : 0.9,
        dashArray: l.state === 'down' || standby ? '6 6' : l.seen === 'route' ? '2 6' : null,
      }).addTo(linkLayer);
      if (sel?.id === l.id) line.setStyle({ weight: weight + 3 });
      line.bindTooltip(
        `<b>${l.source} → ${l.target}</b><br>${l.protocol} · ${l.state} · ${seenLabel[l.seen]}${l.reason ? ` (${l.reason})` : ''}<br>` +
          `rtt ${fmtMs(l.latencyMs)} · one-way ${fmtMs(l.oneWayMs)} · loss ${fmtPct(l.lossPct)}<br>cost ${l.cost} · ${fmtBps(l.throughputBps)}`,
        { sticky: true },
      );
      line.on('click', () => select('link', l.id));

      // Arrowhead at 65% along the line.
      const mid = L.latLng(p1.lat + (p2.lat - p1.lat) * 0.65, p1.lng + (p2.lng - p1.lng) * 0.65);
      L.marker(mid, {
        interactive: false,
        icon: L.divIcon({
          className: 'arrow-icon',
          iconSize: [14, 14],
          html: `<div style="transform: rotate(${angle}deg); color:${color}; opacity:${dim ? 0.25 : 1}">&#9654;</div>`,
        }),
      }).addTo(linkLayer);
    }

    for (const n of nodes) {
      if (!pos[n.id]) continue;
      const m = L.circleMarker(pos[n.id], {
        radius: n.self ? 15 : 11,
        color: pathNodes.has(n.id) ? PATH_COLOR : sel?.id === n.id || n.self ? SELF_COLOR : '#0f172a',
        weight: pathNodes.has(n.id) || sel?.id === n.id || n.self ? 4 : 2,
        fillColor: stateColor[n.status] ?? '#6b7280',
        fillOpacity: 1,
      }).addTo(nodeLayer);
      m.bindTooltip(
        n.self
          ? `<b>${n.id}</b> (this node) · ${n.status} (${n.health})<br>${n.daemons.join(', ')}<br>` +
              `neighbors ${n.neighborsUp}/${n.neighborCount} · routes ${n.routeCount}<br>link probes ${fmtMs(n.probeLatencyMs)} · loss ${fmtPct(n.probeLossPct)}`
          : `<b>${n.id}</b> · ${n.status} · ${n.routerId}<br>known via ${n.sources.join(', ')}<br>` +
              `route ${n.route ? `${n.route.protocol} via ${(n.route.vias ?? []).join(" + ") || "direct"}` : "none"}<br>` +
              `probe ${fmtMs(n.probeLatencyMs)} · loss ${fmtPct(n.probeLossPct)}`,
        { direction: 'top', offset: [0, -10] },
      );
      L.marker(pos[n.id], {
        interactive: false,
        icon: L.divIcon({ className: 'node-label', html: `<span>${n.id}</span>`, iconSize: [120, 18], iconAnchor: [60, -14] }),
      }).addTo(nodeLayer);
      m.on('click', () => select('node', n.id));
    }

    if (!fitted && Object.keys(pos).length) {
      fitted = true;
      map.fitBounds(L.latLngBounds(Object.values(pos)).pad(0.25));
    }
  }
</script>

<div class="wrap">
  <div class="map" bind:this={container}></div>
  <label class="toggle"><input type="checkbox" bind:checked={showTiles} /> map tiles</label>
  {#if app.topo && !app.topo.nodes.some((n) => n.position)}
    <div class="empty">No node positions yet. Set them in the positions ConfigMap.</div>
  {/if}
</div>

<style>
  .wrap {
    position: relative;
    width: 100%;
    height: 100%;
  }
  .map {
    width: 100%;
    height: 100%;
    background: #0f172a;
  }
  .toggle {
    position: absolute;
    top: 10px;
    right: 10px;
    z-index: 1000;
    background: #1e293bdd;
    padding: 4px 8px;
    border-radius: 6px;
    font-size: 12px;
  }
  .empty {
    position: absolute;
    inset: 40% 20% auto;
    z-index: 1000;
    text-align: center;
    background: #1e293bee;
    padding: 12px;
    border-radius: 8px;
  }
  :global(.arrow-icon div) {
    font-size: 12px;
    line-height: 14px;
    text-align: center;
    text-shadow: 0 0 2px #000;
  }
  :global(.node-label) {
    text-align: center;
    white-space: nowrap;
  }
  :global(.node-label span) {
    color: #f8fafc;
    background: #0f172acc;
    font-size: 11px;
    font-weight: 600;
    padding: 1px 6px;
    border-radius: 4px;
  }
</style>
