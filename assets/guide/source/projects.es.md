Un **proyecto** agrupa sesiones alrededor de una carpeta raíz, y esas sesiones comparten tareas, planes, procesos y contexto. Cada **sesión** es un agente trabajando en una carpeta del equipo del motor, con su conversación y su terminal. Para algo puntual también puedes tener **sesiones sueltas**, sin proyecto.

## La sesión principal

Todo proyecto tiene una: lleva el nombre del proyecto y trabaja en su carpeta raíz. Al entrar en el proyecto ves sus sesiones, con la principal primero, y eliges cuál abrir: mirar un proyecto no arranca ningún agente. En la lista de sesiones lleva el icono del proyecto y, en **Activas**, va primero, con las demás sesiones abiertas del proyecto debajo.

- No se puede borrar ni mover a otro proyecto (se va solo si borras el proyecto).
- No tiene área de tareas, así que ve todas las tareas del proyecto.
- Otra sesión que trabaje en la raíz puede pasar a principal con **Hacer sesión principal**, en su menú contextual.

::: mac
Las demás cambian de proyecto con **Mover a proyecto**, en su menú contextual: con **Ninguna** quedan sueltas. Conservan su carpeta y su conversación.
:::

Las **demás sesiones** sirven para trabajar en paralelo o en una parte concreta (la web, la app, la documentación).

> **Consejo:** abre también las demás sesiones en la raíz, para que su agente vea todo el código.

## Crear un proyecto o una sesión

1. Pulsa el botón ![](sf:plus) de la lista de sesiones. Dentro de un proyecto, propone ese proyecto y su carpeta raíz.
2. Elige **Nueva sesión**: el **Motor** si tienes más de uno, el proyecto o su carpeta, el **Agente** y, si quieres, el **Nombre**, que por defecto es el de la carpeta.
3. Créala: se abre, lista para hablar.

- El formulario ya muestra el agente con el que arrancará: el del proyecto o, si no tiene o no puede arrancar, el agente por defecto del motor. Cámbialo solo si quieres otro para esa sesión.

::: mac ios desktop
- Debajo sale el **Modelo**, si el agente ofrece varios: el del proyecto o el modelo por defecto del agente.
:::

::: mac ios
- **Nuevo proyecto…**, al final del menú **Proyecto**, pide el nombre (por defecto el de la carpeta), la **Carpeta raíz**, el **Agente** y el **Modelo** que llevarán sus sesiones nuevas, un **Color**, un **Icono** y, si quieres, una **Imagen**, que se muestra en lugar del icono. No se crea nada hasta que creas la sesión.
- La carpeta de un motor de otro equipo se elige entre las suyas: entra en una y pulsa **Usar**, o añade una con **Nueva carpeta…**. Las que ya son la raíz de un proyecto salen atenuadas, con su nombre.
:::

::: mac
- En **Nueva sesión** eliges también la **Carpeta**: la raíz del proyecto u otra.
- **Nuevo proyecto** está además en el botón ![](sf:plus): al crearlo se abre su sesión principal. Si la carpeta tiene un logo, KoeCode te lo ofrece como imagen con un clic.
- **Agente del proyecto**, en el menú contextual de un proyecto de este Mac y en el del proyecto junto al título de la sesión, cambia el agente y el modelo de las sesiones que crees a partir de entonces. Las que ya tienes siguen igual.
:::

::: desktop
- En **Nueva sesión**, la **Carpeta** decide el proyecto: la raíz de uno o una subcarpeta. Si no es de ninguno, **Nuevo proyecto…** lo crea con ella, junto con la sesión.
- **Nuevo proyecto**, en el botón ![](sf:plus), pide el nombre (por defecto el de la carpeta), la **Carpeta raíz**, el **Agente** y el **Modelo** que llevarán sus sesiones nuevas, un **Color**, un **Icono** y, si quieres, una **Imagen**, que se muestra en lugar del icono. Al crearlo se abre su sesión principal.
- La carpeta de un motor de otro equipo se elige entre las suyas: entra en una y pulsa **Usar**. Para un proyecto puedes añadir una con **Nueva carpeta…**; las que ya son la raíz de otro salen atenuadas, con su nombre.
- **Agente del proyecto**, en el menú contextual de un proyecto y en el del proyecto junto al título de la sesión, cambia el agente y el modelo de las sesiones que crees a partir de entonces. Las que ya tienes siguen igual.
:::

::: android
- En **Nueva sesión**, la **Carpeta** decide el proyecto: escribe su ruta absoluta en el equipo del motor, la raíz de un proyecto o una subcarpeta. Debajo salen las raíces de tus proyectos que coinciden.
- Si no es de ningún proyecto, **Nuevo proyecto…** pide el nombre, que por defecto es el de la carpeta, y la **Carpeta raíz** (se crea si no existe). No se crea nada hasta que creas la sesión.
:::

- Si aún no tienes proyectos, crea uno con **Nuevo proyecto…** y sigue con la sesión, que será su sesión principal.

::: mac desktop
- La primera vez que creas un proyecto en una carpeta del motor de este equipo, KoeCode te pregunta si confías en ella. El motor guarda tu respuesta y se la hace saber a los agentes que lo permiten, que ya no preguntan en su terminal; los demás agentes pueden preguntarte igualmente.
- Al actualizar, KoeCode confía en las carpetas de los proyectos que ya tenías y en sus subcarpetas. Respeta las decisiones anteriores, incluidas las carpetas que rechazaste. Quedan fuera la carpeta personal, las que la contienen y las raíces de disco.
:::

- **Nueva sesión** solo ofrece los agentes instalados en el motor; **Más agentes…** abre **Ajustes › Agentes**, con todos y cómo instalarlos.
- También puedes pedir a un agente o a Koe que abra una sesión. Lo que creas en otro dispositivo aparece solo.
- El menú contextual del proyecto lo renombra, cambia su color, icono, imagen o carpeta raíz, o lo elimina (eligiendo si se borran sus sesiones). Sus tareas y su base de conocimiento van a la Papelera.

## Moverte entre sesiones

| Quiero… | Cómo |
|---|---|
| Ir a la siguiente o la anterior sesión abierta | Usa el atajo de teclado (abajo) o desliza a los lados dentro de la sesión. En el iPhone recorres todas las abiertas por orden de interacción. En Android recorres las abiertas de la lista de la que vienes. |
| Saltar a otra sesión abierta del proyecto | El desplegable del título de la sesión |
| Ir a la que más tiempo lleva esperándome | Su atajo de teclado (abajo; repítelo para la siguiente), o di «llévame a la siguiente que me necesita» |
| Cambiar cómo se ve la lista de sesiones | Arriba de la lista: **Proyectos** (carpeta), **Activas** (rayo, solo las abiertas) o **Lo que te espera** (bandeja) |
| Ponerlas en mi orden | Arrastra proyectos y sesiones en la lista |

En la lista, la campana ![](sf:bell.badge.fill) marca la sesión que te está esperando (un permiso, una pregunta o un bloqueo) o cuyo agente terminó mientras no la mirabas, y también la fila de su proyecto. Se quita cuando le contestas o, si había terminado, al abrir la sesión. Lo que te pregunta Koe no la enciende: está en **Lo que te espera**.

::: mac
- **⌃Tab** / **⌃⇧Tab**: la siguiente o la anterior sesión abierta.
- **⌘⇧A** (menú Ventana › **Siguiente que te necesita**): la que más tiempo lleva esperándote.
:::

::: desktop
- **Ctrl+Tab** / **Ctrl+Mayús+Tab**: la siguiente o la anterior sesión abierta.
- **Ctrl+Mayús+A**: la que más tiempo lleva esperándote.
:::

La lista muestra las sesiones agrupadas por proyecto, y por motor si usas varios, cada una con su estado, su rama y su última actividad. La fila de un proyecto dice cuántas sesiones tiene y, si hay alguno en marcha, sus procesos.

::: android
Desliza la lista hacia abajo para actualizarla.
:::

## Lo que te espera

La vista **Lo que te espera** reúne lo que está parado esperándote, lo más reciente arriba: la lleva el motor, igual en todos tus dispositivos. Su cuenta sale en el selector. Cada fila dice por qué:

- **Pide permiso** o **Tiene una pregunta**: contéstala desde ahí.
- **Bloqueada**, con su razón cuando el motor la sabe con certeza: un diálogo de arranque (confiar en la carpeta, iniciar sesión), sin créditos o límite de uso (con cuándo vuelve a estar disponible), credenciales caducadas o un servicio caído, el agente se ha cerrado, un mensaje no entregado, su plan necesita algo o el modo automático del agente le ha denegado algo.
- **Su plan te necesita**: un plan que no puede seguir sin ti, a través de la sesión que es su dueña.
- **Escalada** de Koe: su tema, y debajo «Decide» o «Te toca» con la pregunta o la tarea; ábrela para contestarla (ver [Koe por su cuenta](koe-guide:koe)).

Una sesión que solo ha terminado su turno no sale aquí, aunque puedes activar un aviso al terminar. Nada se descarta a mano y nada se queda viejo: una fila se va en cuanto se resuelve lo que espera, en cualquier dispositivo.

## Avisos

KoeCode te avisa cuando una sesión te necesita o termina un plan, en todos tus dispositivos. Qué avisos recibes, cómo suenan y cómo contestarlos sin abrir la app está en [Notificaciones](koe-guide:notifications).

## Limpiar, cerrar o eliminar

| Acción | Qué hace |
|---|---|
| **Limpiar contexto** (flecha circular) | Empieza la conversación del agente desde cero, sin cerrar la sesión. |
| **Cerrar sesión** (![](sf:xmark.circle)) | Detiene el agente; la sesión sigue en la lista para abrirla más tarde. |
| **Eliminar sesión** | Borra su configuración e historial, nunca la carpeta del proyecto. |

::: mac
**⌃Q** cierra la sesión.
:::

::: desktop
**Ctrl+Mayús+W** cierra la sesión.
:::

En la lista, el menú contextual de la fila de una sesión tiene **Iniciar** si está cerrada; **Cerrar sesión** y **Limpiar contexto** si está abierta; **Hecho** si te respondió; y **Eliminar sesión**, que pide confirmación (Koe no se puede eliminar ni renombrar).

Las sesiones corren en el motor: cerrar la app no las detiene, solo **Cerrar sesión** lo hace.

## El contexto del proyecto

La pestaña **Contexto** guarda un texto sobre el proyecto: de qué va, para quién es, cómo encajan sus partes. Se añade a las instrucciones de cada sesión del proyecto y de los agentes de sus planes **cuando arrancan**. Pulsa **Editar** para cambiarlo.

::: ios android
En un móvil se ve con el botón ![](sf:info.circle) de la pantalla del proyecto.
:::

El contexto es lo primero de una lista: debajo están los procedimientos y notas del proyecto, que los agentes leen solo cuando los necesitan (página [Base de conocimiento](koe-guide:knowledge)).

> **Ojo:** las sesiones que ya estaban abiertas siguen con el contexto anterior hasta que las cierres y las vuelvas a abrir.

## Servidores MCP del proyecto

La pestaña **MCP** muestra los servidores MCP que reciben todas las sesiones del proyecto, con cualquier agente, agrupados según dónde se guardan. **Añadir servidor** crea uno solo para este proyecto, que no ve ningún otro, y el interruptor apaga cualquiera solo aquí. Lo cuenta [Servidores MCP](koe-guide:mcp).
