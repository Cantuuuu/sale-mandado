# Mandado

Recibe pedidos pagados desde el QR de tu negocio y envíalos con tus repartidores o por Uber.

## Cómo compartir tu catálogo

En **Tu negocio**, marca tu ubicación, indica cuánto cobras de envío y hasta cuántos kilómetros entregas. Agrega los productos disponibles. En SALE Negocio abre **QR**, elige el de pedidos y activa Mandado para quien paga. Copia el enlace de ese QR y compártelo por WhatsApp.

| Tu pedido                          | Domicilio                            | Resumen                          |
| ---------------------------------- | ------------------------------------ | -------------------------------- |
| ![Catálogo](capturas/catalogo.png) | ![Domicilio](capturas/domicilio.png) | ![Resumen](capturas/resumen.png) |

El cliente acepta el aviso, marca su casa y escribe la calle y el número. SALE le muestra el cobro. Cuando confirma el pago, abre **Ver detalle** y elige un repartidor o escanea el QR de Uber desde el negocio. Uber toma como origen la ubicación de tu celular. Tú cubres cualquier diferencia con el envío fijo. Marca **Ya lo pedí en Uber** y después **Entregado** cuando confirmes la entrega.

![Detalle de un pedido en camino por Uber](capturas/detalle.png)

Las capturas usan datos de ejemplo y un mapa gris de prueba.

Es un módulo de [SALE](https://github.com/sale-mx/sale-modulo) para la tienda, la fonda o la farmacia que ya reparte a sus clientes de siempre. No es una app de entregas donde compiten negocios: es **tuyo**, con tus repartidores y tus clientes.

| Tu repartidor, en SALE Cobros                                        | Tú, en SALE Negocio                                                             |
| -------------------------------------------------------------------- | ------------------------------------------------------------------------------- |
| ![Sus entregas: salió, entregó y cobró.](capturas/equipo.png)        | ![Tus pedidos de hoy, con quién van y si ya se pagaron.](capturas/comercio.png) |
| ![Anota el pedido que te pidieron por WhatsApp.](capturas/nuevo.png) | ![Lo de hoy de cada repartidor.](capturas/repartidores.png)                     |

## Cómo funciona

1. **Un QR por repartidor.** En SALE Negocio crea un QR para cada uno («Moto 1», «Juan») y enciende Mandado para tu equipo en ese QR. Tu repartidor lo abre una vez en SALE Cobros y ya aparece en tu panel.
2. **Anotas el pedido.** Te lo piden por WhatsApp o por teléfono: escribes el domicilio, lo que lleva, el envío y con quién va. El total lo calcula el módulo.
3. **Tu repartidor lo lleva.** Ve solo sus entregas, con el domicilio y las referencias. Marca «Ya salí» y, en la puerta, «Cobrar»: SALE le enseña el QR de CoDi, lo manda al celular del cliente o le da un enlace que sirve 24 horas. Si le pagan en efectivo, lo cierra como «Cobrado fuera de SALE».
4. **Tú lo ves todo.** Qué falta por salir, qué va en camino, qué se entregó y qué ya se pagó. Puedes mandarlo con otro repartidor mientras no se entregue, cancelarlo mientras no esté entregado y pagado, y ver el corte del día de cada repartidor. Si un pedido cancelado ya estaba pagado, o le cobraron dos veces, el panel te avisa que devuelvas ese dinero.

Un pedido queda **pagado** solo cuando SALE lo comprueba; el efectivo aparece aparte. **Entregado** lo marca tu repartidor.

## Qué guarda

- Cada pedido: lo que lleva, su total, a qué repartidor va y si se entregó y se pagó, mientras uses Mandado
- Punto, domicilio, referencias, nombre o apodo y nota, que se borran 30 días después de cerrar el pedido. Los pedidos de clientes pendientes de pago se eliminan en la revisión por hora al superar un día.
- Ubicación del negocio, envío, radio y catálogo mientras uses Mandado.
- Cada repartidor: el nombre de su QR y quién marcó cada paso, sin su nombre, mientras uses Mandado

Nunca guarda celulares, correos ni datos del banco. [Aviso de privacidad](internal/mandado/screens/privacidad.html), publicado en `/privacidad` del módulo.

## Lo que no hace (todavía)

- **Mapa o GPS del repartidor:** SALE no le da la ubicación a los módulos.
- **Avisarle al cliente:** SALE no manda avisos; el mensaje de «ya va en camino» lo mandas tú por WhatsApp.
- **Fiado:** se paga antes de salir (con el enlace) o en la entrega.

## Para desarrollarlo

Necesitas Docker, Go, Node y pnpm. Corre `make dev` y abre http://localhost:8780: ahí pagas con el banco simulado. Las pruebas: `make check`, `make test`, `make conforme`, `make e2e` y `make audit`. Las capturas de arriba salen de `make capturas`.

## Para publicarlo

Copia `infra/produccion.env.example` como `infra/produccion.env` y llénalo. En Git Bash corre `make mapbox` y escribe la llave en el campo oculto. Se guarda en Secret Manager. Corre `make publicar` para que Cloud Run la reciba como `MAPBOX_TOKEN`. Repite ambos pasos para cambiarla.

La primera vez, sigue con `make registro DIRECCION=<la dirección que te dio>` y `make secreto`. Pide a SALE que revise la pantalla del cliente, los datos guardados y la conexión con Mapbox.

Antes de publicar, decide el límite de cuadros por tienda y revisa que tu plan permita servirlos desde Mandado. Las reglas generales de Mapbox exigen el logo y la atribución de texto para sus mapas. La pantalla actual muestra los créditos de texto. Falta acordar cómo incluir el logo y los enlaces de atribución dentro del marco de SALE. [Reglas de atribución de Mapbox](https://docs.mapbox.com/help/dive-deeper/attribution/).

## Licencia

[MIT](LICENSE).
