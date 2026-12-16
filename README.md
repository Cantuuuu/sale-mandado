# Mandado

Manda pedidos a domicilio con tus repartidores, ve que se entregaron y cóbralos en la puerta con CoDi.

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
- Domicilio, referencias, nombre o apodo y nota de cada pedido, que se borran 30 días después de cerrarlo
- Cada repartidor: el nombre de su QR y quién marcó cada paso, sin su nombre, mientras uses Mandado

Nunca guarda celulares, correos ni datos del banco. [Aviso de privacidad](internal/mandado/screens/privacidad.html), publicado en `/privacidad` del módulo.

## Lo que no hace (todavía)

- **Mapa o GPS del repartidor:** SALE no le da la ubicación a los módulos.
- **Avisarle al cliente:** SALE no manda avisos; el mensaje de «ya va en camino» lo mandas tú por WhatsApp.
- **Que el cliente pida o siga su pedido desde su celular:** falta que SALE permita compartir enlaces a la pantalla del cliente fuera del local.
- **Fiado:** se paga antes de salir (con el enlace) o en la entrega.

## Para desarrollarlo

Necesitas Docker, Go, Node y pnpm. Corre `make dev` y abre http://localhost:8780: ahí pagas con el banco simulado. Las pruebas: `make check`, `make test`, `make conforme`, `make e2e` y `make audit`. Las capturas de arriba salen de `make capturas`.

## Para publicarlo

En Google Cloud, como los demás módulos: copia `infra/produccion.env.example` como `infra/produccion.env`, llénalo y corre en Git Bash `make publicar`, luego `make registro DIRECCION=<la dirección que te dio>` con la llave de SALE, y `make secreto` con el secreto que te contestó.

## Licencia

[MIT](LICENSE).
