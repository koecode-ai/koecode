Busca lo que te pasa y prueba la solución de al lado.

## No me oye

| Si ves… | Haz esto |
|---|---|
| El micrófono en rojo y tachado | Lo has silenciado: tócalo. |
| El micrófono en rojo con una interrogación | Solo llega silencio. Suele estar silenciado fuera de la app: el coche, los auriculares, la tapa del portátil cerrada, o el dispositivo de entrada y el volumen del sistema. |
| Un aviso de que el micrófono está ocupado | Termina la llamada o cierra la app que lo está usando. |
| **Finalizar** en naranja | El agente está trabajando o hablando y el micro está en pausa. Espera al tono, o salta la lectura con el botón de saltar ![](sf:forward.fill). |

::: mac ios
El aviso dice «Otra app está usando el micrófono».

Tu voz se convierte en texto en el propio dispositivo. La primera vez que usas un idioma, el sistema descarga su reconocimiento: si la barra avisa de que falta, conéctate a internet y vuelve a activar la voz. Si dice que el dispositivo no puede reconocer ese idioma, elige otro en **Ajustes › Conversación**.
:::

::: desktop
El aviso dice «El micrófono está ocupado». Si ves «No se encuentra ningún micrófono», conecta uno y vuelve a probar. Si la barra te pide el reconocedor de voz o una voz, pulsa **Descargar** (también en **Ajustes › Conversación**).
:::

> **Ojo:** la primera vez, comprueba que KoeCode puede usar el micrófono.

::: mac ios
El permiso está en los ajustes del sistema. Si lo denegaste, la app te ofrece abrirlos.
:::

::: android
El permiso está en los ajustes de Android para la app.
:::

::: desktop
Linux y Windows no lo piden por app: KoeCode usa el dispositivo de entrada del sistema.
:::

## Me corta antes de terminar, o tarda mucho en enviar

Ajusta **Ajustes › Conversación › Enviar tras un silencio de**: más alto si haces pausas largas al pensar, más bajo si quieres respuestas rápidas.

## No entiende mi idioma

En **Ajustes › Conversación**, mira que **Idioma** sea el que hablas. En **Comprobar que te entiende**, pulsa **Probar…**: KoeCode repite lo que ha entendido y, si falta tu idioma, te dice qué descargar.

## No lee las respuestas

- Mira si el altavoz de la barra está silenciado (en modo voz).
- Revisa el volumen del dispositivo y la voz elegida en **Ajustes › Conversación**.
- Solo se lee la sesión abierta: si termina otra, suena un tono corto.

## La voz se apaga sola

- Has activado la voz en otro dispositivo que tiene activado **Pasar la voz entre dispositivos**.
- Se han desconectado los auriculares Bluetooth y está activado **Apagar al desconectar los auriculares**.

Los dos ajustes están en [Conversación](koe-guide:conversation).

::: ios android
Bloquear el móvil o cambiar de app no la apaga: la voz sigue con la pantalla bloqueada o la app en segundo plano.
:::

## No puedo elegir un agente o no arranca

Cuando el motor no puede usar un agente, no lo ofrece para sesiones nuevas y sus sesiones no arrancan; el mensaje dice por qué y qué hacer.

- **«No se encontró el comando … de …»:** el agente no está instalado en el ordenador del motor, o su carpeta no está en el PATH de tu terminal ni es la que usa su instalador oficial. Instálalo, o añade su carpeta al PATH, y vuelve a intentarlo.
- **«… es demasiado antiguo» o «No se pudo leer la versión de …»:** KoeCode necesita una versión más reciente de ese agente (Claude Code 2.1.335 o posterior). Actualízalo con el comando que da el mensaje, como `claude update`, en el ordenador del motor.

## El agente está parado

Mira la vista **Lo que te espera**: dice qué espera cada sesión.

- **Pide permiso:** responde con los botones de su tarjeta en el chat (las opciones del agente, como **Permitir**, **Siempre** o **Rechazar**), en la terminal o, con la voz activa, diciendo «permitir», «siempre» o «cancelar».
- **Te pregunta algo:** elige una opción en el chat o contesta en la terminal.
- **Mensaje de otra sesión pendiente de aprobar:** apruébalo en la terminal de esa sesión (página [Mensajes entre sesiones](koe-guide:messaging)).
- **Un plan dice Necesita atención:** algún paso está parado esperando a su dueño. Respóndelo en la pestaña **Plan**, o hablando con una sesión del proyecto o con Koe.

## El motor no conecta

Cuando no hay ningún motor conectado, la app lo dice y qué comprobar. **Reintentar** lo vuelve a intentar.

- El dispositivo tiene red: wifi o datos móviles.
- El motor está en marcha en su equipo (KoeCode abierto, o `koecode serve`), y el equipo está despierto.
- **Un motor solo en Windows** está en marcha mientras tienes la sesión iniciada en ese equipo: arranca al iniciarla.
- En el ordenador del motor, abre **Ajustes › Motores**, elige el motor de este equipo y mira **Conexiones que acepta**.
- Si usas **Desde cualquier red**, comprueba que el ordenador tiene Internet y que el túnel está en marcha. Con **Ninguno** como relé, el túnel está apagado aunque el interruptor esté activado.
- Si usas **Desde tu red**, comprueba que está activado y que el cortafuegos permite la conexión. Si usas una VPN, comprueba que está activa en ambos equipos.
- **«Ya no reconoce este equipo» o «Hay que volver a vincular este motor»:** vincúlalo otra vez (página [Móviles y otros dispositivos](koe-guide:devices)).
- **«Este motor necesita actualizarse»:** el motor tiene una versión anterior, con la que las apps ya no conectan. Actualiza KoeCode en el equipo del motor.
- **Con varios motores:** el que no conecta sale marcado; tócalo para ver por qué y qué hacer, y pulsa **Reintentar**. Las sesiones de los demás siguen funcionando.

::: android
Deslizar hacia abajo la lista de sesiones también lo vuelve a intentar.
:::

::: mac desktop
## El motor de este equipo no arranca

«Sin conexión con el motor» o «El motor no ha podido arrancar»: abre **Ajustes › Motores**, entra en el motor del equipo (**Este equipo** en un Mac, **Motor de este equipo** en Windows y Linux) y pulsa **Reiniciar el motor…** para volver a intentarlo.

## Se ha perdido la conexión con otro motor

Lo que ya se había cargado queda en modo de solo lectura. Puedes dejar mensajes en cola. Las sesiones de los demás motores siguen funcionando.

- Un arco gris alrededor del avatar indica que la app intenta conectar. Si falla, aparece un anillo rojo que se mantiene durante los reintentos.
- Pulsa el avatar para abrir el aviso. Sigue sus indicaciones o pulsa **Detalles del motor** para abrir la ficha de ese motor en **Ajustes › Motores**.
:::

## La vista previa no carga

Cuando una página del ordenador del motor no se puede ver en este dispositivo, la vista previa dice por qué en lugar de la página:

- **Actualiza el motor:** la versión del motor no puede mostrar sus páginas de localhost en otros dispositivos. Actualiza KoeCode en el equipo del motor.
- **Puerto no servido:** no escucha ningún servidor tuyo en ese puerto del ordenador del motor, o es un puerto que el motor nunca sirve (por debajo de 1024, suyo o de otro usuario). Arranca el servidor, o pídeselo al agente, déjalo en localhost y vuelve a cargar la página.
- **Demasiadas conexiones:** la página abrió a la vez más conexiones de las que admite el motor. Vuelve a cargarla dentro de un momento.
- **Motor sin conexión:** este dispositivo no está conectado ahora al motor. Cuando se reconecte (mira «El motor no conecta», arriba), vuelve a cargar la página.
- **El agente dice que la app no puede enseñar el localhost del motor:** el KoeCode de este dispositivo es demasiado antiguo. Actualiza la app.

::: ios
- **Puerto ocupado:** otra app de este dispositivo usa el mismo puerto. Cierra esa app, o pide al agente que arranque el servidor en otro puerto.
:::

::: mac
- **Las páginas https no se pueden ver:** el servidor de otro motor que solo sirve por https no se puede ver aquí. Pide al agente que lo sirva por http, en localhost.
:::

::: android
- **No disponible en este dispositivo:** el Android System WebView de este dispositivo es demasiado antiguo. Actualízalo y vuelve a abrir la página.
:::

## No me llegan las notificaciones

- En **Ajustes › Notificaciones**, mira si arriba dice que falta el permiso: el botón te lleva a donde se cambia.
- Comprueba que esté activado el aviso que buscas y pulsa **Probar** para recibir una notificación de prueba. Cada opción está en [Notificaciones](koe-guide:notifications). Para cambiar los interruptores hace falta un motor conectado.
- Una sesión que lleva Koe (con su 🐾) avisa primero a Koe: solo te enteras si Koe te la escala.

## Falta algo que cuenta esta guía

- Actualiza KoeCode en el equipo del motor y en el dispositivo que estés usando. Cómo se hace y qué versión tienes: [Ayuda y acerca de](koe-guide:help).
- Si una página dice «Esta página no está disponible en este momento.», tu versión no la trae: actualiza la app.

## He cambiado el contexto del proyecto y el agente no lo sabe

El contexto se aplica cuando una sesión arranca: cierra la sesión y vuelve a abrirla.
