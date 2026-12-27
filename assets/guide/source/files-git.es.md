Las pestañas **Archivos** y **Git** de cada sesión te dejan revisar, retocar y guardar en un commit lo que hace el agente.

::: ios android
En un móvil están en el menú ![](sf:ellipsis.circle) **Más** del chat y se abren a pantalla completa.
:::

## Abrir y editar un archivo

1. En **Archivos**, toca un archivo del árbol. Los colores indican su estado en Git: modificado, nuevo, borrado, renombrado o en conflicto.
2. Se abre en una pestaña con un editor completo. Un punto naranja marca los cambios sin guardar.

   En un archivo `.md` o `.markdown`, pulsa el botón del ojo para leer el texto con formato, incluidos los cambios sin guardar. Vuelve al texto para editarlo. Cada pestaña recuerda su vista hasta que la cierras.

3. Guárdalo.

::: mac
Guarda con **⌘S**.
:::

::: ios
En el iPad, guarda con el botón ![accent](sf:checkmark.circle.fill) de la barra de pestañas.
:::

::: desktop
Guarda con **Ctrl+S**.
:::

- Las imágenes se abren en un visor con zoom.
- El menú contextual copia la ruta completa o el nombre.
- El archivo abierto se actualiza solo cuando cambia en el disco, lo cambie quien lo cambie. Lo que has escrito y no has guardado no se toca.
- Si al guardar el archivo ya no es el que abriste, KoeCode te avisa y tú eliges: **Sobrescribir** o **Seguir editando**. Al cerrar un archivo con cambios sin guardar también te pregunta y, en un ordenador, al salir de la app si queda alguno en cualquier sesión.

::: mac ios
- Los PDF, los documentos de Office (Word, Excel, PowerPoint) y de iWork (Pages, Numbers, Keynote), los vídeos, los audios y las imágenes grandes se ven en su pestaña, aunque el motor esté en otro equipo. Solo se pueden mirar, no editar.
- Los PDF tienen zoom (pellizcando, con el trackpad o con los botones; **Ajustar** muestra la página entera), la página en la que estás con un campo para ir a otra y la búsqueda de texto. En el Mac, las miniaturas de las páginas van a la izquierda.
- Un archivo grande se descarga del motor antes de verse: una barra muestra cuánto lleva y **Cancelar** lo detiene. Si lo cancelas, **Mostrar vista previa** vuelve a empezar.
:::

::: android
- Los PDF, las imágenes, los vídeos y los audios se ven dentro de la app, aunque el motor esté en otro equipo.
- Word, Excel, PowerPoint y los demás archivos que la app no puede mostrar ofrecen **Abrir con…**: al pulsarlo, el archivo se descarga y lo abres con otra app del móvil.
- Mientras se descarga, una barra muestra cuánto lleva y **Cancelar** lo detiene. Si falla o lo cancelas, **Reintentar** vuelve a empezar.
- Si el archivo cambia en el motor durante la descarga, la descarga vuelve a empezar. Si no deja de cambiar, se detiene y te avisa.
:::

::: desktop
- Los PDF se abren en la pestaña, una página debajo de otra, con el mismo zoom que las imágenes. Los vídeos y el audio se reproducen en la pestaña con sus controles.
- Word, Excel, PowerPoint y los demás archivos que la ventana no puede mostrar ofrecen **Abrir con la app por defecto**.
- Con un motor en otro equipo, el archivo llega antes a una copia temporal: si es grande, se ve su progreso con **Cancelar**. La copia se borra al cerrar su pestaña.
:::

::: mac desktop
- Cuando el motor está en este equipo, el menú contextual también abre el archivo con su app por defecto y lo muestra en el gestor de archivos.
:::

> **Consejo:** pídele al agente que te enseñe un archivo: puede abrirlo directamente en la línea que te interesa, en el dispositivo desde el que le hablas, o en el ordenador del motor si ese dispositivo no puede mostrarlo. Si el archivo está fuera de la carpeta del proyecto, también puedes leerlo, editarlo y guardarlo: la sesión llega a ese archivo y a ningún otro de su carpeta, hasta que se elimine la sesión o se reinicie el motor. Después, pídele que lo vuelva a abrir.

## Revisar los cambios en Git

La pestaña **Git** muestra los cambios en dos grupos, los preparados para el commit y el resto (los archivos nuevos llevan una **U**), con el diff de cada archivo. Puedes:

- **Añadir al stage** o sacar de él un archivo, o todos a la vez.
- **Descartar** los cambios de un archivo o de todo, y borrar archivos nuevos.
- Editar el lado de tu copia de trabajo en el diff y guardarlo.
- Saltar al cambio siguiente o anterior.
- Elegir el repositorio si la carpeta tiene varios, y limitar el ámbito o ver todo el repositorio.

## Hacer un commit

1. Prepara los archivos que quieras (**Preparados**).
2. Escribe el mensaje en **Mensaje del commit**, al pie de la lista de cambios.
3. Pulsa **Commit**. Si el motor lo rechaza, ves su motivo en rojo y el mensaje se queda para corregirlo.

::: desktop
**Ctrl+Intro** en el mensaje también hace el commit.
:::

La barra de estado muestra la rama y las líneas añadidas y quitadas. Con varios repositorios, un menú los lista con su rama, y al elegir uno se abre Git en ese repositorio.

> **Ojo:** no hay cambio de rama ni historial. Pídeselo al agente («crea una rama para esto») o usa la pestaña **Shell**.

::: ios android
## En un móvil

**Archivos** abre el explorador a pantalla completa. Toca las carpetas para entrar y un archivo para verlo a todo el ancho; el botón de volver te lleva al árbol y **Cerrar** al chat, con lo que estabas escribiendo.

**Git** también se abre a pantalla completa, con los grupos **Preparados** y **Cambios** y el commit al pie:

- Desliza un archivo para **Preparar**, **Quitar del stage** o **Descartar cambios** (descartar o borrar pide confirmación).
- Toca un archivo para ver su diff en una columna, con las líneas ajustadas al ancho.
- Si la carpeta tiene varios repositorios, elige uno arriba.
:::

::: ios
En el iPhone, ![](sf:doc.text) te devuelve al archivo abierto.
:::
