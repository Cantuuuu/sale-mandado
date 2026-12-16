import { expect, test } from "@playwright/test";
import { expectFits, openMerchantScreen } from "./sale";

const MODULE = "mandado";

test("el dueño marca su negocio y arma su catálogo, y siguen ahí al volver", async ({ page }) => {
  // SALE de desarrollo keeps the store of earlier runs: each run uses its own product and fee.
  const product = `Bolillo ${Date.now() % 100000}`;
  const fee = String(30 + (Date.now() % 20));
  let panel = await openMerchantScreen(page, MODULE);
  await panel.getByRole("button", { name: "Tu negocio" }).click();
  const map = panel.getByLabel("Mapa para marcar tu negocio");
  await expect(map.locator(".leaflet-tile-loaded").first()).toBeVisible();
  await expect(panel.getByText("© Mapbox © OpenStreetMap")).toBeVisible();

  await map.click({ position: { x: 120, y: 140 } });
  await expect(map.locator(".pin.store")).toBeVisible();
  await panel.getByLabel("Envío fijo").fill(fee);
  await panel.getByLabel("Entregas hasta (km)").fill("2.5");
  await panel.getByRole("button", { name: "Guardar" }).click();
  await expect(panel.getByText("Guardado.")).toBeVisible();

  const adding = panel.locator("#product-form");
  await adding.getByLabel("Producto").fill(product);
  await adding.getByLabel("Precio").fill("3.5");
  await adding.getByRole("button", { name: "Agregar" }).click();
  const row = panel.getByRole("listitem").filter({ hasText: product });
  await expect(row.getByLabel(`Precio de ${product}`)).toHaveValue("3.5");

  await row.getByLabel("Disponible").uncheck();
  await expect(panel.getByText(`${product}: guardado`)).toBeAttached();

  panel = await openMerchantScreen(page, MODULE);
  await panel.getByRole("button", { name: "Tu negocio" }).click();
  await expect(panel.getByLabel("Envío fijo")).toHaveValue(fee);
  await expect(panel.getByLabel("Entregas hasta (km)")).toHaveValue("2.5");
  await expect(panel.locator(".pin.store")).toBeVisible();
  const again = panel.getByRole("listitem").filter({ hasText: product });
  await expect(again.getByLabel("Disponible")).not.toBeChecked();

  // The new order form starts from the store's fee.
  await panel.getByRole("button", { name: "Nuevo pedido" }).click();
  await expect(panel.getByLabel("Envío", { exact: true })).toHaveValue(fee);

  await panel.getByRole("button", { name: "Tu negocio" }).click();
  await again.getByRole("button", { name: "Quitar" }).click();
  await again.getByRole("button", { name: /¿Quitar .*Toca otra vez/ }).click();
  await expect(again).toHaveCount(0);
});

test("la pestaña del negocio cabe en cualquier pantalla", async ({ page }) => {
  const panel = await openMerchantScreen(page, MODULE);
  await expect(panel.getByRole("heading", { name: "Pedidos" })).toBeVisible();
  await expectFits(page, "Por entregar o cobrar");
  await page.getByRole("button", { name: "Tu negocio" }).click();
  await expect(page.getByRole("heading", { name: "Catálogo" })).toBeVisible();
  for (const width of [320, 360, 820, 1280, 1440]) {
    await page.setViewportSize({ width, height: 800 });
    const content = await page.evaluate(() => document.documentElement.scrollWidth);
    expect(content, `a ${width} px`).toBeLessThanOrEqual(width);
  }
});
