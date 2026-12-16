// The delivery person's screen, in SALE Cobros: only the orders of their own QR.

import { announce, badges, destination, el, heading, items, title } from "./common.js";
import { attempt, call, pesos, propose, ready } from "./ui/sale.js";

const find = (selector) => document.querySelector(selector);
const STALE = "Sin conexión: puede que tus entregas no estén al día.";
const done = { salir: "En camino", entregar: "Entregado", regresar: "Regresó a la tienda" };
let told = false;

function actions(order) {
  const buttons = [];
  const canStep = order.status !== "cancelled" && order.status !== "delivered";
  if (order.status !== "cancelled" && order.payment === "none") {
    buttons.push(
      el("button", {
        type: "button",
        className: "primary",
        textContent: `Cobrar ${pesos(order.total_cents)}`,
        // Back from SALE, the card must not offer the same charge again.
        onclick: () =>
          attempt(async () => {
            await propose(`reparto/entregas/${order.id}/cobro`, {});
            await load();
          }),
      }),
    );
  }
  const step = (label, path) =>
    el("button", {
      type: "button",
      textContent: label,
      onclick: () =>
        attempt(async () => {
          await call("POST", `reparto/entregas/${order.id}/${path}`);
          await load();
          announce(`Pedido ${order.folio}: ${done[path]}`, order.id);
        }),
    });
  if (canStep && order.status !== "out") buttons.push(step("Ya salí", "salir"));
  if (canStep) buttons.push(step("Entregado", "entregar"));
  if (order.status === "out") buttons.push(step("No lo recibieron", "regresar"));
  return buttons.length ? el("div", { className: "buttons" }, ...buttons) : null;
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
    badges(order),
    ...destination(order),
    el("p", { className: "items", textContent: items(order) }),
    actions(order),
  );
  node.dataset.order = order.id;
  return node;
}

function show(list, titleNode, orders) {
  list.replaceChildren(...orders.map(card));
  list.hidden = titleNode.hidden = orders.length === 0;
}

async function load() {
  const { orders } = await call("GET", "reparto/entregas");
  if (find("#problem").textContent === STALE) find("#problem").hidden = true;
  find("#empty").hidden = orders.length > 0;
  show(
    find("#open"),
    find("#open-title"),
    orders.filter((order) => order.open),
  );
  show(
    find("#done"),
    find("#done-title"),
    orders.filter((order) => !order.open),
  );
}

// Even when the first load fails, SALE must hear the screen works: the error and Actualizar stay on it.
attempt(async () => {
  try {
    await load();
  } finally {
    find("#loading").hidden = true;
    told = true;
    ready();
  }
});

function refresh() {
  if (!told || document.visibilityState !== "visible" || document.body.inert) return;
  load().catch(() => {
    find("#problem").textContent = STALE;
    find("#problem").hidden = false;
  });
}

find("#refresh").addEventListener("click", () => attempt(load));
// The owner may send another order while the screen is open, and a charge may finish while it was hidden.
setInterval(refresh, 20_000);
document.addEventListener("visibilitychange", refresh);
