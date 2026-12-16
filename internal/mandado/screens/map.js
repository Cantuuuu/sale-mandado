// The map of the owner's panel and of the customer screen. Its tiles come from this module, which asks Mapbox:
// the frame can't load anything from other sites. Leaflet is loaded before, from vendor/leaflet.js.
import { el } from "./common.js";

export const L = window.L;
/** All of Mexico, while the store hasn't marked where it is. */
export const MEXICO = { center: [23.6, -102.5], zoom: 5 };
export const CLOSE = 16;

/** A pin drawn with CSS, so no images are needed: kind is "store" or "home". */
export const pin = (kind) =>
  L.divIcon({ className: `pin ${kind}`, html: "", iconSize: [32, 32], iconAnchor: [16, 30] });

/**
 * Draws a map in box, or shows offText when it can't: getTicket answers empty while the store has no Mapbox key.
 * When tiles fail, the ticket is renewed once; if they still fail, a message with «Reintentar» stays on the map.
 */
export async function drawMap(box, getTicket, view, offText) {
  const ticket = await getTicket();
  if (!ticket) {
    box.classList.add("map-off");
    box.replaceChildren(el("p", { className: "muted", textContent: offText }));
    return null;
  }
  const map = L.map(box, { minZoom: 2, maxZoom: 20 }).setView(view.center, view.zoom);
  map.attributionControl.setPrefix(false).addAttribution("© Mapbox © OpenStreetMap");
  // 512-pixel tiles, one zoom level up: a quarter of the requests.
  const layer = L.tileLayer("mapa/{z}/{x}/{y}?t={t}", {
    t: ticket,
    tileSize: 512,
    zoomOffset: -1,
  }).addTo(map);
  // ok, renewing (one renewal for the many tiles that fail at once) or renewed (failing again means stuck).
  let state = "ok";
  let stuck = null;
  const renew = async () => {
    state = "renewing";
    stuck?.remove();
    stuck = null;
    try {
      const fresh = await getTicket();
      if (!fresh) throw new Error("no ticket");
      layer.options.t = fresh;
      layer.redraw();
      state = "renewed";
    } catch {
      showStuck("El mapa se cerró.");
    }
  };
  const showStuck = (text) => {
    state = "stuck";
    if (stuck) return;
    stuck = el(
      "div",
      { className: "map-closed", role: "alert" },
      el("p", { textContent: text }),
      el("button", { type: "button", textContent: "Reintentar", onclick: renew }),
    );
    // A tap on the message is not a tap on the map: it must not move a pin.
    L.DomEvent.disableClickPropagation(stuck);
    L.DomEvent.disableScrollPropagation(stuck);
    box.append(stuck);
  };
  layer.on("tileerror", () => {
    if (state === "ok") renew();
    else if (state === "renewed") showStuck("No se pudo cargar el mapa.");
  });
  layer.on("load", () => {
    if (state === "renewed") state = "ok";
  });
  // Mapbox came back on its own: the message goes away.
  layer.on("tileload", () => {
    if (state !== "stuck") return;
    stuck?.remove();
    stuck = null;
    state = "ok";
  });
  return map;
}
