import { el } from "./common.js";
import { CLOSE, drawMap, L, pin } from "./map.js";
import { attempt, call, pesos, propose, ready } from "./ui/sale.js";

const find = (selector) => document.querySelector(selector);
const catalog = find("#catalog");
const form = find("#order-form");
const summary = find("#summary");
const mapBox = find("#customer-map");
const consent = find("#consent");
const street = find("#street");
const destination = find("#destination");
const zone = find("#zone");
const centerButton = find("#pick-center");
const retry = find("#retry");
const mapOff = "El mapa todavía no está configurado. Pídelo en el negocio.";
let store;
let products;
let orderID = crypto.randomUUID();
let map;
let home;
let selected;
let outside = false;
const quantities = new Map();

const chosen = () => products.filter(({ id }) => quantities.has(id));
const subtotal = () =>
  chosen().reduce((sum, { id, unit_cents }) => sum + quantities.get(id) * unit_cents, 0);

function show(section) {
  for (const step of [catalog, form, summary]) step.hidden = step !== section;
  section.querySelector("h1").focus();
  if (section === form) map?.invalidateSize();
}

function productRow(product) {
  const { id, name, unit_cents } = product;
  const count = el("strong", { textContent: "0" });
  const minus = el("button", {
    type: "button",
    textContent: "−",
    "aria-label": `Quitar ${name}`,
    disabled: true,
  });
  const plus = el("button", { type: "button", textContent: "+", "aria-label": `Agregar ${name}` });
  const change = (delta) => {
    const quantity = (quantities.get(id) ?? 0) + delta;
    if (delta > 0 && !quantities.has(id) && quantities.size === 40) {
      const problem = find("#problem");
      problem.textContent = "Puedes elegir hasta 40 productos distintos.";
      problem.hidden = false;
      return;
    }
    find("#problem").hidden = true;
    if (quantity) quantities.set(id, quantity);
    else quantities.delete(id);
    count.textContent = String(quantity);
    minus.disabled = quantity === 0;
    plus.disabled = quantity === 999;
    find("#subtotal").textContent = pesos(subtotal());
    find("#to-address").disabled = quantities.size === 0;
  };
  minus.onclick = () => change(-1);
  plus.onclick = () => change(1);
  return el(
    "li",
    { className: "card order" },
    el("p", { textContent: `${name} · ${pesos(unit_cents)}` }),
    el("div", { className: "move" }, minus, count, plus),
  );
}

function updateAddress() {
  find("#to-summary").disabled = !consent.checked || !selected || outside || !street.value.trim();
}

function selectHome(point) {
  selected = point.wrap();
  if (home) home.setLatLng(selected);
  else
    home = L.marker(selected, {
      icon: pin("home"),
      title: "Tu domicilio",
      interactive: false,
    }).addTo(map);
  outside = map.distance([store.lat, store.lng], selected) > store.radius_m;
  zone.hidden = !outside;
  zone.textContent = outside
    ? `Fuera de la zona de entrega: entregamos hasta ${store.radius_m / 1000} km.`
    : "";
  updateAddress();
}

async function showMap() {
  destination.hidden = !consent.checked;
  updateAddress();
  if (!consent.checked) {
    map?.remove();
    map = home = selected = null;
    zone.hidden = true;
    centerButton.disabled = true;
    return;
  }
  const center = [store.lat, store.lng];
  map = await drawMap(
    mapBox,
    async () => (await call("GET", "/pedir/mapa")).ticket,
    { center, zoom: CLOSE },
    mapOff,
  );
  if (!map) return;
  L.marker(center, { icon: pin("store"), title: "Negocio", interactive: false }).addTo(map);
  map.on("click", ({ latlng }) => selectHome(latlng));
  centerButton.disabled = false;
}

async function load() {
  const loading = find("#loading");
  try {
    const data = await call("GET", "/pedir/tienda");
    store = data.store;
    products = data.products ?? [];
    if (!store || products.length === 0 || !data.map_configured) {
      loading.textContent =
        store && !data.map_configured ? mapOff : "Todavía no hay productos para pedir.";
      return;
    }
    quantities.clear();
    find("#products").replaceChildren(...products.map(productRow));
    find("#subtotal").textContent = pesos(0);
    find("#to-address").disabled = true;
    loading.hidden = retry.hidden = true;
    show(catalog);
    ready();
  } catch (error) {
    loading.hidden = true;
    throw error;
  } finally {
    if (catalog.hidden) retry.hidden = false;
  }
}

find("#to-address").onclick = () => show(form);
find("#back-catalog").onclick = () => show(catalog);
find("#back-address").onclick = () => show(form);
consent.onchange = () => attempt(showMap);
street.oninput = updateAddress;
centerButton.onclick = () => selectHome(map.getCenter());
form.onsubmit = (event) => {
  event.preventDefault();
  if (find("#to-summary").disabled) return;
  find("#summary-lines").replaceChildren(
    ...chosen().map(({ id, name, unit_cents }) => {
      const quantity = quantities.get(id);
      return el("li", { textContent: `${quantity} × ${name} · ${pesos(quantity * unit_cents)}` });
    }),
  );
  find("#fee").textContent = pesos(store.delivery_cents);
  find("#total").textContent = pesos(subtotal() + store.delivery_cents);
  find("#summary-address").textContent = [street.value, find("#reference").value]
    .filter(Boolean)
    .join(" · ");
  show(summary);
};
find("#propose").onclick = () =>
  attempt(async () => {
    await propose("/pedir/pedido", {
      id: orderID,
      accepted_privacy: consent.checked,
      lat: selected.lat,
      lng: selected.lng,
      address: street.value,
      reference: find("#reference").value,
      recipient: find("#recipient").value,
      lines: chosen().map(({ id }) => ({ product_id: id, quantity: quantities.get(id) })),
    });
  });
// Editing a submitted draft must create a new order. Retrying the same draft keeps its ID.
for (const button of [find("#back-address"), find("#back-catalog")]) {
  button.addEventListener("click", () => {
    orderID = crypto.randomUUID();
  });
}
retry.onclick = () => attempt(load);
attempt(load);
