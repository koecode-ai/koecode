Los agentes trabajan en el ordenador del motor. Déjalo encendido con KoeCode abierto o con el motor en marcha como servicio para seguir tus sesiones desde otro dispositivo.

## Vincular un móvil o una tableta

1. En el ordenador, abre **Ajustes › Motores**, entra en su motor (**Este equipo** en un Mac, **Motor de este equipo** en Windows y Linux) y pulsa **Vincular dispositivo**. Si el motor funciona sin la app, ejecuta `koecode pair`. Pulsa `c` para pedir a la terminal que copie el enlace. Si no puedes pegarlo, selecciona el enlace y cópialo a mano.
2. En el móvil o la tableta, abre **Ajustes › Motores › Añadir motor**.
3. Toca **Escanear QR** y apunta al código del motor o usa **Pegar enlace**. Si solo está disponible el túnel de **Desde cualquier red**, puedes hacerlo incluso con datos móviles. Ninguna de las dos opciones pide PIN.

Mientras se inicia el relé, puedes usar el PIN en tu red. El QR aparece cuando termina el intento. Si el relé no arranca, el código funciona en tu red y el dispositivo recibe la dirección remota cuando el relé esté disponible y siga conectado.

::: android
La primera vez, toca **Escanear código** o **Pegar el enlace** en la bienvenida. Si eliges un equipo de **En tu red** o pulsas **Escribir la dirección**, comprueba la huella y escribe el PIN. La última cifra lo envía. Después puedes probar la voz o pulsar **Saltar**. En la pantalla de avisos, pulsa **Siguiente**. Si Android te pide permiso, puedes aceptarlo o rechazarlo y seguir.
:::

::: mac
**Copiar el enlace** copia el enlace de vinculación.
:::

> **Ojo:** si no hay ninguna vía disponible, activa una en el ordenador del motor antes de abrir la ventana. Si el código caduca, pide otro.

::: mac
En el ordenador, abre **Ajustes › Motores › Este equipo › Dispositivos vinculados** para vincular o desvincular un dispositivo.
:::

::: desktop
En el ordenador, abre **Ajustes › Motores › Motor de este equipo › Dispositivos vinculados** para vincular o desvincular un dispositivo.
:::

::: ios
La primera vez, pulsa **Siguiente** en **Conecta desde cualquier sitio**. Si rechazas el permiso de red local, puedes vincular por internet cuando el motor tenga activo **Desde cualquier red**.

Pulsa **Escanear código** o **Pegar el enlace**. Confirma la vinculación solo si has abierto tú el enlace. Si falta el permiso de cámara, pulsa **Abrir Ajustes** o pega el enlace.

También puedes elegir un equipo de **En tu red** o pulsar **Escribir la dirección**. Si el puerto es distinto de 8765, añádelo tras la dirección con dos puntos. La vinculación empieza al escribir la sexta cifra del PIN que muestra el equipo.

Si ya usas un motor, **Añadir motor** te permite iniciar sesión con Pro o desvincular el actual. Antes de desvincularlo, confirma el nombre del motor.
:::

Para cambiar el nombre o el color, abre la ficha del motor en **Ajustes › Motores**. El cambio se verá en todos los dispositivos vinculados.

## Elegir cómo pueden llegar los dispositivos al motor

::: mac ios desktop
En **Ajustes › Motores**, elige el motor y busca **Conexiones que acepta**.
:::

::: android
En **Ajustes › Motores**, toca el motor y busca **Conexiones que acepta**. Para vincular otro, pulsa **Añadir motor…**. Puedes escanear el QR, pegar el enlace o elegir el motor en **En tu red**. Si no aparece, pulsa **Escribir la dirección**. Para estas dos últimas opciones, introduce las seis cifras que muestra el otro equipo.
:::

Los cambios afectan a todos los dispositivos vinculados. El interruptor indica lo que elegiste. Consulta el estado y el motivo para saber si ya funciona. Si pierdes la conexión al guardar, vuelve a comprobarlo cuando conectes.

- **Desde cualquier red** abre un túnel cifrado de extremo a extremo. Los dispositivos se comunican directamente cuando pueden. Si necesitan un relé, este solo ve metadatos. Por defecto, el motor espera a que abras la ventana de vinculación o haya un dispositivo vinculado.
- **Desde tu red** abre un puerto en todas las redes del ordenador, incluidas las VPN. Puedes consultar las direcciones que anuncia el motor y su tipo. En **Dirección alternativa** puedes añadir, cambiar o borrar una dirección para todos, por ejemplo un dominio. Al apagarlo, el motor deja de anunciar las direcciones y conserva la alternativa.

Para comprobar por dónde has conectado o añadir una dirección solo para tu dispositivo, consulta [Motores](koe-guide:engines).

Las páginas que te muestra el agente viajan por la misma conexión. El servidor puede seguir en localhost. Más en [Procesos del proyecto](koe-guide:processes).

## Cambiar el relé sin perder el acceso

En **Relé**, elige **KoeCode** o **Propio** con una URL HTTPS. Si el motor rechaza la URL, conserva el ajuste anterior. Un relé fijado al arrancar no se puede cambiar aquí. Apagar el túnel conserva el relé elegido y cambiar de relé conserva la posición del interruptor.

::: mac ios desktop
Para dejar de usar el relé, apaga **Desde cualquier red**. Si cambias de relé, los dispositivos conectados reciben la dirección nueva. Los demás tendrán que entrar una vez por tu red o vincularse otra vez.
:::

::: android
Antes de elegir **Ninguno**, activa **Desde tu red** y comprueba en la ficha del motor que tu dispositivo conecta por esa vía desde la red que vas a usar.

**Ninguno** apaga el túnel aunque **Desde cualquier red** siga activado. Con **Desde tu red** y **Ninguno** o **Propio**, el motor no usa servidores de KoeCode para conectar.
:::

> **Ojo:** si apagas también **Desde tu red**, solo podrás usar el motor desde su ordenador. Confirma solo si tienes acceso a ese equipo. Para recuperar el acceso, abre allí **Conexiones que acepta** y activa **Desde tu red** o **Desde cualquier red**. Sin la app, puedes abrir la vía directa con `koecode local-network on`.

**Cambiar la dirección remota** invalida la dirección anterior. Los dispositivos que no reciban la nueva tendrán que conectar directamente o volver a vincularse.

::: ios android
## Usar varios motores

Con [KoeCode Pro](koe-guide:account) puedes usar varios motores a la vez. Sin Pro se muestra el primero que vinculaste.

- **De qué motor es cada sesión:** cuando la lista tiene cosas de más de un motor, cada fila lleva el nombre del suyo.
- Toca un motor encima de la lista para filtrar sus sesiones y ver su estado. Toca **Todos** para volver a verlas juntas.
- **Si un motor se cae:** solo se quedan sin conexión sus sesiones; las de los demás siguen funcionando.
- **Todo va al motor de su sesión:** la voz, los permisos (también desde una notificación), Git, los archivos y lo que crees. Al crear una sesión eliges el motor.
- Para quitar uno, abre su ficha y toca **Desvincular**. Los demás siguen vinculados.
:::

::: mac desktop
## Conectar este equipo a otros motores

En **Ajustes › Motores › Añadir motor**, pulsa **Pegar** y confirma el motor. En el otro equipo, **Copiar** guarda en el portapapeles el mismo enlace que contiene el QR. No lo compartas con nadie más.

Si los dos equipos están en la misma red y **Desde tu red** está activo, pulsa **Vincular** junto al motor que aparece en **En tu red**. Si no aparece, pulsa **Escribir la dirección** y escribe su nombre o IP. Añade el puerto si es distinto de 8765. Escribe o pega el PIN de seis cifras. La última cifra lo envía. La ventana dura cinco minutos. Si caduca, pulsa **Nuevo código** en el equipo del motor.
:::

::: mac desktop
Con [KoeCode Pro](koe-guide:account) puedes usar varios motores a la vez. Sin Pro se muestra el motor de este equipo.

- **Lo que un motor puede hacer en este equipo:** sus agentes pueden copiar al portapapeles, enseñarte páginas en la pestaña **Web** de su sesión y abrir páginas web en tu navegador. Nada más.

## Usar las sesiones de varios motores en este equipo

Los proyectos y las sesiones de cada motor salen juntos en la barra lateral, agrupados por motor: primero el motor de este equipo (con el icono de un ordenador) y después los demás. Cada motor es una tarjeta con el punto de su estado; haz clic en ella para plegar o desplegar sus proyectos. Se queda así al volver a abrir la app. Plegada, la tarjeta muestra ![](sf:bell.badge.fill) cuando una de sus sesiones tiene la campana. Con un solo motor la barra lateral es la de siempre.

- **Como las de este equipo:** abre una sesión de otro motor y úsala igual, con el chat, **Escribe al agente**, los permisos y preguntas, la terminal del agente, la barra de estado, cancelar y la voz. Todo va a su motor.
- **Las pestañas del proyecto:** archivos, Git, plan, procesos, tareas y contexto muestran lo de su motor. No puedes mostrar sus archivos en el gestor de archivos de este equipo ni abrirlos con la app por defecto, porque están en el otro equipo.
- **Una terminal para ti:** la pestaña **Shell** abre una shell en el equipo del motor, en la carpeta de la sesión.
:::

::: mac
- **Sus servidores MCP:** la pestaña **MCP** no sale en las sesiones de otro motor. Edítalos en el equipo de ese motor.
:::

::: mac desktop
- **Sus páginas web:** las páginas que abre su agente salen en la pestaña **Web** de la sesión, también las del localhost del motor (un servidor de desarrollo de ese equipo), en casa o fuera. Un enlace al localhost del motor, en la terminal o en el chat, también se abre ahí; los demás enlaces se abren en tu navegador.
- **De qué motor es cada cosa:** con más de un motor, **Lo que te espera** y los avisos llevan el nombre del motor. Responder un permiso o una decisión lo hace en su motor.
- **Koe:** cada motor tiene el suyo. Están todos al pie de la lista de sesiones, primero el de este equipo, cada uno con el nombre de su motor y con **Pausar a Koe** y **Lo que hizo Koe** en su menú ![](sf:ellipsis).
- **Crear una sesión o un proyecto:** con más de un motor, esté conectado o no, **Nueva sesión** y **Nuevo proyecto** preguntan el **Motor**. Dentro de un proyecto, el botón ![](sf:plus) crea en su motor. En otro motor, la carpeta es una de ese equipo. Si eliges un motor sin conexión, el formulario no ofrece sus proyectos ni sus agentes: te dice por qué y qué hacer, y cuando el motor vuelve puedes seguir sin cerrarlo.
:::

::: ios
## Qué puedes hacer desde cada uno

| | iPhone | iPad |
|---|---|---|
| Hablar por voz | Sí | Sí |
| Chat y terminal del agente | Sí | Sí |
| Tareas | Sí (una columna cada vez) | Sí |
| Archivos y Git | Menú ![](sf:ellipsis.circle) del chat | Sí |
| Shell | No | Sí |
| Plan | Resumen en la pantalla del proyecto | Pestaña **Plan** |
| Procesos | Botón ![](sf:play.rectangle) de la pantalla del proyecto | Barra del proyecto |
| Contexto y base de conocimiento | Botón ![](sf:info.circle) del proyecto | Pestaña **Contexto** |
| Ver una web que abre el agente | Sí | Pestaña **Web** |
| Crear sesiones | Sí | Sí |
| Crear proyectos | Sí | Sí |
:::

::: ios android
## Pasar de una sesión a otra en el iPhone y Android

Desliza a los lados dentro de una sesión para recorrer todas las sesiones abiertas, aunque sean de otros proyectos. La más reciente queda a la derecha. Desliza el dedo hacia la derecha para volver a la anterior.

Cuando envías un mensaje por escrito o por voz, respondes a una pregunta o contestas a una solicitud de permiso en este teléfono, esa sesión pasa al extremo derecho. Si solo miras o pasas de largo, el orden se mantiene. Las sesiones en las que aún no has hecho nada desde este teléfono quedan a la izquierda, en el orden de **Activas**.
:::

## Pasar la voz de un dispositivo a otro

Con **Pasar la voz entre dispositivos** activado (lo está por defecto, en [Conversación](koe-guide:conversation)), activar la voz en un dispositivo la apaga en los demás. Así empiezas en el ordenador y sigues en el móvil al salir de casa sin que se oigan dos voces. Funciona entre los dispositivos conectados al mismo motor: el ordenador donde corre y los móviles y tabletas vinculados con él. El ajuste cuenta en el dispositivo donde activas la voz.

::: watch
## Apple Watch

La app del reloj es un mando de la voz que funciona a través del iPhone (no reproduce audio; si no conecta, abre la app del iPhone). Desde el reloj puedes:

- activar o apagar el **Modo voz**;
- silenciar el micro;
- **Cancelar** el trabajo y **Saltar** la lectura (en los relojes que lo admiten, también con el doble toque de dedos);
- **Limpiar** el contexto (te pide confirmación).

Desliza a los lados para pasar a la sesión abierta anterior o siguiente. Baja a la segunda pantalla para ver la lista de sesiones por proyecto y tocar la que quieras.
:::
