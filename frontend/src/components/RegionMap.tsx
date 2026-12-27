import { useEffect, useRef } from "react";
import L from "leaflet";
import type { app, domain } from "../lib/api";

type Props = {
  regions: domain.Region[];
  active: number;
  plans: app.RegionPlan[];
  attribution: string;
  /** Muda quando o mapa deve enquadrar a região ativa. */
  focus: number;
  onPick: (lat: number, lng: number) => void;
  onMove: (index: number, lat: number, lng: number) => void;
  onSelect: (index: number) => void;
  onTiles: (ok: boolean) => void;
};

const BRAZIL: L.LatLngExpression = [-14.5, -53];

const pin = (active: boolean) =>
  L.divIcon({
    className: "",
    iconSize: [30, 38],
    iconAnchor: [15, 37],
    html: `<svg class="pin ${active ? "active" : ""}" viewBox="0 0 30 38"><path d="M15 37C15 37 28 23 28 14A13 13 0 1 0 2 14C2 23 15 37 15 37Z" fill="#f2b544" stroke="#261a00" stroke-width="1.5"/><circle cx="15" cy="14" r="5" fill="#261a00"/></svg>`,
  });

export function RegionMap(props: Props) {
  const box = useRef<HTMLDivElement>(null);
  const map = useRef<L.Map>(null);
  const shapes = useRef<L.LayerGroup>(null);
  const cb = useRef(props);
  cb.current = props;

  useEffect(() => {
    const m = L.map(box.current!, { center: BRAZIL, zoom: 4, zoomControl: false, preferCanvas: true, minZoom: 3, maxZoom: 18, worldCopyJump: true });
    m.attributionControl.setPrefix(false);
    L.control.zoom({ position: "topright", zoomInTitle: "Aproximar", zoomOutTitle: "Afastar" }).addTo(m);
    L.control.scale({ imperial: false, position: "bottomright" }).addTo(m);
    const tiles = L.tileLayer("/tiles/{z}/{x}/{y}.png", { maxZoom: 18, attribution: `<a href="https://www.openstreetmap.org/copyright">${cb.current.attribution.replace(/[<>&"]/g, "")}</a>` });
    tiles.on("tileload", () => cb.current.onTiles(true));
    tiles.on("tileerror", () => cb.current.onTiles(false));
    tiles.addTo(m);
    m.on("click", (e) => {
      const p = e.latlng.wrap();
      cb.current.onPick(p.lat, p.lng);
    });
    shapes.current = L.layerGroup().addTo(m);
    map.current = m;
    const o = new ResizeObserver(() => m.invalidateSize());
    o.observe(box.current!);
    return () => {
      o.disconnect();
      // Retirar as formas antes evita que o Leaflet redesenhe um mapa já removido.
      shapes.current?.clearLayers();
      m.remove();
      map.current = null;
    };
  }, []);

  const { regions, active, plans, focus } = props;
  useEffect(() => {
    const layer = shapes.current;
    if (!layer) return;
    layer.clearLayers();
    regions.forEach((r, i) => {
      const on = i === active;
      const circle = L.circle([r.lat, r.lng], {
        radius: r.radiusKm * 1000,
        color: "#f2b544",
        weight: on ? 2.5 : 1.5,
        fillColor: "#f2b544",
        fillOpacity: on ? 0.16 : 0.08,
        interactive: false,
      }).addTo(layer);
      // Cada ponto é uma busca que será feita de verdade.
      for (const c of plans[i]?.cells ?? []) {
        L.circleMarker([c.lat, c.lng], { radius: 2.5, stroke: false, fillColor: "#f2b544", fillOpacity: on ? 0.9 : 0.5, interactive: false }).addTo(layer);
      }
      L.marker([r.lat, r.lng], { draggable: true, icon: pin(on), title: `${r.name}: arraste para mover`, alt: r.name, zIndexOffset: on ? 1000 : 0 })
        .on("click", () => cb.current.onSelect(i))
        .on("drag", (e) => circle.setLatLng((e.target as L.Marker).getLatLng()))
        .on("dragend", (e) => {
          const p = (e.target as L.Marker).getLatLng().wrap();
          cb.current.onMove(i, p.lat, p.lng);
        })
        .addTo(layer);
    });
  }, [regions, active, plans]);

  useEffect(() => {
    const r = cb.current.regions[cb.current.active];
    if (!r || !map.current) return;
    map.current.fitBounds(L.latLng(r.lat, r.lng).toBounds(r.radiusKm * 2000), { padding: [50, 50], animate: !matchMedia("(prefers-reduced-motion: reduce)").matches });
  }, [focus]);

  return <div ref={box} aria-label="Mapa: clique para adicionar uma região" />;
}
