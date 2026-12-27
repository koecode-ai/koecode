En **Ajustes › Notificaciones** eliges de qué te avisa KoeCode y cómo suena.

## En el dispositivo que usas

::: mac ios android
**Notificaciones** dice si el sistema deja que KoeCode te avise. Si falta el permiso, pulsa **Permitir**. Si lo denegaste, **Ajustes del sistema…** te lleva a donde se cambia.
:::

::: desktop
En Windows, los avisos vienen permitidos. Si los desactivaste, pulsa **Ajustes del sistema…** para volver a activarlos. Linux no pide permiso.
:::

::: ios android
**Cuándo te llegan** dice si también recibes avisos con la app cerrada (**Siempre**) o solo **Con la app abierta**. Con la app cerrada necesitas [KoeCode Pro](koe-guide:account).
:::

::: mac ios desktop
- **Sonido si espera tu respuesta:** suena cuando algo te necesita, también si Koe te pregunta algo. De fábrica es **Campanilla**.
- **Sonido de los demás avisos:** para planes, mensajes de Koe y respuestas. De fábrica es **Suave**.

Al elegir un sonido lo oyes. **Ninguno** deja el aviso sin sonido.
:::

::: ios
Los avisos con la app cerrada usan los mismos sonidos.
:::

::: android
**Sonido si espera tu respuesta** suena cuando algo te necesita, y **Sonido de los demás avisos**, con planes, mensajes de Koe y respuestas. Tócalos para cambiarlos en los ajustes de Android. De fábrica son **Campanilla** y **Suave**. Si ya habías elegido otro en Android, se conserva.

Sin los servicios de Google Play, los avisos solo llegan con la app abierta.
:::

**Comprobar que te llegan** te manda una notificación de prueba al pulsar **Probar**.

::: mac desktop
**Comprobar en tus dispositivos** sale si hay dispositivos vinculados y el motor lo admite. **Probar** manda una prueba a cada uno. **Enviado** confirma el envío, aunque el aviso aún puede tardar en aparecer.
:::

## De qué te avisa

- **Cuando algo espera tu respuesta:** permisos, preguntas y sesiones o planes parados. Viene activado.
- **Cuando termina un plan:** para que lo revises y lo integres. Viene activado.
- **Cuando Koe te escribe:** lo que te va contando. Viene activado.
- **Cuando una sesión acaba de responder:** un aviso por cada respuesta, que pueden ser muchos. Viene desactivado.

Las preguntas de Koe llegan siempre. El motor guarda lo que elijas y lo comparte con tus dispositivos. Puedes cambiarlo aunque este dispositivo no tenga permiso para avisarte u otro motor necesite actualizarse.

El tono corto que suena en modo voz cuando termina otra sesión está en [Conversación](koe-guide:conversation).

## Cómo llegan los avisos

El motor decide cada aviso, igual para todos los agentes, y lo manda a todos tus dispositivos a la vez: ordenadores, móviles, tabletas y relojes. Te avisa cuando una sesión te pide un permiso, te hace una pregunta, se queda bloqueada (te dice por qué: se le acabó el uso, falta espacio…) o termina su turno, cuando un plan te necesita o termina, y cuando Koe te escala algo o te cuenta algo. Cada aviso llega una sola vez a cada dispositivo, y cuando ya no hace falta (lo contestas en cualquier sitio, la sesión sigue, el plan avanza) se retira de todos ellos.

Una sesión que lleva Koe (con su 🐾) avisa primero a Koe, y solo te llega si Koe te lo escala; los permisos te llegan siempre a ti. Mira [Koe por su cuenta](koe-guide:koe).

::: ios android
Con la app cerrada, los avisos llegan del motor como notificaciones push, a través del relé de KoeCode, que nunca ve lo que dicen.
:::

::: mac desktop
Mientras KoeCode está abierto, este equipo muestra los avisos del motor como notificaciones propias.
:::

## Contestar desde la notificación

::: mac ios
Sin abrir la app:

- un permiso: **Permitir** o **Rechazar**;
- una pregunta o una escalada de Koe con cuatro opciones o menos: la opción que quieras;
- algo que Koe te pide hacer: **Hecho**.

En un móvil, todo lo que contesta salvo **Rechazar** pide desbloquearlo. **Abrir**, o tocar el aviso, te lleva a lo que nombra: la sesión, el plan o el chat de Koe. Si la respuesta no llega al motor, te llega un aviso que lo dice, con **Abrir** para contestar en la app. Si ya lo había contestado otro dispositivo, no pasa nada.
:::

::: watch
Contesta un permiso desde la propia notificación con **Permitir** o **Rechazar**, sin abrir la app (en un teléfono, **Permitir** te pide desbloquearlo); **Abrir** te lleva a la sesión.
:::

::: android
Contesta desde la propia notificación, sin abrir la app: un permiso con **Permitir** o **Rechazar**; una pregunta sencilla o una escalada de Koe con pocas opciones, con la opción que quieras; algo que Koe te pide hacer, con **Hecho**. En un teléfono, **Permitir** y **Rechazar** funcionan sin desbloquearlo; lo demás te pide desbloquearlo. Si la respuesta no llega al motor, la notificación lo dice y vuelve a ofrecer sus botones; si ya lo había contestado otro dispositivo, no pasa nada. Tocar el aviso te lleva a lo que nombra, como la sesión o el plan.
:::

::: desktop
En Linux, si tu escritorio pone botones en las notificaciones, contestas sin abrir la app: **Permitir** o **Rechazar** un permiso, una de las opciones de una pregunta o de una escalada de Koe, o **Hecho**. Si no se puede contestar (sin conexión, o ya estaba contestado), otra notificación te lo dice. Pulsar la notificación abre lo que te avisa; sin botones, eso es lo único que hace.
:::
