Los procesos del proyecto son los comandos que se quedan corriendo mientras trabajas: un servidor de desarrollo, un compilador en modo vigilancia, una base de datos local. El motor los arranca, los para y guarda su salida, para que no dependan de una terminal abierta ni del agente.

## Crear un proceso

- **Pídeselo al agente:** «arranca el servidor de desarrollo». El agente lo define en el proyecto y lo arranca (está indicado para hacerlo así en vez de lanzarlo en segundo plano).
- **O hazlo tú:** en la barra del proyecto, **+ Añadir proceso** (si ya tienes alguno, el botón **+** ![](sf:plus) del panel **Procesos**). Rellena **Nombre**, **Comando**, **Carpeta** (vacía, la raíz del proyecto) y, si sirve una web, su **URL**.

> **Ojo:** el comando se ejecuta en la shell del equipo del motor: en Windows, en PowerShell.

## Arrancar, parar y ver la salida

- La **barra del proyecto** (encima de la barra del chat, en cualquier pestaña) muestra cada proceso con un punto de color y un botón para arrancarlo o pararlo. Si no caben todos, desliza la fila hacia los lados (con el ratón, gira la rueda encima).
- Al tocar su nombre se abre, dentro de la sesión, el panel **Procesos**: una pestaña por proceso con su salida en directo y las acciones **Arrancar**, **Parar**, **Reiniciar**, **Abrir en el navegador**, **Abrir en la vista web**, **Editar proceso** y **Eliminar**.
- En la lista de proyectos, la fila de un proyecto dice cuántos de sus procesos hay en marcha.

Estados: Sin arrancar, En marcha, Parando…, Parado, Terminado o Falló (con su código).

> **Consejo:** el agente puede leer la salida de un proceso: pregúntale «¿por qué falla el servidor?».

> **Ojo:** ningún proceso arranca solo al abrir la app: arráncalos cuando los necesites.

## Ver la web en el dispositivo que usas

1. Pide al agente que arranque el servidor y te enseñe la página.
2. Se abre en el dispositivo desde el que escribiste o hablaste al agente por última vez: en la pestaña **Web**, o a pantalla completa en un móvil. Si ese dispositivo no puede mostrarla, se abre en el ordenador del motor. Para verla en otro sitio, basta con decirlo: «ábrela en el móvil», «en el ordenador».
3. Con el lápiz ![](sf:pencil.tip.crop.circle) de su barra puedes marcar sobre una captura de la página y enviarla: se adjunta a tu siguiente mensaje para el agente.

- **El servidor se queda en localhost:** la página va por la conexión del dispositivo con el motor, así que se ve igual en casa, fuera de casa y por Tailscale, con la recarga en vivo, sus otros puertos y sus websockets. No hace falta arrancar el servidor de otra forma ni darle la dirección del ordenador.
- **Una maqueta o un archivo HTML:** pide al agente que te enseñe una página o una carpeta del proyecto (una maqueta con sus estilos e imágenes). KoeCode la sirve él mismo, solo esa carpeta y solo para leer, mientras la estás viendo: no hay que arrancar ningún servidor.
- **Enlaces al localhost del motor:** en un dispositivo que no es el ordenador del motor (un móvil, o un ordenador que usa otro motor), un enlace al localhost del motor en la terminal, el chat o un proceso se abre en la vista web de la app, porque esa página solo existe en el ordenador del motor. Los demás enlaces se abren en el navegador.
- **Si la página no carga,** dice por qué: mira [Si algo no va](koe-guide:troubleshooting).

::: mac
- **La página de otro motor en este Mac:** se abre con un nombre propio (`e-…localhost`), para que nunca se mezcle con los servidores de este Mac. Si el código de la página llama a otro puerto por `localhost` (una API en el puerto 3001, por ejemplo), esa llamada se queda en este Mac: pide al agente que use la dirección de la propia página (una URL relativa, o `location.hostname`).
:::

::: ios android
## En un móvil

No hay barra del proyecto. En la pantalla del proyecto, el botón de procesos ![](sf:play.rectangle) (en verde y con cuántos van en marcha en su esquina, en rojo si alguno ha fallado) abre la lista: cada proceso con su estado y un botón para arrancarlo o pararlo, y **+** para añadir uno. Al tocar uno ves su salida, y el resto de acciones están en su menú (mantener pulsado o el botón ![](sf:ellipsis.circle)).
:::
