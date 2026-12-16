import { expect, test } from "@playwright/test";
import { openCourierScreen } from "./repartidores";
import { openCustomerScreen, openMerchantScreen, pay } from "./sale";

const MODULE = "mandado";

test("el cliente elige su domicilio, paga y el dueño ve el pedido pagado", async ({ page }) => {
  const product = `Pan ${Date.now()}`;
  const address = `Calle Roble ${Date.now()}`;
  await openCourierScreen(page, MODULE, "Moto 1");
  let panel = await openMerchantScreen(page, MODULE);
  await panel.getByRole("button", { name: "Tu negocio" }).click();
  await panel.getByRole("button", { name: "Marcar el centro del mapa" }).click();
  await panel.getByLabel("Envío fijo").fill("40");
  await panel.getByLabel("Entregas hasta (km)").fill("0.1");
  await panel.getByRole("button", { name: "Guardar" }).click();
  await expect(panel.getByText("Guardado.")).toBeVisible();
  const catalog = panel.locator("#product-form");
  await catalog.getByLabel("Producto").fill(product);
  await catalog.getByLabel("Precio").fill("22");
  await catalog.getByRole("button", { name: "Agregar" }).click();
  await expect(panel.getByLabel(`Precio de ${product}`)).toHaveValue("22");

  const customer = await openCustomerScreen(page, MODULE);
  const next = customer.getByRole("button", { name: "Siguiente" });
  await customer.getByRole("button", { name: `Agregar ${product}` }).click();
  await next.click();
  const map = customer.getByLabel("Mapa para marcar tu domicilio");
  await expect(map).toBeHidden();
  await customer.getByLabel("Acepto el aviso de privacidad").check();
  await expect(map.locator(".leaflet-tile-loaded").first()).toBeVisible();
  await customer.getByLabel("Calle y número").fill(address);
  await map.click({ position: { x: 30, y: 100 } });
  await expect(
    customer.getByText("Fuera de la zona de entrega: entregamos hasta 0.1 km."),
  ).toBeVisible();
  await expect(next).toBeDisabled();
  await customer.getByRole("button", { name: "Marcar el centro del mapa" }).click();
  await next.click();
  await expect(customer.getByText("$62.00", { exact: true })).toBeVisible();
  await customer.getByRole("button", { name: "Continuar al pago" }).click();
  await pay(page);

  panel = await openMerchantScreen(page, MODULE);
  const order = panel.getByRole("listitem").filter({ hasText: address });
  await expect(async () => {
    await panel.getByRole("button", { name: "Actualizar" }).click();
    await expect(order.getByText("Pagado con SALE", { exact: true })).toBeVisible({
      timeout: 1000,
    });
  }).toPass();
  await page.route("**/uber.png", (route) => route.abort(), { times: 1 });
  await order.getByText("Ver detalle").click();
  const detail = panel.locator("#detail");
  await expect(detail.getByText("No se pudo cargar el QR. Usa el enlace.")).toBeVisible();
  await expect(detail.getByLabel("Enlace para copiar")).toHaveValue(
    /^https:\/\/m\.uber\.com\/ul\//,
  );
  await expect(detail.locator(".pin")).toHaveCount(2);
  await detail.locator("select").selectOption({ label: "Moto 1" });
  await detail.getByText("Mandar con repartidor").click();
  const courier = await openCourierScreen(page, MODULE, "Moto 1");
  await expect(courier.getByText(address)).toBeVisible();
  panel = await openMerchantScreen(page, MODULE);
  await panel.locator(".order").filter({ hasText: address }).getByText("Ver detalle").click();
  await expect(detail.getByRole("img", { name: "QR de Uber" })).toBeVisible();
  await detail.getByText("Ya lo pedí en Uber").click();
  await expect(detail.getByText("En camino por Uber")).toBeVisible();
  await detail.getByRole("button", { name: "Entregado" }).click();
  await expect(detail.getByText("Entregado")).toBeVisible();
});
