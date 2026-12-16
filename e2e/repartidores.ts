// What a store with several delivery people does in SALE: one QR each, opened in SALE Cobros, and charging at the door.
// The kit only opens its example QR and has no helper to pay from the team screen.
import { expect, type Page } from "@playwright/test";
import { openTeamScreen } from "./sale";

const BOARD = "http://localhost:8780";
let counter = 0;

type Qr = { id: string; slug: string; name: string; module: string; team_modules: string[] };

async function qrs(page: Page): Promise<Qr[]> {
  const response = await page.request.get("/api/merchant/qrs");
  expect(response.ok()).toBe(true);
  return (await response.json()).qrs;
}

async function offerToTeam(page: Page, qr: Qr, name: string, module: string) {
  const response = await page.request.patch(`/api/merchant/qrs/${qr.id}`, {
    data: { name, active: true, module: qr.module, team_modules: [module], team_amount: true },
  });
  expect(response.ok(), await response.text()).toBe(true);
}

/** Opens the module's example QR in SALE Cobros, renamed so it reads as a delivery person. */
export async function openCourierScreen(page: Page, module: string, name: string) {
  const screen = await openTeamScreen(page, module);
  const example = (await qrs(page)).find((qr) => qr.slug === `ejemploqr${module}`);
  if (example && example.name !== name) {
    await offerToTeam(page, example, name, module);
    return openTeamScreen(page, module);
  }
  return screen;
}

/** A second QR of the store, offering the module to the team, opened in SALE Cobros. Created once. */
export async function secondCourier(page: Page, module: string, name: string) {
  await openTeamScreen(page, module);
  let qr = (await qrs(page)).find((one) => one.name === name);
  if (!qr) {
    const response = await page.request.post("/api/merchant/qrs", { data: { name } });
    expect(response.ok(), await response.text()).toBe(true);
    qr = (await qrs(page)).find((one) => one.name === name);
  }
  if (!qr) throw new Error(`SALE no creó el QR ${name}`);
  if (!qr.team_modules.includes(module)) await offerToTeam(page, qr, name, module);
  await page.goto(`/comercio/cobrar/modulo/${module}?qr=${qr.id}`);
  return page.frameLocator("iframe");
}

/** Sends to the customer's bank the charge the team proposed, and accepts it in the simulated bank. */
export async function payAsTeam(page: Page) {
  counter += 1;
  const phone = `57${String(Date.now()).slice(-5)}${String(counter).padStart(3, "0")}`;
  await page.getByLabel("Celular de tu cliente").fill(phone);
  // SALE rewords this consent now and then: what stays is that the customer accepted the charge.
  await page.getByRole("checkbox", { name: /aceptó recibir este cobro/ }).check();
  await page.getByRole("button", { name: "Mandar a su banco" }).click();
  await expect(page.getByRole("heading", { name: "Esperando el pago" })).toBeVisible();
  const response = await page.request.post(`${BOARD}/pagar-push`);
  expect(response.ok()).toBe(true);
  await expect(page.getByRole("heading", { name: "Ya te pagaron" })).toBeVisible({
    timeout: 15_000,
  });
}

/** Closes the charge the team proposed as paid another way, like cash at the door. */
export async function closeOutsideSale(page: Page) {
  await page.getByRole("button", { name: "Enseñar QR de CoDi" }).click();
  await page.getByRole("button", { name: "Cobrar fuera de SALE" }).click();
  await page.getByRole("button", { name: "Sí, ya me pagó de otra forma" }).click();
  await expect(page.getByRole("heading", { name: "Cobrado fuera de SALE" })).toBeVisible({
    timeout: 15_000,
  });
}
