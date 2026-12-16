import { expect, type FrameLocator, type Page, test } from "@playwright/test";
import { closeOutsideSale, openCourierScreen, payAsTeam, secondCourier } from "./repartidores";
import { expectFits, openMerchantScreen, openTeamScreen } from "./sale";

const MODULE = "mandado";
let run = 0;
/** Each test writes its own address: SALE de desarrollo keeps the orders of earlier runs. */
const uniqueAddress = () => `Calle ${Date.now() % 100000}-${++run}`;

async function sendOrder(page: Page, address: string, courier = "Moto 1") {
  const panel = await openMerchantScreen(page, MODULE);
  await panel.getByRole("button", { name: "Nuevo pedido" }).click();
  // The store tab has its own price and fee fields.
  const form = panel.locator("#order-form");
  await form.getByLabel(/^Para/).fill("Doña Lupe");
  await form.getByLabel("Domicilio").fill(address);
  await form.getByLabel("Referencias").fill("Casa azul");
  await form.getByLabel("Nombre", { exact: true }).fill("Coca 600");
  await form.getByLabel("Cant.").fill("2");
  await form.getByLabel("Precio").fill("22");
  await form.getByLabel("Envío").fill("30");
  await form
    .getByRole("combobox", { name: "Repartidor", exact: true })
    .selectOption({ label: courier });
  await expect(panel.locator("#total")).toHaveText("$74.00");
  await panel.getByRole("button", { name: "Mandar pedido" }).click();
  await expect(panel.getByText(new RegExp(`Pedido \\d+ mandado con ${courier}`))).toBeVisible();
  return panel;
}

const orderCard = (screen: FrameLocator, address: string) =>
  screen.getByRole("listitem").filter({ hasText: address });

test.beforeAll(async ({ browser }) => {
  // The first QR becomes «Moto 1» and the second «Moto 2», each opened once in SALE Cobros.
  const page = await browser.newPage();
  for (const screen of [
    await openCourierScreen(page, MODULE, "Moto 1"),
    await secondCourier(page, MODULE, "Moto 2"),
  ]) {
    await expect(screen.getByRole("heading", { name: "Tus entregas" })).toBeVisible();
    await expect(screen.getByText("Cargando tus entregas…")).toBeHidden();
  }
  await page.close();
});

test("el dueño manda un pedido y solo su repartidor lo ve", async ({ page, browser }) => {
  const address = uniqueAddress();
  const panel = await sendOrder(page, address);
  await panel.getByRole("button", { name: "Pedidos" }).click();
  const owned = orderCard(panel, address);
  await expect(owned).toContainText("Con Moto 1");
  await expect(owned).toContainText("Por salir");
  await expect(owned).toContainText("Sin pagar");

  const moto1 = await openTeamScreen(await browser.newPage(), MODULE);
  await expect(orderCard(moto1, address)).toContainText("Casa azul");
  await expect(orderCard(moto1, address)).toContainText("2 Coca 600 · Envío $30.00");

  const other = await browser.newPage();
  const moto2 = await secondCourier(other, MODULE, "Moto 2");
  await expect(moto2.getByRole("heading", { name: "Tus entregas" })).toBeVisible();
  await expect(moto2.getByText(address)).toHaveCount(0);
});

test("el repartidor sale, cobra en la puerta con CoDi y el dueño lo ve pagado y entregado", async ({
  page,
  browser,
}) => {
  const address = uniqueAddress();
  await sendOrder(page, address);
  const courier = await browser.newPage();
  let moto1 = await openTeamScreen(courier, MODULE);
  await orderCard(moto1, address).getByRole("button", { name: "Ya salí" }).click();
  await expect(orderCard(moto1, address)).toContainText("En camino");
  await orderCard(moto1, address).getByRole("button", { name: "Cobrar $74.00" }).click();
  await payAsTeam(courier);

  moto1 = await openTeamScreen(courier, MODULE);
  await expect(async () => {
    await moto1.getByRole("button", { name: "Actualizar" }).click();
    await expect(orderCard(moto1, address)).toContainText("Pagado con SALE", { timeout: 1000 });
  }).toPass();
  await orderCard(moto1, address).getByRole("button", { name: "Entregado" }).click();
  const done = moto1.getByRole("list", { name: "Listas hoy" });
  await expect(done.getByRole("listitem").filter({ hasText: address })).toContainText("Entregado");

  const panel = await openMerchantScreen(page, MODULE);
  const owned = panel
    .getByRole("list", { name: "Listos hoy" })
    .getByRole("listitem")
    .filter({ hasText: address });
  await expect(owned).toContainText("Entregado");
  await expect(owned).toContainText("Pagado con SALE");
  await expect(owned.getByRole("button", { name: "Cancelar pedido" })).toHaveCount(0);
});

test("si le pagan en efectivo, el dueño lo ve cobrado fuera de SALE", async ({ page, browser }) => {
  const address = uniqueAddress();
  await sendOrder(page, address);
  const courier = await browser.newPage();
  let moto1 = await openTeamScreen(courier, MODULE);
  await orderCard(moto1, address).getByRole("button", { name: "Entregado" }).click();
  await expect(orderCard(moto1, address)).toContainText("Entregado");
  await orderCard(moto1, address).getByRole("button", { name: "Cobrar $74.00" }).click();
  await closeOutsideSale(courier);

  moto1 = await openTeamScreen(courier, MODULE);
  await expect(async () => {
    await moto1.getByRole("button", { name: "Actualizar" }).click();
    await expect(orderCard(moto1, address)).toContainText("Cobrado fuera de SALE", {
      timeout: 1000,
    });
  }).toPass();
  const panel = await openMerchantScreen(page, MODULE);
  await panel.getByRole("button", { name: "Repartidores" }).click();
  await expect(panel.getByRole("listitem").filter({ hasText: "Moto 1" })).toContainText(
    "Efectivo hoy",
  );
});

test("el dueño manda con otro repartidor y cancela un pedido", async ({ page, browser }) => {
  const moving = uniqueAddress();
  const cancelled = uniqueAddress();
  await sendOrder(page, moving);
  const panel = await sendOrder(page, cancelled);
  await panel.getByRole("button", { name: "Pedidos" }).click();

  const card = orderCard(panel, moving);
  await card.getByText("Cambiar repartidor o cancelar").click();
  await card.getByRole("combobox").selectOption({ label: "Moto 2" });
  await card.getByRole("button", { name: "Mandar con otro" }).click();
  await expect(orderCard(panel, moving)).toContainText("Con Moto 2");

  await orderCard(panel, cancelled).getByText("Cambiar repartidor o cancelar").click();
  await orderCard(panel, cancelled).getByRole("button", { name: "Cancelar pedido" }).click();
  await orderCard(panel, cancelled)
    .getByRole("button", { name: "Toca otra vez para cancelar" })
    .click();
  await expect(
    panel
      .getByRole("list", { name: "Listos hoy" })
      .getByRole("listitem")
      .filter({ hasText: cancelled }),
  ).toContainText("Cancelado");

  const moto2 = await secondCourier(await browser.newPage(), MODULE, "Moto 2");
  await expect(orderCard(moto2, moving)).toContainText("Por salir");
  const moto1 = await openTeamScreen(await browser.newPage(), MODULE);
  await expect(orderCard(moto1, cancelled)).toContainText("Cancelado");
  await expect(orderCard(moto1, cancelled).getByRole("button")).toHaveCount(0);
  await expect(moto1.getByText(moving)).toHaveCount(0);
});

test("las dos pantallas caben del celular a la computadora", async ({ page }) => {
  const address = uniqueAddress();
  await sendOrder(page, address);
  const moto1 = await openTeamScreen(page, MODULE);
  await orderCard(moto1, address).getByRole("button", { name: "Ya salí" }).click();
  await expect(orderCard(moto1, address)).toContainText("En camino");
  await openMerchantScreen(page, MODULE);
  await expectFits(page, "Por entregar o cobrar");
  await openTeamScreen(page, MODULE);
  await expectFits(page, address);
});

test("el formulario dice qué falta sin mandar nada", async ({ page }) => {
  const panel = await openMerchantScreen(page, MODULE);
  await panel.getByRole("button", { name: "Nuevo pedido" }).click();
  await panel.getByRole("button", { name: "Mandar pedido" }).click();
  await expect(panel.getByText("Falta el domicilio.")).toBeVisible();
  await expect(panel.getByLabel("Domicilio")).toBeFocused();
  await panel.getByLabel("Domicilio").fill(uniqueAddress());
  await panel.getByRole("button", { name: "Mandar pedido" }).click();
  await expect(panel.getByText("Agrega al menos un producto, con su nombre.")).toBeVisible();
  await expect(panel.getByText(/mandado con/)).toHaveCount(0);
});
