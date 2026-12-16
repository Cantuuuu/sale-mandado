# Mandado

## Overview

In the user's words: "Más bien que un Rappi pero personal, que sirva únicamente para mí como negocio y cada uno lo tiene individual. No poner a competir negocios, pero sí como gestión para los que tienen un cliente y quieren enviarle el pedido y ver que sí lo entregó y ya le paga con código."

Decisions from the user (2026-12-15): one SALE QR per delivery person ("Uno por repartidor"); name "Mandado"; build to the end without stopping at gates, publish on their GitHub, validate every screen.

## Feasibility

| Necesidad                                                       | ¿Se puede? | Cómo                                                                                                             |
| --------------------------------------------------------------- | ---------- | ---------------------------------------------------------------------------------------------------------------- |
| Anotar el pedido que me hizo un cliente (WhatsApp, teléfono)    | Sí         | Lo captura el dueño en su panel, con sus precios y el costo de envío                                             |
| Mandarlo con un repartidor                                      | Sí         | Cada repartidor tiene su QR en SALE ("Moto 1"); el pedido se asigna a ese QR                                     |
| Que el repartidor vea solo sus entregas                         | Sí         | Pantalla `team`: `AsTeam` da el `point` y solo se lee lo de ese QR                                               |
| Saber quién lo entregó                                          | Sí         | `member.id` guardado en cada cambio                                                                              |
| Cobrar "con código" en la puerta                                | Sí         | El repartidor propone desde `team`; SALE Cobros enseña el QR de CoDi, lo manda al celular o da un enlace de 24 h |
| Que quede pagado solo                                           | Sí         | `payment.paid` con `order_id` en `metadata`                                                                      |
| Pagó en efectivo                                                | Sí         | `payment.closed_outside`: no es un pago comprobado                                                               |
| Ver en vivo qué falta, qué va en camino, qué se entregó y cobró | Sí         | Pantalla `merchant`                                                                                              |
| GPS o mapa                                                      | No         | El marco no da ubicación                                                                                         |
| Avisarle al cliente                                             | No         | SALE no manda avisos                                                                                             |
| Que el cliente siga su pedido                                   | Todavía no | No hay enlaces a la pantalla `customer` fuera del local                                                          |
| Pagar después, en días                                          | No         | Es crédito (legal.md)                                                                                            |

| Pantalla             | Qué enseña                                                                              | Qué guarda                                                                 | Con qué pase                                          |
| -------------------- | --------------------------------------------------------------------------------------- | -------------------------------------------------------------------------- | ----------------------------------------------------- |
| Cliente (`customer`) | No la tiene                                                                             | —                                                                          | —                                                     |
| Equipo (`team`)      | Las entregas de su QR: para quién, domicilio, referencias, lo que lleva, total y estado | "Salí", "Entregado", "No lo recibieron", con `member.id`; propone el cobro | El del equipo, revisado en cada solicitud; solo su QR |
| Dueño (`merchant`)   | Todos los pedidos, repartidores y su corte del día                                      | Pedidos nuevos, a quién van, cancelar                                      | El del dueño; no propone                              |

## Key Decisions

- **Who captures orders:** the owner, in `merchant`. The team pass only reads and saves what belongs to its own QR, so a cashier at one QR can't assign orders to another one.
- **How the module knows the delivery people:** a QR becomes a "repartidor" the first time someone opens Mandado on it in SALE Cobros (`AsTeam` returns `point`). The owner panel lists them and explains how to add one when the list is empty.
- **Paid and delivered are separate facts.** Paid comes only from `payment.paid` (or `payment.closed_outside`, shown as cash). Delivered comes from the delivery person's tap. Paying by link before leaving is possible, so payment can't imply delivery.
- **Charge from the team screen at any time** while the order is open and not paid: SALE Cobros then offers QR, phone or the 24 h link. Already paid → refuse a new proposal.
- **Products:** free text lines (name, quantity, unit price) typed by the owner, with suggestions from names already used (and their last price). No catalog screen.
- **Delivery fee:** a field in each order, prefilled with the last fee used by that store.
- **Personal data:** recipient name or nickname (optional), address (required), references and note (optional). No phone ever. Blanked 30 days after the order was delivered or cancelled, or 30 days after it was created if it never closed. Own privacy notice at `/privacidad`, linked from the order form; `stores` says it.
- **Concept:** `Pedido <folio> a domicilio` (≤ 40 chars). Folio per store, sequential.
- **Limits:** up to 40 lines, quantity 1–999, unit price $0–$20,000, total $0.01–$20,000 (below the 6,000 UDIS cap). Text: name 60, recipient 40, address 200, references 200, note 200.
- **Store time:** America/Mexico_City, like Caja, for "today".
- **No prepay from the owner panel:** `merchant` can't propose. Prepay works by the delivery person sending SALE's 24 h link.
- **Camera / proof photo:** left out of v1 (would add a SALE review item).

## Concerns & Decisions

- ⚠️ Address and name of a third party are personal data (LFPDPPP arts. 7, 15). Decision: minimum fields, own privacy notice, automatic deletion at 30 days, never the phone.
- 💡 The privacy notice needs a contact for ARCO requests: uses the module's repository page until the author sets an email.

## Implementation Details

- Manifest: `id` `mandado`, screens `team: /reparto`, `merchant: /panel`, no `customer`. Events `/events`. `business_types`, `keywords`. `stores`: orders with recipient, address and references deleted after 30 days; delivery people as SALE QR ids and names.
- Tables (`00002_mandado.sql`):
  - `couriers(install_id, point_id, name, seen_at)`, PK (install_id, point_id).
  - `orders(id, install_id, folio, point_id, recipient, address, reference, note, lines jsonb, delivery_cents, total_cents, created_at, out_at, out_by, delivered_at, delivered_by, returned_at, returned_by, cancelled_at, payment_id, paid_at, closed_outside_at, forgotten_at)`, UNIQUE (install_id, folio).
- Routes:
  - Team: `GET /reparto` (page), `GET /reparto/entregas` (AsTeam: upsert courier, list open + today's closed for its point), `POST /reparto/entregas/{id}/{salir|entregar|regresar}` (AsTeam, point-scoped), `POST /reparto/entregas/{id}/cobro` (ProposeFrom TeamScreen, `metadata.order_id`).
  - Merchant: `GET /panel` (page), `GET /panel/pedidos`, `POST /panel/pedidos`, `PUT /panel/pedidos/{id}/repartidor`, `POST /panel/pedidos/{id}/cancelar`, `GET /panel/repartidores` (with today's summary), all AsMerchant.
  - `GET /privacidad`: public notice.
- Events: `payment.paid` → paid_at/payment_id (also on a cancelled one: the owner sees it and returns it); `payment.closed_outside` → closed_outside_at, unless paid.
- Purge: blank personal fields at 30 days, run hourly in the server and before each list.

## Mockups

```
Team (Moto 1)                       Owner: Pedidos
┌───────────────────────────┐       ┌──────────────────────────────────────┐
│ Tus entregas      [↻]     │       │ [Pedidos] [Nuevo pedido] [Repartidores]│
│ ┌───────────────────────┐ │       │ Por salir (2) · En camino (1) · Hoy  │
│ │ #12 · Doña Lupe        │ │       │ #12 Doña Lupe · Moto 1 · $245        │
│ │ Calle 5 #20, casa azul │ │       │   En camino · Sin pagar              │
│ │ 2 Coca 600 · 1 Pan     │ │       │ #11 Juan · Moto 2 · $90              │
│ │ Total $245             │ │       │   Entregado · Pagado con SALE        │
│ │ [Cobrar $245] [Salí]   │ │       └──────────────────────────────────────┘
│ └───────────────────────┘ │       Nuevo pedido: Para, Domicilio, Referencias,
│ Entregadas hoy (1)        │       Productos (nombre, cant., precio) [+],
└───────────────────────────┘       Envío, Repartidor, Total, [Mandar pedido]
```

## Milestones

### Milestone 1: the owner sends an order to a delivery person

- [x] Manifest, migration, wiring; the propina example removed
- [x] Courier registered when the team screen opens; owner lists couriers
- [x] Owner creates an order (server computes total, validates, folio) and lists orders
- [x] Team lists only its point's open orders
- [x] e2e: owner creates an order for the example QR, the team screen shows it; another QR doesn't
      **Done when:** `make test` (another store and another point can't read it) and `make e2e` pass.

### Milestone 2: charge at the door and mark delivered

- [x] Team "Cobrar" proposes the stored total; refuses a paid or cancelled order
- [x] `payment.paid` and `payment.closed_outside` handlers, idempotent
- [x] "Salí", "Entregado", "No lo recibieron", point-scoped, with member id
- [x] Owner sees status, paid with SALE / cash
- [x] e2e: pay as team, then the owner sees it paid and delivered
      **Done when:** `make test` and `make e2e` pass.

### Milestone 3: day summary, reassign, cancel and privacy

- [x] Repartidores tab with today's deliveries, SALE and cash per courier
- [x] Reassign and cancel
- [x] Purge at 30 days; `/privacidad`
      **Done when:** `make test` (purge, scope) and `make e2e` pass.

### Milestone 4: ready to publish

- [x] README with screenshots, icon, LICENSE, infra from Caja, CI green, `make conforme`, `make audit`
      **Done when:** CI green on GitHub and every check passes locally.
