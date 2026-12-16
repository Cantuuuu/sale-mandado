# Tropiezos con la plantilla

Lo que costó trabajo al construir Mandado sobre `sale-modulo`, para que la plantilla lo resuelva o el siguiente módulo no tropiece igual.

- **`kit/e2e` no paga desde la pantalla del equipo.** Solo trae el pago del cliente. `e2e/repartidores.ts` agrega `payAsTeam` (Cobrar → «Enseñar QR de CoDi» → banco simulado) y `closeOutsideSale` («Cobrar fuera de SALE»).
- **No hay constante para `payment.closed_outside`.** El kit trae `sale.PaymentPaid`, pero el evento de efectivo hay que escribirlo a mano (`mandado.PaymentClosedOutside`).
- **Un segundo QR en las pruebas.** El SALE de desarrollo trae un solo QR de ejemplo. Para probar dos repartidores, `e2e/repartidores.ts` crea y renombra QRs con la API de comercio (`POST`/`PATCH /api/merchant/qrs`).
- **El marco no permite `confirm()`.** El sandbox lo bloquea en silencio, así que confirmar es un segundo toque que se reinicia solo.
- **`sale:ready` si la primera carga falla.** `attempt` de `sale.js` enseña el error, pero si `ready()` va después de cargar, SALE da la pantalla por rota. Hay que mandarlo en un `finally`.
- **SALE de desarrollo compartido.** Varios módulos en la misma computadora comparten el contenedor `sale` y el banco simulado, que aprueba el último cobro. `make sale` lo recrea solo con tu módulo. Para que convivan: `SALE_DEV_MODULES=uno=http://localhost:8782,otro=http://localhost:8792`, y avisarse antes de correr e2e de pago.
- **Capturas en Windows.** `capturas.spec.ts` necesita `MODULE_ID` en el ambiente para `docker compose exec`, y `make conforme` necesita `MSYS_NO_PATHCONV=1` en Git Bash.
- **Un QR para cliente y equipo.** Al renombrarlo conserva el campo `module`. Si lo vacías, el cliente deja de ver el catálogo.
- **Imágenes privadas en el marco.** Un `<img>` no manda el pase y la política del marco bloquea `data:`. El QR de Uber llega como filas de 1 y 0 junto con el detalle y la pantalla lo pinta en un lienzo.
