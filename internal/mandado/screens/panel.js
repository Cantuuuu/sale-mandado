// The owner's panel, in SALE Negocio: write down orders, send them with a delivery person and follow them.

import { announce, badges, destination, el, heading, items, title } from "./common.js";
import { CLOSE, drawMap, L, MEXICO, pin } from "./map.js";
import { panelPass } from "./panel-pass.js";
import { attempt, call, pesos, ready, toCents } from "./ui/sale.js";

const find = (selector) => document.querySelector(selector);
const views = ["orders", "new", "couriers", "store"];
let state = { orders: [], couriers: [], products: [], delivery_cents: 0, test_amount_cents: 0 };
const STALE = "Sin conexión: puede que tus pedidos no estén al día.";
let told = false;
let formReady = false;
// Sending the same order again after a lost answer must not save it twice: the server keeps the first.
let orderId = crypto.randomUUID();

function open(view) {
  closeDetail();
  for (const each of views) {
    find(`#${each}-view`).hidden = each !== view;
    if (each === view) find(`#tab-${each}`).setAttribute("aria-current", "page");
    else find(`#tab-${each}`).removeAttribute("aria-current");
  }
  find("#problem").hidden = true;
}

// ---------- Orders ----------

function courierPicker(order, inDetail = false) {
  const others = state.couriers.filter((courier) => courier.point_id !== order.point_id);
  if (others.length === 0) return null;
  const select = el(
    "select",
    { "aria-label": `Otro repartidor para el pedido ${order.folio}` },
    ...others.map((courier) =>
      el("option", { value: courier.point_id, textContent: courier.name }),
    ),
  );
  const move = el("button", {
    type: "button",
    textContent: inDetail ? "Mandar con repartidor" : "Mandar con otro",
    onclick: () =>
      attempt(async () => {
        await call("PUT", `panel/pedidos/${order.id}/repartidor`, { point_id: select.value });
        await load();
        if (inDetail) open("orders");
        announce(
          `Pedido ${order.folio}: ahora va con ${select.selectedOptions[0].textContent}`,
          order.id,
        );
      }),
  });
  return el("div", { className: "move" }, select, move);
}

function cancelButton(order) {
  const cancel = el("button", { type: "button", textContent: "Cancelar pedido" });
  const calm = () => {
    delete cancel.dataset.sure;
    cancel.textContent = "Cancelar pedido";
    cancel.classList.remove("danger");
  };
  // The frame allows no dialogs: the first tap asks, a second one within a few seconds cancels.
  cancel.addEventListener("click", () => {
    if (cancel.dataset.sure !== "1") {
      cancel.dataset.sure = "1";
      cancel.textContent = "Toca otra vez para cancelar";
      cancel.classList.add("danger");
      setTimeout(calm, 5000);
      return;
    }
    attempt(async () => {
      await call("POST", `panel/pedidos/${order.id}/cancelar`);
      await load();
      announce(`Pedido ${order.folio}: cancelado`, order.id);
    });
  });
  return cancel;
}

function ownerActions(order) {
  const movable = !order.uber_at && order.status !== "cancelled" && order.status !== "delivered";
  const cancellable =
    order.status !== "cancelled" && !(order.status === "delivered" && order.payment !== "none");
  if (!movable && !cancellable) return [];
  const hint =
    order.payment === "paid"
      ? "Ya está pagado: si lo cancelas, devuélvele el dinero."
      : "Si lo cancelas, tu repartidor ya no lo ve por entregar.";
  return [
    el(
      "details",
      { className: "manage" },
      el("summary", { textContent: movable ? "Cambiar repartidor o cancelar" : "Cancelar" }),
      movable ? courierPicker(order) : null,
      cancellable ? el("p", { className: "muted note", textContent: hint }) : null,
      cancellable ? el("div", { className: "buttons" }, cancelButton(order)) : null,
    ),
  ];
}

function card(order) {
  const node = el(
    "li",
    { className: "card order" },
    el(
      "div",
      { className: "order-top" },
      heading(title(order)),
      el("span", { className: "total", textContent: pesos(order.total_cents) }),
    ),
    el("p", {
      className: "muted",
      textContent: order.uber_at
        ? "Uber"
        : order.courier
          ? `Con ${order.courier}`
          : "Sin repartidor",
    }),
    badges(order),
    ...destination(order),
    el("p", { className: "items", textContent: items(order) }),
    el("button", {
      type: "button",
      textContent: "Ver detalle",
      onclick: () => attempt(() => showDetail(order.id)),
    }),
    ...ownerActions(order),
  );
  node.dataset.order = order.id;
  node.addEventListener("click", (event) => {
    if (!event.target.closest("button,details")) attempt(() => showDetail(order.id));
  });
  return node;
}

const detail = find("#detail");
let detailMap;
function closeDetail() {
  detailMap?.remove();
  detailMap = null;
  detail.hidden = true;
  detail.replaceChildren();
}

async function showDetail(id) {
  const path = `panel/pedidos/${id}`;
  const { order, store, distance_m, link } = await call("GET", path);
  open("orders");
  find("#orders-view").hidden = true;
  detail.hidden = false;
  detail.append(
    el("button", { textContent: "← Pedidos", onclick: () => find("#tab-orders").click() }),
    heading(`${title(order)} · ${pesos(order.total_cents)}`),
    badges(order),
    el("p", {
      textContent: order.origin === "customer" ? "Pidió el cliente" : "Pedido del negocio",
    }),
    ...destination(order).filter(Boolean),
    el("p", { textContent: items(order) }),
  );
  detail.querySelector("h3").focus();
  const box = el("div", { className: "map", role: "region", "aria-label": "Negocio y domicilio" });
  if (distance_m != null)
    detail.append(
      box,
      el("p", { textContent: `Distancia en línea recta: ${(distance_m / 1000).toFixed(2)} km` }),
    );
  else detail.append(el("p", { textContent: "Falta un punto para mostrar la ruta." }));
  const action = (textContent, step) =>
    el("button", {
      textContent,
      onclick: () =>
        attempt(async () => {
          await call("POST", `${path}/${step}`);
          await load();
          await showDetail(id);
        }),
    });
  if (!["delivered", "cancelled"].includes(order.status)) {
    if (order.uber_at) detail.append(action("Entregado", "entregado"));
    else {
      const picker = courierPicker(order, true);
      if (picker) detail.append(picker);
      if (link && !order.out_at) {
        const canvas = el("canvas", {
          role: "img",
          "aria-label": "QR de Uber",
          className: "uber-qr",
        });
        detail.append(
          el("h3", { textContent: "Enviar por Uber" }),
          el("p", {
            textContent:
              "Escanea el QR con tu celular desde el negocio. Uber usará tu ubicación para recoger el pedido.",
          }),
          canvas,
          el(
            "label",
            {},
            "Enlace para copiar",
            el("input", { readOnly: true, value: link, onclick: (event) => event.target.select() }),
          ),
          action("Ya lo pedí en Uber", "uber"),
        );
        drawQR(canvas, `${path}/uber.png`).catch(() => {
          canvas.replaceWith(
            el("p", {
              role: "alert",
              textContent: "No se pudo cargar el QR. Usa el enlace.",
            }),
          );
        });
      }
    }
  }
  if (distance_m == null) return;
  const origin = [store.lat, store.lng];
  const home = [order.lat, order.lng];
  detailMap = await drawMap(
    box,
    async () => (await call("GET", "panel/mapa")).ticket,
    { center: origin, zoom: CLOSE },
    "El mapa todavía no está configurado.",
  );
  if (!detailMap) return;
  detailMap.fitBounds([origin, home], { padding: [40, 40], maxZoom: CLOSE });
  L.marker(origin, { icon: pin("store"), title: "Negocio" }).addTo(detailMap);
  L.marker(home, { icon: pin("home"), title: "Cliente" }).addTo(detailMap);
}

async function drawQR(canvas, path) {
  canvas.hidden = true;
  const response = await fetch(path, {
    headers: { Authorization: `Bearer ${panelPass}` },
    signal: AbortSignal.timeout(15000),
  });
  if (!response.ok) throw new Error("QR unavailable");
  const bitmap = await createImageBitmap(await response.blob());
  canvas.width = bitmap.width;
  canvas.height = bitmap.height;
  canvas.getContext("2d").drawImage(bitmap, 0, 0);
  bitmap.close();
  canvas.hidden = false;
}

function showOrders() {
  const shown = (list, heading, orders) => {
    list.replaceChildren(...orders.map(card));
    list.hidden = heading.hidden = orders.length === 0;
  };
  find("#orders-empty").hidden = state.orders.length > 0;
  shown(
    find("#open"),
    find("#open-title"),
    state.orders.filter((order) => order.open),
  );
  shown(
    find("#done"),
    find("#done-title"),
    state.orders.filter((order) => !order.open),
  );
}

// ---------- New order ----------

function addLine(name = "", unitCents = "") {
  const remove = el("button", {
    type: "button",
    textContent: "✕",
    "aria-label": "Quitar producto",
  });
  const row = el(
    "li",
    { className: "line" },
    el(
      "label",
      {},
      "Nombre",
      el("input", { name: "name", maxLength: 60, value: name, autocomplete: "off" }),
    ),
    el(
      "label",
      {},
      "Cant.",
      el("input", {
        name: "quantity",
        type: "number",
        inputMode: "numeric",
        min: 1,
        max: 999,
        value: 1,
      }),
    ),
    el(
      "label",
      {},
      "Precio",
      el("input", {
        name: "price",
        type: "number",
        inputMode: "decimal",
        min: 0,
        step: 0.01,
        value: unitCents === "" ? "" : unitCents / 100,
      }),
    ),
    remove,
  );
  row.querySelector('[name="name"]').setAttribute("list", "products");
  remove.addEventListener("click", () => {
    row.remove();
    if (!find("#lines").children.length) addLine();
    showTotal();
  });
  find("#lines").append(row);
}

function readLines() {
  return [...find("#lines").children]
    .map((row) => ({
      name: row.querySelector('[name="name"]').value.trim(),
      quantity: Number(row.querySelector('[name="quantity"]').value),
      unit_cents: toCents(row.querySelector('[name="price"]').value || "0"),
    }))
    .filter((line) => line.name !== "");
}

/** A preview only: the server computes the total it charges. */
function showTotal() {
  const lines = readLines().reduce((sum, line) => sum + line.quantity * line.unit_cents, 0);
  find("#total").textContent = pesos(lines + toCents(find("#delivery").value || "0"));
}

function fillForm() {
  const hasCouriers = state.couriers.length > 0;
  find("#no-couriers").hidden = hasCouriers;
  find("#order-form").hidden = !hasCouriers;
  const picked = find("#courier").value;
  find("#courier").replaceChildren(
    ...state.couriers.map((courier) =>
      el("option", { value: courier.point_id, textContent: courier.name }),
    ),
  );
  if (state.couriers.some((courier) => courier.point_id === picked))
    find("#courier").value = picked;
  find("#products").replaceChildren(
    ...state.products.map((product) => el("option", { value: product.name })),
  );
  if (state.test_amount_cents > 0) {
    find("#test-note").textContent =
      `Tu cuenta es de prueba: SALE cobra ${pesos(state.test_amount_cents)} por pedido, aunque sume más.`;
    find("#test-note").hidden = false;
  }
}

function resetForm() {
  // Several orders in a row often go with the same delivery person.
  const courier = find("#courier").value;
  find("#order-form").reset();
  find("#lines").replaceChildren();
  addLine();
  find("#delivery").value = state.delivery_cents / 100;
  find("#courier").value = courier;
  fillForm();
  showTotal();
  formReady = true;
}

// A known product brings its last price, if the owner hasn't typed one.
find("#lines").addEventListener("change", (event) => {
  if (event.target.name !== "name") return;
  const product = state.products.find(
    (one) => one.name.toLowerCase() === event.target.value.trim().toLowerCase(),
  );
  const price = event.target.closest(".line").querySelector('[name="price"]');
  if (product && price.value === "") price.value = product.unit_cents / 100;
  showTotal();
});
find("#order-form").addEventListener("input", showTotal);
find("#add-line").addEventListener("click", () => addLine());

/** Says what's missing next to the field, before going to the server. */
function missing() {
  if (find("#address").value.trim() === "") return ["Falta el domicilio.", find("#address")];
  if (readLines().length === 0)
    return ["Agrega al menos un producto, con su nombre.", find('#lines [name="name"]')];
  return null;
}

find("#order-form").addEventListener("submit", (event) => {
  event.preventDefault();
  find("#sent").textContent = "";
  const gap = missing();
  find("#form-problem").hidden = !gap;
  if (gap) {
    find("#form-problem").textContent = gap[0];
    gap[1].focus();
    return;
  }
  attempt(async () => {
    const order = await call("POST", "panel/pedidos", {
      id: orderId,
      point_id: find("#courier").value,
      recipient: find("#recipient").value,
      address: find("#address").value,
      reference: find("#reference").value,
      note: find("#note").value,
      lines: readLines(),
      delivery_cents: toCents(find("#delivery").value || "0"),
    });
    orderId = crypto.randomUUID();
    resetForm();
    find("#sent").textContent = `Pedido ${order.folio} mandado con ${order.courier}.`;
    await load().catch(() => {});
  });
});

// ---------- Couriers ----------

function showCouriers() {
  find("#couriers-empty").hidden = state.couriers.length > 0;
  const stat = (label, value) =>
    el("div", {}, el("dt", { textContent: label }), el("dd", { textContent: value }));
  find("#couriers").replaceChildren(
    ...state.couriers.map((courier) =>
      el(
        "li",
        { className: "card order" },
        el("h3", { textContent: courier.name }),
        el(
          "dl",
          { className: "stats" },
          stat("Pendientes", String(courier.open)),
          stat("Entregados hoy", String(courier.delivered)),
          stat("Pagado hoy", pesos(courier.paid_cents)),
          stat("Efectivo hoy", pesos(courier.cash_cents)),
        ),
      ),
    ),
  );
}

// ---------- The store: where it is, its fee, its zone and its catalog ----------

let storeMap = null;
let storePin = null;
let storeLoaded = false;

function markStore(where) {
  // After panning around the world Leaflet gives longitudes past 180.
  const point = L.latLng(where).wrap();
  if (storePin) storePin.setLatLng(point);
  else storePin = L.marker(point, { icon: pin("store"), keyboard: false }).addTo(storeMap);
}

async function openStoreMap(store) {
  if (storeMap) {
    storeMap.invalidateSize();
    return;
  }
  const view = store ? { center: [store.lat, store.lng], zoom: CLOSE } : MEXICO;
  storeMap = await drawMap(
    find("#store-map"),
    async () => (await call("GET", "panel/mapa")).ticket,
    view,
    "El mapa todavía no está listo: falta la key de Mapbox en el servidor de Mandado.",
  );
  find("#store-center").hidden = !storeMap;
  if (!storeMap) return;
  if (store) markStore([store.lat, store.lng]);
  storeMap.on("click", (event) => markStore(event.latlng));
}

function productRow(product) {
  const price = el("input", {
    type: "number",
    inputMode: "decimal",
    min: 0,
    step: 0.01,
    value: product.unit_cents / 100,
    "aria-label": `Precio de ${product.name}`,
  });
  const available = el("input", {
    type: "checkbox",
    checked: product.available,
    "aria-label": `${product.name}: disponible`,
  });
  // Saved without attempt, which blocks the screen and takes the focus away from the next field. Only this row changes.
  const save = async () => {
    if (price.value === "") price.value = product.unit_cents / 100;
    const changed = {
      name: product.name,
      unit_cents: toCents(price.value),
      available: available.checked,
    };
    find("#problem").hidden = true;
    try {
      await call("PUT", `panel/productos/${product.id}`, changed);
      Object.assign(product, changed);
      find("#status").textContent = `${product.name}: guardado`;
    } catch (error) {
      find("#problem").textContent = error.message;
      find("#problem").hidden = false;
    }
    price.value = product.unit_cents / 100;
    available.checked = product.available;
  };
  price.addEventListener("change", save);
  available.addEventListener("change", save);
  const remove = el("button", {
    type: "button",
    textContent: "Quitar",
    "aria-label": `Quitar ${product.name}`,
  });
  remove.addEventListener("click", () => {
    // No dialogs in the frame: the first tap asks.
    if (remove.dataset.sure !== "1") {
      remove.dataset.sure = "1";
      remove.textContent = "¿Quitar?";
      remove.setAttribute("aria-label", `¿Quitar ${product.name}? Toca otra vez`);
      remove.classList.add("danger");
      setTimeout(() => {
        delete remove.dataset.sure;
        remove.textContent = "Quitar";
        remove.setAttribute("aria-label", `Quitar ${product.name}`);
        remove.classList.remove("danger");
      }, 5000);
      return;
    }
    attempt(async () => {
      await call("DELETE", `panel/productos/${product.id}`);
      await loadStore();
      find("#status").textContent = `${product.name}: quitado`;
      find("#product-name").focus();
    });
  });
  return el(
    "li",
    { className: "product" },
    el("span", { className: "name", textContent: product.name }),
    price,
    el("label", { className: "check" }, available, "Disponible"),
    remove,
  );
}

async function loadStore() {
  const { store, products } = await call("GET", "panel/tienda");
  find("#store-empty").hidden = Boolean(store) && products.length > 0;
  find("#catalog").replaceChildren(...products.map(productRow));
  if (!storeLoaded && store) {
    find("#store-fee").value = store.delivery_cents / 100;
    find("#store-radius").value = store.radius_m / 1000;
  }
  storeLoaded = true;
  await openStoreMap(store);
}

find("#store-center").addEventListener("click", () => markStore(storeMap.getCenter()));

find("#store-form").addEventListener("submit", (event) => {
  event.preventDefault();
  find("#store-saved").textContent = "";
  const problem = find("#store-problem");
  problem.hidden = Boolean(storePin);
  if (!storePin) {
    problem.textContent = storeMap
      ? "Toca en el mapa dónde está tu negocio."
      : "Sin el mapa no se puede marcar tu negocio todavía.";
    return;
  }
  const point = storePin.getLatLng();
  attempt(async () => {
    await call("PUT", "panel/tienda", {
      lat: point.lat,
      lng: point.lng,
      delivery_cents: toCents(find("#store-fee").value || "0"),
      radius_m: Math.round(Number(find("#store-radius").value || "0") * 1000),
    });
    find("#store-saved").textContent = "Guardado.";
    await loadStore();
  });
});

// Each new product carries its own id: sent again after a lost answer, it is saved once.
let productId = crypto.randomUUID();
find("#product-form").addEventListener("submit", (event) => {
  event.preventDefault();
  const name = find("#product-name");
  const price = find("#product-price");
  const problem = find("#product-problem");
  const gap =
    name.value.trim() === ""
      ? ["Escribe el nombre del producto.", name]
      : price.value === ""
        ? ["Escribe el precio del producto.", price]
        : null;
  problem.hidden = !gap;
  if (gap) {
    problem.textContent = gap[0];
    gap[1].focus();
    return;
  }
  attempt(async () => {
    const product = await call("POST", "panel/productos", {
      id: productId,
      name: name.value,
      unit_cents: toCents(price.value),
      available: true,
    });
    productId = crypto.randomUUID();
    find("#product-form").reset();
    await loadStore();
    find("#status").textContent = `${product.name}: agregado`;
    name.focus();
  });
});

// ---------- Loading ----------

async function load() {
  state = await call("GET", "panel/pedidos");
  if (find("#problem").textContent === STALE) find("#problem").hidden = true;
  showOrders();
  showCouriers();
  if (formReady) fillForm();
  else resetForm();
}

find("#tab-orders").addEventListener("click", () => {
  open("orders");
  attempt(load);
});
find("#tab-new").addEventListener("click", () => open("new"));
find("#tab-couriers").addEventListener("click", () => {
  open("couriers");
  attempt(load);
});
find("#tab-store").addEventListener("click", () => {
  open("store");
  attempt(loadStore);
});
find("#refresh").addEventListener("click", () => attempt(load));
// Even when the first load fails, SALE must hear the screen works: the error and Actualizar stay on it.
attempt(async () => {
  try {
    await load();
  } finally {
    find("#loading").hidden = true;
    told = true;
    open("orders");
    ready();
  }
});
setInterval(() => {
  // Redrawing would close what the owner is changing.
  const busy = document.body.inert || document.querySelector(".manage[open]");
  const watching =
    told && !find("#orders-view").hidden && document.visibilityState === "visible" && !busy;
  if (!watching) return;
  load().catch(() => {
    find("#problem").textContent = STALE;
    find("#problem").hidden = false;
  });
}, 20_000);
