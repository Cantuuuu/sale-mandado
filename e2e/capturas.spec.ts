// Las capturas de tu README: corre make capturas. Siembra datos que se vean bien y toma solo el marco de tu módulo.
import { execSync } from "node:child_process";
import { expect, type FrameLocator, type Page, test } from "@playwright/test";
import { openCourierScreen, payAsTeam, secondCourier } from "./repartidores";
import { openMerchantScreen, openTeamScreen } from "./sale";

const MODULE = "mandado";
const capture = (page: Page, name: string) =>
  page.locator("iframe").screenshot({ path: `../capturas/${name}.png`, animations: "disabled" });

type Seed = {
  para: string;
  address: string;
  reference: string;
  lines: [string, string, string][];
  courier: string;
};

async function send(panel: FrameLocator, seed: Seed) {
  await panel.getByRole("button", { name: "Nuevo pedido" }).click();
  const form = panel.locator("#order-form");
  await form.getByLabel(/^Para/).fill(seed.para);
  await form.getByLabel("Domicilio").fill(seed.address);
  await form.getByLabel("Referencias").fill(seed.reference);
  for (const [index, [name, quantity, price]] of seed.lines.entries()) {
    if (index > 0) await panel.getByRole("button", { name: "Agregar producto" }).click();
    await form.getByLabel("Nombre", { exact: true }).nth(index).fill(name);
    await form.getByLabel("Cant.").nth(index).fill(quantity);
    await form.getByLabel("Precio").nth(index).fill(price);
  }
  await form.getByLabel("Envío").fill("25");
  await form
    .getByRole("combobox", { name: "Repartidor", exact: true })
    .selectOption({ label: seed.courier });
  await panel.getByRole("button", { name: "Mandar pedido" }).click();
  await expect(panel.getByText(/mandado con/)).toBeVisible();
}

test("capturas de las pantallas para el README", async ({ page }) => {
  // Solo la base local de este módulo: las capturas empiezan sin los pedidos de las pruebas.
  execSync(
    `docker compose -f ../dev/compose.yaml exec -T postgres psql -U modulo -d modulo_${MODULE} -c "TRUNCATE orders"`,
    {
      env: { ...process.env, MODULE_ID: MODULE },
    },
  );
  await openCourierScreen(page, MODULE, "Moto 1");
  await secondCourier(page, MODULE, "Moto 2");
  await expect(
    page.frameLocator("iframe").getByRole("heading", { name: "Tus entregas" }),
  ).toBeVisible();

  const panel = await openMerchantScreen(page, MODULE);
  await send(panel, {
    para: "Doña Lupe",
    address: "Av. Juárez 120, depto. 3",
    reference: "Portón negro, junto a la farmacia",
    lines: [
      ["Coca-Cola 600 ml", "2", "22"],
      ["Bolillo", "6", "3"],
      ["Leche entera 1 L", "1", "28.50"],
    ],
    courier: "Moto 1",
  });
  await send(panel, {
    para: "Don Beto",
    address: "Calle Morelos 45",
    reference: "Casa azul de dos pisos",
    lines: [["Garrafón de agua", "1", "45"]],
    courier: "Moto 1",
  });
  await send(panel, {
    para: "Fonda La Güera",
    address: "Mercado Hidalgo, local 12",
    reference: "Pasillo de las flores",
    lines: [
      ["Huevo (kilo)", "2", "48"],
      ["Aceite 1 L", "1", "42"],
    ],
    courier: "Moto 2",
  });

  const moto1 = await openTeamScreen(page, MODULE);
  const second = moto1.getByRole("listitem").filter({ hasText: "Calle Morelos 45" });
  await second.getByRole("button", { name: "Ya salí" }).click();
  await second.getByRole("button", { name: /Cobrar/ }).click();
  await payAsTeam(page);
  const again = await openTeamScreen(page, MODULE);
  await expect(async () => {
    await again.getByRole("button", { name: "Actualizar" }).click();
    await expect(again.getByRole("listitem").filter({ hasText: "Calle Morelos 45" })).toContainText(
      "Pagado con SALE",
      { timeout: 1000 },
    );
  }).toPass();
  await again
    .getByRole("listitem")
    .filter({ hasText: "Calle Morelos 45" })
    .getByRole("button", { name: "Entregado" })
    .click();
  await again
    .getByRole("listitem")
    .filter({ hasText: "Av. Juárez" })
    .getByRole("button", { name: "Ya salí" })
    .click();
  await expect(again.getByRole("listitem").filter({ hasText: "Av. Juárez" })).toContainText(
    "En camino",
  );
  await page.setViewportSize({ width: 412, height: 900 });
  await capture(page, "equipo");

  const owner = await openMerchantScreen(page, MODULE);
  await page.setViewportSize({ width: 1180, height: 900 });
  await expect(owner.getByText("Fonda La Güera")).toBeVisible();
  await capture(page, "comercio");
  await owner.getByRole("button", { name: "Nuevo pedido" }).click();
  await owner.getByLabel(/^Para/).fill("Sra. Carmen");
  await owner.getByLabel("Domicilio").fill("Privada Los Pinos 8");
  await owner.getByLabel("Nombre", { exact: true }).fill("Coca-Cola 600 ml");
  await owner.getByLabel("Nombre", { exact: true }).press("Tab");
  await owner.getByLabel("Cant.").fill("3");
  await capture(page, "nuevo");
  await owner.getByRole("button", { name: "Repartidores" }).click();
  await expect(owner.getByRole("heading", { name: "Moto 2" })).toBeVisible();
  await capture(page, "repartidores");
});
