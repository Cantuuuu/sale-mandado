// What the owner's panel and the delivery screen share: building elements and naming each state.
import { pesos } from "./ui/sale.js";

/** Builds an element with text through textContent, never innerHTML. aria-* props become attributes. */
export function el(tag, props = {}, ...children) {
  const node = document.createElement(tag);
  for (const [key, value] of Object.entries(props)) {
    if (key.startsWith("aria-")) node.setAttribute(key, value);
    else node[key] = value;
  }
  node.append(...children.filter((child) => child !== null && child !== undefined && child !== ""));
  return node;
}

const statuses = {
  pending: ["Por salir", "low"],
  out: ["En camino", "low"],
  returned: ["Regresó a la tienda", "bad"],
  delivered: ["Entregado", "good"],
  cancelled: ["Cancelado", ""],
};
const payments = {
  paid: ["Pagado con SALE", "good"],
  cash: ["Cobrado fuera de SALE", "good"],
  // Normal before delivery: paid at the door.
  none: ["Sin pagar", ""],
};

export function badges(order) {
  const [status, statusLook] =
    order.uber_at && order.status === "out"
      ? ["En camino por Uber", "low"]
      : statuses[order.status];
  const shown = [el("span", { className: `badge ${statusLook}`, textContent: status })];
  if (order.status !== "cancelled" || order.payment !== "none") {
    const [payment, paymentLook] = payments[order.payment];
    shown.push(el("span", { className: `badge ${paymentLook}`, textContent: payment }));
  }
  if (order.status === "cancelled" && order.payment === "paid") {
    shown.push(el("span", { className: "badge bad", textContent: "Devuélvele lo que pagó" }));
  }
  if (order.extra_payments > 0) {
    const times = order.extra_payments === 1 ? "un pago" : `${order.extra_payments} pagos`;
    shown.push(
      el("span", { className: "badge bad", textContent: `Pagó de más: devuélvele ${times}` }),
    );
  }
  return el("p", { className: "badges" }, ...shown);
}

export const items = (order) =>
  order.lines.map((line) => `${line.quantity} ${line.name}`).join(" · ") +
  (order.delivery_cents > 0 ? ` · Envío ${pesos(order.delivery_cents)}` : "");

/** Who and where, or a note that it was deleted after the days the privacy notice promises. */
export function destination(order) {
  if (order.forgotten) {
    return [el("p", { className: "muted", textContent: "Los datos de entrega ya se borraron." })];
  }
  return [
    el("p", { className: "address", textContent: order.address }),
    order.reference ? el("p", { className: "muted", textContent: order.reference }) : null,
    order.note ? el("p", { className: "muted", textContent: `Nota: ${order.note}` }) : null,
  ].filter(Boolean);
}

export const title = (order) =>
  `#${order.folio}${!order.forgotten && order.recipient ? ` · ${order.recipient}` : ""}`;

/** Tells a screen reader what changed, and gives the focus back to the order's card, which was redrawn. */
export function announce(text, orderId) {
  document.querySelector("#status").textContent = text;
  document.querySelector(`[data-order="${orderId}"] h3`)?.focus();
}

/** For a heading that gets the focus back after a redraw. */
export const heading = (text) => el("h3", { textContent: text, tabIndex: -1 });
