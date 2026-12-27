Cada sesión tiene a la izquierda una barra vertical de pestañas con iconos (con ratón, al pasar por encima ves su nombre). Un móvil muestra solo la conversación, con los mismos sitios en su barra superior y su menú.

## Al volver a abrir KoeCode

En **Ajustes › General** eliges si KoeCode vuelve a abrir tus sesiones y cuándo arrancan sus agentes. Lo cuenta [General](koe-guide:general).

## Las pestañas

| Pestaña | Para qué |
|---|---|
| ![](sf:sparkles) **Agente** | La conversación con el agente, como terminal o como chat. |
| ![](sf:folder) **Archivos** | Explorador y editor de los archivos de la sesión. |
| ![](sf:checklist) **Tareas** | El tablero de tareas del proyecto. |
| ![](sf:apple.terminal) **Shell** | Una terminal normal en la carpeta de la sesión, para tus comandos. |
| ![](sf:arrow.triangle.branch) **Git** | Los cambios del repositorio, si la carpeta es un repositorio. |
| ![](sf:globe) **Web** | Cuando el agente te abre una página, también una del localhost del motor (página [Procesos del proyecto](koe-guide:processes)): atrás, adelante, recargar, **Abrir en el navegador** y cerrarla. |

Si la sesión es de un proyecto, tras una línea aparecen las pestañas del proyecto, iguales en todas sus sesiones:

| Pestaña | Para qué |
|---|---|
| ![](sf:point.3.connected.trianglepath.dotted) **Plan** | Los planes del proyecto (página [Planes y Koe](koe-guide:plans)). |
| **Sesiones** | Las sesiones del proyecto con su estado, la principal primero. |
| ![](sf:text.book.closed) **Contexto** | El contexto y la [Base de conocimiento](koe-guide:knowledge) del proyecto. |
| ![](sf:puzzlepiece.extension) **MCP** | Los [Servidores MCP](koe-guide:mcp) del proyecto. |

Koe no tiene proyecto: en su lugar lleva la pestaña **Conocimiento** (libros), con la base de conocimiento global.

Cada una lleva arriba su icono, su nombre y un botón ![](sf:questionmark.circle) **?** que abre su página de esta guía.

> **Consejo:** en un ordenador, el **?** del pie de la barra de pestañas abre esta guía.

## Adjuntar imágenes en el chat

::: mac
Pega una captura, una imagen o un archivo de imagen con **⌘V** en el campo del chat. También puedes arrastrarlo al campo.
:::

::: ios
Toca el clip del campo del chat y elige **Fotos** o **Archivos**. En el iPad también puedes arrastrar una imagen al campo, usar **Pegar** o pulsar **⌘V**, incluso si la copiaste en otro dispositivo con el portapapeles universal.
:::

::: desktop
En Windows y Linux, pega una captura, una imagen o un archivo de imagen con **Ctrl+V** en el campo del chat. También puedes arrastrar el archivo al campo.
:::

::: android
En Android, toca el clip junto al campo y elige **Fotos** o **Archivos**. También puedes pegar una imagen o insertarla desde el teclado.
:::

Abre una miniatura para revisar la imagen antes de enviarla. Puedes cerrar el visor sin cambiar el borrador o pulsar **Quitar del mensaje** para retirar solo esa imagen. También puedes usar la cruz de la miniatura.

Puedes enviar hasta 16 imágenes con o sin texto. Si cambias de sesión, las imágenes se quedan en el borrador.

Toca una imagen de la conversación para ampliarla. El motor conserva las imágenes durante siete días.

## Pegar imágenes en la terminal de otro ordenador

Si la sesión se ejecuta en otro ordenador, KoeCode envía la imagen a su motor, que la guarda allí y pega su ruta en la terminal. No pulsa Intro: puedes seguir escribiendo el mensaje.

::: mac
En la terminal del agente, pega con **⌘V** o **Ctrl+V**. En la pestaña **Shell**, con **⌘V**.
:::

::: ios
Usa **Pegar** en el menú de la terminal o pulsa **⌘V**. En la terminal del agente también vale **Ctrl+V**.
:::

::: desktop
En la terminal del agente, pega con **Ctrl+V** o **Ctrl+Shift+V**. En la pestaña **Shell**, con **Ctrl+Shift+V**. También puedes usar **Pegar** en el menú contextual.
:::

::: android
En la terminal del agente, mantén pulsado y elige **Pegar**, o pulsa **Ctrl** y después **V**.
:::

Si has copiado texto con una imagen, se pega el texto. Si la imagen no llega, KoeCode te avisa y descarta lo que hayas escrito o pegado detrás.

## Cambiar entre terminal y chat

La pestaña **Agente** muestra la conversación como la terminal del propio agente o como una vista de chat, más cómoda de leer.

::: mac desktop
Cambia con el botón que va junto al título de la sesión. Su icono muestra a dónde vas, no dónde estás: en el chat, el símbolo de la terminal **›_** (**Ver terminal**); en la terminal, la burbuja del chat ![](sf:bubble.left) (**Ver chat**). Va unido a **Limpiar contexto** ![](sf:arrow.counterclockwise). Solo sale con el agente en el panel activo.

El título tiene dos partes, y cada una abre sus acciones debajo. El proyecto abre **Nueva sesión** en ese proyecto y las opciones del proyecto en la lista: renombrarlo, su color, su icono, su agente, su carpeta y eliminarlo. El nombre de la sesión abre **Llévala tú, Koe** o **La llevo yo**, **Duplicar sesión**, **Cerrar sesión** con su atajo y **Limpiar contexto**, entre otras opciones: es el mismo menú que el de la sesión en la lista. Koe y las sesiones sin proyecto solo tienen su nombre. Para ir a otra sesión o a otro proyecto, usa la lista.
:::

::: ios
En el iPad, la cabecera es la de un ordenador. El botón junto al título muestra a dónde vas: en el chat, **›_** (**Ver terminal**); en la terminal, la burbuja ![](sf:bubble.left) (**Ver chat**). Va unido a **Limpiar contexto** ![](sf:arrow.counterclockwise). Solo sale con el agente en el panel activo.

El título tiene dos partes, y cada una abre sus acciones debajo. El proyecto abre **Nueva sesión** en ese proyecto. El nombre de la sesión abre el mismo menú que la sesión en la lista, con **Cerrar sesión** y **Limpiar contexto**. Koe y las sesiones sin proyecto solo tienen su nombre.
:::

::: ios android watch
En un móvil, cambia con el botón de chat ![](sf:bubble.left.and.bubble.right) / terminal ![](sf:apple.terminal) de su barra de herramientas; a su lado están **Limpiar contexto** y **Cerrar sesión**.
:::

- La vista con la que se abren las sesiones en este dispositivo se elige en [General](koe-guide:general). Lo que elijas dentro de cada sesión tiene prioridad.
- Cada sesión nueva de OpenCode empieza su propia conversación, incluso en la misma carpeta. Al reabrir la sesión vuelves a esa conversación. KoeCode oculta la barra de pestañas. Si usas `/new` o eliges otra conversación con `/sessions`, el chat pasa a esa conversación cuando envías allí el primer mensaje desde la terminal.
- Si el agente no tiene terminal propia (como ocurre con algunos agentes ACP), la sesión se usa siempre desde el chat. En un ordenador o en una tableta, el botón de la terminal sale desactivado y te dice por qué; en un móvil, ves **Solo chat** en lugar del botón.
- En la terminal escribes como en cualquier Claude Code, también desde un móvil.
- La terminal de una sesión se ve en un solo dispositivo a la vez: en el último que la pidió. La pide pulsar **Terminal**, y también abrir la sesión en un dispositivo que la muestra en la terminal, aunque la tenga otro. El dispositivo que la pierde vuelve al chat de la sesión; si dejas una sesión en el chat, volver a ella no se la lleva. Cambiar a la vista previa o a los ficheros y volver al agente no la mueve, ni una reconexión. La terminal de un proceso o de la Shell muestra en su lugar **Abierta en** y el nombre del dispositivo, con **Abrir aquí**. Las terminales de sesiones distintas no se afectan.
- En el chat, cada subagente que lanza el agente sale como una tarjeta con lo que hace, si sigue trabajando, la herramienta que usa y cuántas lleva. Las herramientas de los subagentes no aparecen una a una.
- El menú contextual de un mensaje tiene **Copiar**, o **Copiar selección** si has seleccionado una parte.

## El hilo de trabajo del chat

El chat enseña lo que de verdad hace el agente, igual con todos los agentes en modo chat (Claude Code, Codex, Koe y los agentes ACP). Lo que escribes conserva su burbuja a la derecha. El texto del agente va sin burbuja: en un ordenador o en una tableta, en una columna centrada, y en un móvil, a todo el ancho.

Los pasos seguidos del agente aparecen en una tarjeta. Cada fila sigue visible al abrir o cerrar sus detalles. Tus mensajes y el texto del agente quedan fuera.

A partir de los 10 segundos, el paso muestra cuánto lleva en marcha. El tiempo desaparece al terminar. El icono de la izquierda es azul mientras trabaja, verde si termina bien y rojo si falla. El pulso se detiene si reduces el movimiento. Cada agente muestra sus propios nombres de herramienta. Los agentes ACP muestran el título de la acción. El lector de pantalla anuncia la acción en tu idioma y el estado.

- **Las lecturas y búsquedas** seguidas son un solo paso, como «Read 3 archivos · Grep recetas». Se abre con la lista de archivos, con sus líneas, y de búsquedas.
- **Ediciones**. «Edit nombre +N −M» indica las líneas añadidas en verde y las eliminadas en rojo. Claude Code usa «Write» para crear un archivo. Al desplegar el paso ves el cambio y su ruta. Mientras el icono está azul aún no hay detalle. Un aviso indica si solo se muestra el principio.
- **Órdenes**. Si la orden ocupa varias líneas o no se ve entera en la cabecera, al abrirla la ves completa. Si cabe entera, solo se despliega cuando hay salida y muestra esa salida. Si falla, el motivo sigue en rojo al plegarla. «Salió con 1» indica un código de error. Si no hay un código distinto de cero, verás la señal o un aviso de fallo. Si hay salida, la orden fallida empieza abierta. De una salida larga ves las últimas 40 líneas.
- **Pensando…** sustituye a **Trabajando** mientras el agente piensa. El reloj sigue contando desde el inicio del turno. El contenido del pensamiento no se muestra ni se lee en voz alta.
- Pulsa el **nombre subrayado** en la fila, encima del cambio o en las lecturas para abrir el archivo en **Archivos**, en la línea indicada si la hay. Pulsa el resto de la fila con flecha para alternar el detalle. Son acciones independientes también con teclado. Los demás detalles empiezan cerrados.
- **Trabajando · 1 min 4 s** aparece al pie de la tarjeta activa, o por separado si el agente acaba de escribir. Desaparece al pedir permiso o terminar.
- Tras el último mensaje solo queda la hora del turno, por ejemplo «9:33–9:37 · 4 min · 9 pasos», sin resumen de archivos.
- Bajo tu burbuja solo sale algo cuando hay algo que decir: **En cola**, **No enviado** con **Reintentar**, o **Cancelado**.
- Una sesión de antes, o un agente que da menos datos, enseña lo que hay: un paso sin sus detalles simplemente no se abre.

**El plan del agente** sale en una barra encima de la barra del chat, nunca en el hilo: «Plan», su progreso, «2 de 5» y el paso en curso. Tócala para ver todos los pasos: hechos con una ✓ verde, en curso con un spinner, pendientes con un círculo vacío y **Prioridad alta** en naranja. Cambia en su sitio según avanza el agente y se va al acabar el turno. Con Claude Code es su lista de tareas.

::: ios
En el iPhone, el plan es una tarjeta flotante encima de la barra de voz.
:::

**Un permiso** sale en el hilo, donde va su paso, como una tarjeta con el borde naranja: «¿Ejecutar esta orden?» con la orden, el cambio de una edición, o **Permiso requerido** con la herramienta. Sus botones son las opciones del agente, en su orden y con sus nombres, como **Permitir una vez**, **Permitir siempre** o **Rechazar**; si el agente no les pone nombre, son **Permitir**, **Siempre** (cuando el agente lo admite) y **Rechazar**. La primera va rellena y la de rechazar, en rojo. Si llega con el chat subido, el chat baja hasta él. Con el modo voz, decir «permitir», «siempre» o «denegar» lo contesta. Una vez contestado, queda como paso con la opción elegida en gris al final. En la terminal del agente, un permiso se contesta como siempre.

::: mac ios
Cuando lo contestas con la voz, la tarjeta resalta un momento la opción que elegiste antes de mandarla.
:::

## Aprobar el plan del agente

Si un agente que no es Claude Code trabaja en modo plan, solo planifica. Cuando termina y la sesión está quieta, el chat muestra la tarjeta **Modo plan**:

1. Lee el plan que propone el agente.
2. Pulsa **Aprobar el plan y continuar**. La sesión vuelve al modo por defecto del agente y este lleva a cabo el plan en la misma conversación.

- Si el motor no puede cambiar el modo, su motivo aparece en el chat.
- Claude Code pide la aprobación en su terminal, y Koe no usa el modo plan: con ellos no sale la tarjeta.

## Ver el consumo

La barra de estado de la sesión muestra el uso de la suscripción del agente de la sesión, nunca el de otro (su icono, el porcentaje de la ventana que lo limita y cuánto falta para que se renueve; ámbar cerca del límite y rojo agotado) y el contexto usado, con una barra verde, ámbar o roja según lo juzgue el motor. Haz clic o toca para ver el detalle: tokens de entrada y salida, contexto, coste, modelo, cuándo se renueva cada ventana, la cuenta y hace cuánto se comprobó; al abrirlo, el motor vuelve a preguntar al agente si sus cifras son antiguas.

::: ios
En el iPhone está en el menú ![](sf:ellipsis.circle) › **Uso de tokens**.
:::

- Solo sale lo que el agente informa.
- En Antigravity, mientras haya una sesión abierta, verás el porcentaje consumido y la fecha de renovación del límite semanal de cada grupo de modelos que lo indique. Si cambias de cuenta fuera de KoeCode, el cambio se reflejará en la siguiente consulta.
- En GitHub Copilot verás el porcentaje consumido del cupo mensual y cuándo se renueva. Solo aparece si la CLI indica un límite, un porcentaje y una fecha de renovación.
- Al 90 % de una ventana, o cuando el motor avisa, la línea se destaca.
- **Ver el uso completo** (el `/usage` de Claude) solo aparece en sesiones de Claude Code.

::: mac desktop
> **Consejo:** el **Esfuerzo** con el que empieza cada agente que lo admite se elige en **Ajustes › Agentes**.
:::

## Qué está haciendo la sesión

La lista, la barra de estado y **Lo que te espera** dicen qué hace cada sesión, tal como lo ve el motor: trabajando, en reposo, **Esperando permiso**, **Esperando tu respuesta** (una pregunta del agente) o **Bloqueada**. Un bloqueo lleva su motivo cuando el motor lo sabe con certeza, por ejemplo «Bloqueada: sin créditos o límite de uso · disponible de nuevo: 18:00»; un diálogo de arranque del propio agente, como confiar en una carpeta, se responde en su terminal. **Lo que te espera** pone arriba lo más reciente.

- **Esperando a sus trabajos en segundo plano**: el agente terminó su turno pero dejó algo suyo en marcha (unas pruebas, una compilación, un subagente) y seguirá solo cuando acabe. El punto sigue azul, como al trabajar, y el fin del turno no te avisa ni a ti ni a Koe hasta que de verdad termine. Mientras, puedes escribirle.
- Cuando el modo automático del agente bloquea una herramienta, el chat muestra ese paso como **Bloqueado por el modo automático del agente** con el motivo que dio, para que un bloqueo nunca pase en silencio.

## Escribir al agente

Abajo del todo está la barra del chat, a todo el ancho y en todas las pestañas. En medio lleva el campo **Escribe al agente**, también fuera del chat, para escribirle desde cualquier pestaña. Lo que escribes sale en el chat. Sobre el terminal del agente no hay campo: ahí escribes en el propio terminal, y la barra deja solo parar y la onda. El campo crece hasta seis líneas y luego se desplaza. Mientras el agente trabaja, a la izquierda aparece el botón de parar ![](sf:stop.fill), y puedes seguir escribiéndole.

::: mac desktop
En cuanto escribes, aparece dentro del campo, a su derecha, la flecha ![](sf:arrow.up) para enviar. A la derecha de la barra está la onda ![](sf:waveform), para [hablar](koe-guide:voice).
:::

::: ios android
A la derecha de la barra está la onda ![](sf:waveform), para [hablar](koe-guide:voice). En cuanto escribes, la flecha ![](sf:arrow.up) para enviar ocupa su lugar, y la onda vuelve cuando vacías el campo.
:::

::: ios
- En el iPad la barra está abajo del todo, y el primer deslizamiento desde el borde inferior de la pantalla es de la app: para ir a la pantalla de inicio, desliza otra vez.
:::

::: mac ios
- Con un teclado físico, **Return** envía; **⇧Return** o **⌥Return** salta de línea.
:::

::: android
- Con un teclado físico, **Intro** envía; **Mayús+Intro** o **Alt+Intro** salta de línea.
:::

::: ios android
- Con el teclado de la pantalla, Return salta de línea y envías con la flecha.
:::

::: desktop
- **Intro** envía; **Mayús+Intro** salta de línea.
:::

- Cada sesión guarda lo que tenías escrito al cambiar a otra. En modo voz puedes seguir escribiendo en el chat del ordenador. En el móvil y la tableta el borrador vuelve al terminar.
- Sin conexión con el motor puedes enviar igual: el mensaje sale en el chat marcado **En cola** y se envía en cuanto vuelve. Si pasan más de dos minutos, queda como **No enviado**.

::: mac
En el Mac, una sesión de otro motor sin conexión muestra su aviso en lugar del chat, y la barra espera a que vuelva.
:::

## Ver varias pestañas a la vez

En un ordenador o en una tableta, una sesión puede mostrar varias pestañas a la vez, cada una en su panel. Cada sesión recuerda su disposición.

::: mac ios
Divide la sesión como quieras, en dos, en tres o en cuatro paneles, a cualquier lado de cualquier panel. Cada pestaña está en un solo panel a la vez.

- **El panel activo** lleva un marco fino del color de acento, por dentro y en sus cuatro lados, cuando hay dos paneles o más. Haz clic o toca en cualquier sitio de un panel para que pase a ser el activo, también dentro de la terminal, de una página o del campo del chat.
- **Una pestaña de la barra se abre en el panel activo.** Si ya está en otro panel, ese panel pasa a ser el activo. La barra marca la pestaña del panel activo, y con el color de acento las de los demás paneles. Lo que abre la app sola, como Git desde la rama o un archivo que abre el agente, también va al panel activo.

| Quiero… | Cómo |
|---|---|
| Dividir un panel | Hazlo activo y abre el menú de una pestaña (clic derecho; en el iPad, mantenla pulsada): **Dividir a la izquierda**, **Dividir a la derecha**, **Dividir arriba** o **Dividir abajo** la abre en un panel nuevo a ese lado. Una opción sale desactivada si no cambiaría nada o si no cabe |
| Abrir una pestaña a todo un lado | Con dos paneles o más, arrástrala hasta el borde exterior del contenido, o abre su menú y elige **Toda la ventana** y el lado: **Dividir a la izquierda**, **Dividir a la derecha**, **Dividir arriba** o **Dividir abajo**. El panel nuevo ocupa ese lado entero, con la mitad del sitio, y los demás se reparten la otra mitad |
| Cerrar un panel | **Cerrar panel** ![](sf:xmark) en la isla de arriba, o en el menú de una pestaña que se ve; su sitio pasa al panel de al lado. En la Shell y en la Web, su ![](sf:xmark) cierra también el panel |
| Abrir una pestaña al lado | **⌘+clic** en ella la abre a la derecha del panel activo; sobre una pestaña que se ve en otro panel, cierra ese panel |
| Cambiar el tamaño | Arrastra la línea que separa dos paneles: solo cambian esos dos, y cada panel tiene un tamaño mínimo |
| Usar el teclado | ⌥⌘ y una flecha pasa a otro panel; ⌃⌥⌘→ y ⌃⌥⌘↓ dividen; ⌥⌘W cierra el panel activo (página [Atajos y frases útiles](koe-guide:shortcuts)) |

- **La isla de arriba**, junto al título, tiene los botones del panel activo, sea cual sea. Con dos paneles o más empieza con el icono en gris de su pestaña, que solo dice cuál es (no es un botón), y desde ella cierras cualquier panel. Con el agente, el botón de terminal o chat, **Limpiar contexto** y **Cerrar panel**; con Archivos, Git, Tareas y las demás, **Cerrar panel**. Con un solo panel no hay icono ni **Cerrar panel**: el último panel no se cierra.
- **Con la Shell o la Web en el panel activo hay una sola** ![](sf:xmark). En la Shell, **Cerrar terminal** te pregunta antes, cierra la shell en el motor y cierra su panel; si era el único, el agente ocupa su sitio. En la Web, **Cerrar la página** la cierra junto con su panel. Atrás, adelante, recargar y **Abrir en el navegador** siguen en la barra de la página.
- Si la ventana se queda pequeña para todos los paneles, solo ves el panel activo, a tamaño completo, y la barra de pestañas sigue abriendo en él. Cuando vuelve a haber sitio, los paneles vuelven como estaban, sin que hagas nada.
- Con VoiceOver, la línea entre dos paneles dice qué paneles separa y cuánto ocupa el primero, y se ajusta de 5 en 5 %.
:::

::: mac
Quitar la Shell de la pantalla, cambiándola por otra pestaña, no la para: sigue en marcha hasta que la cierras con **Cerrar terminal**.
:::

::: mac ios
Para colocar una pestaña, arrástrala sobre el contenido: con el ratón o el trackpad, haz clic en ella y arrastra; en el iPad, con el dedo, mantenla pulsada y muévela (si no la mueves, se abre su menú). Los cuatro bordes de cualquier panel la abren en un panel nuevo a ese lado, y el centro la pone en lugar de lo que muestra ese panel. Con dos paneles o más, pegada al borde exterior de todos ellos se abre a todo ese lado. Antes de soltar, un rectángulo del color de acento enseña el sitio que ocupará. Un borde donde no cabe no se ofrece.
:::

::: desktop
Divide la sesión como quieras, en dos, en tres o en cuatro paneles, a cualquier lado de cualquier panel. Cada pestaña está en un solo panel a la vez.

- **El panel activo** lleva un marco fino del color de acento, cuando hay dos paneles o más. Haz clic en cualquier sitio de un panel para que pase a ser el activo, también dentro de la terminal, de una página o del campo del chat.
- **Una pestaña de la barra se abre en el panel activo.** Si ya está en otro panel, ese panel pasa a ser el activo. La barra marca la pestaña del panel activo, y con el color de acento las de los demás paneles. Lo que abre la app sola, como Git desde la rama o un archivo que abre el agente, también va al panel activo.

| Quiero… | Cómo |
|---|---|
| Dividir un panel | Hazlo activo y abre el menú de una pestaña (clic derecho, Shift+F10 o la tecla Menú): **Dividir a la izquierda**, **Dividir a la derecha**, **Dividir arriba** o **Dividir abajo** la abre en un panel nuevo a ese lado. Una opción sale desactivada si no cambiaría nada o si no cabe |
| Abrir una pestaña a todo un lado | Con dos paneles o más, arrástrala hasta el borde exterior del contenido, o abre su menú y elige **Toda la ventana** y el lado: **Dividir a la izquierda**, **Dividir a la derecha**, **Dividir arriba** o **Dividir abajo**. El panel nuevo ocupa ese lado entero, con la mitad del sitio, y los demás se reparten la otra mitad |
| Colocar una pestaña donde quiera | Arrástrala sobre el contenido: los cuatro bordes de cualquier panel la abren en un panel nuevo a ese lado, y el centro la pone en lugar de lo que muestra ese panel. Con dos paneles o más, pegada al borde exterior de todos ellos se abre a todo ese lado. Antes de soltar, un rectángulo del color de acento enseña el sitio que ocupará; un borde donde no cabe cuenta como el centro. Esc cancela |
| Abrir una pestaña al lado | **Ctrl+clic** en ella la abre a la derecha del panel activo; sobre una pestaña que se ve en otro panel, cierra ese panel |
| Cerrar un panel | **Cerrar panel** ![](sf:xmark) en la isla de arriba, o en el menú de una pestaña que se ve; su sitio pasa al panel de al lado. En la terminal, **Cerrar terminal** cierra la shell y su panel |
| Cambiar el tamaño | Arrastra la línea que separa dos paneles: solo cambian esos dos, y cada panel tiene un tamaño mínimo |
| Usar el teclado | Ctrl+Alt y una flecha pasa a otro panel; Ctrl+Alt+Shift+→ y Ctrl+Alt+Shift+↓ dividen; Ctrl+Alt+W cierra el panel activo (página [Atajos y frases útiles](koe-guide:shortcuts)) |

- La isla de arriba, junto al título, tiene los botones del panel activo. Con dos paneles o más empieza con el icono en gris de la pestaña de ese panel y acaba en **Cerrar panel**, salvo en la terminal y en la página, donde hay una sola ![](sf:xmark), **Cerrar terminal** o **Cerrar la página**, que cierra también su panel.
- Si la ventana se queda pequeña para todos los paneles, solo ves el panel activo, a tamaño completo, y la barra de pestañas sigue abriendo en él. Cuando vuelve a haber sitio, los paneles vuelven como estaban, sin que hagas nada.
- Con un lector de pantalla, la línea entre dos paneles dice qué paneles separa y cuánto ocupa el primero, y las flechas la mueven de 5 en 5 %.
:::

## La parte de abajo

- **Barra del proyecto**: el nombre del proyecto (te lleva a la sesión principal), los planes en marcha y los procesos del proyecto con su botón de arrancar o parar.
- **Barra del chat**, debajo y abajo del todo: mira «Escribir al agente», arriba, y [Hablar con el agente](koe-guide:voice).

::: ios android
## En un móvil

No hay pestañas: ves la conversación y, arriba, el nombre de la sesión con su punto de estado y debajo el motor donde corre.
:::

::: ios
A la derecha están el botón de chat ![](sf:bubble.left.and.bubble.right) / terminal ![](sf:apple.terminal), el botón de las tareas ![](sf:checklist) y el menú ![](sf:ellipsis.circle) **Más** con **Archivos**, **Git**, **Procesos del proyecto**, **Web** (si el agente te abrió una página), **Limpiar contexto** y **Cerrar sesión** (en Koe, también **Conocimiento**).
:::

::: android
A la derecha está el menú ![](sf:ellipsis.circle) **Más**, su único botón, para que el nombre tenga sitio: **Terminal del Agente** (**Mostrar Chat** mientras ves la terminal, **Solo chat** para un agente sin ella), **Tareas**, **Archivos**, **Git**, **Procesos del proyecto**, **Web** (si el agente te abrió una página), **Limpiar contexto** y **Cerrar sesión** (en Koe, también **Conocimiento**).
:::

::: ios android
- Cada sitio aparece cuando el motor lo ofrece y la sesión tiene lo que necesita (un proyecto o una carpeta).
- Si la sesión está cerrada, elegir la terminal la arranca y te muestra su terminal en cuanto está en marcha. Si no puede arrancar, sigues en el chat con un aviso que dice por qué.
:::

::: ios
- Arriba también ves el icono del proyecto. Shell y las pestañas del proyecto están en el iPad, que tiene las pestañas.
- **Archivos** y **Git** se abren a pantalla completa: mira [Archivos y Git](koe-guide:files-git).
- Con el teclado abierto, toca un hueco de la conversación (fuera de burbujas, enlaces y botones) para esconderlo; lo que escribías se queda en la barra.
:::

## Situaciones habituales

- **Ver los cambios mientras hablas:** deja el Agente a la izquierda y abre Git a la derecha.
- **Ejecutar un comando tuyo** sin molestar al agente: pestaña **Shell**.
- **Leer con calma una respuesta larga:** cambia a la vista de chat.

::: mac
- **Cerrar KoeCode y parar a los agentes:** **KoeCode › Salir y detener las sesiones** (⌥⌘Q). Con **Salir** a secas, o cerrando la ventana, las sesiones siguen ahí cuando vuelves a abrir KoeCode; el icono del Dock trae la ventana de vuelta.
:::

::: desktop
- **Salir de KoeCode:** cerrar la ventana no detiene las sesiones; al salir, KoeCode pregunta si quieres detenerlas.
:::
