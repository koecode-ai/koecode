La **base de conocimiento** guarda lo que no quieres volver a explicar: cómo se hacen las cosas y lo que conviene saber. Los agentes ven su índice y leen cada entrada cuando la necesitan. Vive en el motor, así que todas las apps muestran la misma lista: la de un proyecto, en su pestaña **Contexto**, debajo del **Contexto del proyecto**; la global, en la pestaña **Conocimiento** de Koe.

## Procedimientos y notas

Es una sola lista, y cada entrada es de un tipo que puedes cambiar cuando quieras:

| Tipo | Para | Cómo la usan los agentes |
|---|---|---|
| **Procedimiento** | Cómo se hace algo: publicar una versión, descargar unos datos, montar un informe. | Como una skill: la cargan solos cuando hace falta, y tú puedes invocarla en el terminal del agente con `/project:nombre` o `/global:nombre`. |
| **Nota** | Información: una decisión y su porqué, la historia de algo, dónde vive cada cosa. | Ven su descripción en el índice y la leen cuando la necesitan. |

Lo que el proyecto *es* va en su contexto, que se carga entero en cada sesión. Lo temporal (el progreso, lo pendiente, los pasos de una sola vez) va en tareas o planes, no aquí.

## Guardar algo

- **Pídeselo al agente:** «guarda cómo hemos publicado la versión». Cuando sale un procedimiento o una decisión que merece quedarse, el agente te propone guardarlo, y solo lo guarda si le dices que sí.
- **O hazlo tú:** en la lista, **Añadir** › **Nuevo procedimiento** o **Nueva nota**. Rellena **Título**, **Descripción**, **Etiquetas** y el **Contenido (Markdown)**, y pulsa **Guardar**.
- El **Identificador** es opcional: si lo dejas vacío sale del título. Es el nombre de la skill.

> **Consejo:** cuida la descripción, una línea que diga cuándo usar la entrada: es lo que ven los agentes en el índice y lo que decide cuándo la cargan.

## Revisar lo que guardan los agentes

Cada fila muestra su tipo, título, descripción, etiquetas, quién la escribió y cuándo. Un punto naranja marca lo que escribió un agente y aún no has revisado.

- Ábrela y pulsa **Marcar como revisada**, o edítala con **Editar** y guárdala: lo que guardas tú cuenta como revisado.
- En el botón ![](sf:ellipsis.circle) **Más acciones**: **Convertir en nota** o **Convertir en procedimiento**, y **Eliminar** (va a la Papelera).

## Global o del proyecto

| Base | Dónde está | Quién la ve | Quién la escribe |
|---|---|---|---|
| **Del proyecto** | Pestaña **Contexto** de cualquier sesión del proyecto | Las sesiones de ese proyecto | Tú, sus sesiones y Koe |
| **Global** | Pestaña **Conocimiento** de Koe | Todas las sesiones | Tú y Koe |

Los agentes de los planes usan los procedimientos de las dos (no las notas). Si una sesión de proyecto encuentra algo que vale para todos, te lo dirá para que lo guardes con Koe.

> **Ojo:** una sesión abierta encuentra las entradas nuevas si las busca, pero puede que no las tenga en su índice ni entre sus skills hasta que la cierres y la vuelvas a abrir.

## Desde cualquier app

Es la misma lista, la del motor, y se usa igual en todas partes. Lo que guardas cuenta como tuyo y revisado, y lo que guarda un agente aparece solo mientras la tienes abierta. Necesita la conexión con el motor.

También puedes preguntárselo al agente por voz: «¿qué tenemos guardado sobre el despliegue?».

::: ios
En el iPad, en una vista partida estrecha, la lista y la entrada se turnan.
:::

::: ios android
## En un móvil

- **La del proyecto:** en el botón ![](sf:info.circle) del proyecto, con el contexto primero, o desde el menú **Más** de una sesión › **Conocimiento**.
- **La global:** en el menú ![](sf:ellipsis.circle) **Más** del chat de Koe › **Conocimiento**, o en el menú ![](sf:ellipsis) de la cápsula de Koe al pie de la lista › **Conocimiento global**.
- Toca una entrada para abrirla y **Base de conocimiento** para volver a la lista.
:::
