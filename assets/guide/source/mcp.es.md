Los **servidores MCP** dan herramientas a los agentes: GitHub, una base de datos, un navegador… La pestaña **MCP** de un proyecto muestra los que reciben sus sesiones, agrupados según dónde se guardan, del alcance más estrecho al más amplio.

## Los cuatro grupos

| Grupo | Dónde se guarda | A quién afecta |
|---|---|---|
| **De este proyecto** | En KoeCode, solo para este proyecto: fuera del repositorio y de la configuración de Claude Code. | A todas las sesiones de este proyecto y a ninguna más, aunque otro proyecto comparta su carpeta. |
| **Del repositorio** | El `.mcp.json` de la carpeta raíz, que va al repositorio. | A quien abra el proyecto, que tiene que aprobarlo. |
| **Globales, en todos tus proyectos** | Tu configuración de usuario (`~/.claude.json`). | A todos tus proyectos. |
| **Integrado** | En ninguna parte: lo pone KoeCode. | A todas las sesiones. Siempre activo; no se puede editar. |

Si dos servidores se llaman igual, gana el del grupo más estrecho: uno de este proyecto sustituye al global o al del repositorio con el mismo nombre, solo en este proyecto. Así un servidor global puede tener otros valores en un proyecto, por ejemplo otro perfil de AWS.

Un servidor que tenías en la configuración de Claude Code de una carpeta (los de antes, «solo en tu máquina») sale también en **De este proyecto**, con la marca **En la configuración de Claude Code de esta carpeta**. **…** › **Guardar en el proyecto** lo pasa a KoeCode, con sus valores, y lo quita de esa configuración. Si no puede quitarlo de ahí, el servidor ya es del proyecto pero conserva la marca: vuelve a pulsar **Guardar en el proyecto** para quitar la copia.

## Qué cambia cada control

- **Añadir servidor** ![](sf:plus), arriba, añade un servidor a **De este proyecto**. El **Añadir servidor** del grupo del repositorio lo añade a `.mcp.json`, compartido.
- **El interruptor** activa o apaga el servidor **solo en este proyecto**, para todos sus agentes. Apagar uno global no lo quita de tus otros proyectos.
- **Falta un valor** sale en un servidor con una clave o una cabecera vacía. Púlsalo para abrir el editor en ese valor y rellenarlo. Hasta que lo tenga, el servidor no se puede activar.
- **…** › **Personalizar en este proyecto** (en un global o del repositorio): crea una copia con el mismo nombre para cambiar sus parámetros aquí, por ejemplo otro perfil u otras variables. El original sale atenuado, con **Personalizado en este proyecto**, y **Volver al global** quita la copia.
- **…** › **Editar** y **Eliminar**: en los de este proyecto y en los del repositorio. Los globales se editan en **Ajustes** › **Servidores MCP** (**Editar en Ajustes** te lleva).
- **…** › **Ver herramientas**: arranca el servidor un momento y lista sus herramientas. El interruptor de cada una la permite o la deniega en este proyecto.
- **Más información** ![](sf:info.circle), junto al título de **De este proyecto** y de **Del repositorio**: cuándo reciben las sesiones los servidores y de dónde salen los del repositorio. Los consejos que salen arriba de la pestaña dicen lo mismo una vez; al cerrarlos no vuelven.

## Servidores globales

En **Ajustes** › **Servidores MCP**, elige el motor, pulsa **Añadir MCP…** y pega el comando, la dirección o la configuración. Si hay varios servidores, elige uno y revisa la ficha. Al añadirlo volverás a la lista, donde aparecerá como **Añadido**. Puedes seguir con los demás sin volver a pegar. Guardar y eliminar requieren Claude Code en el equipo del motor.

Para cambiar o eliminar uno, pulsa **Editar…** en su fila. Los que añadas aquí los usan todos los agentes en todos los proyectos. **KoeCode** está siempre activo.

Desde un dispositivo vinculado puedes sustituir una clave sin ver la anterior. Déjala tapada o vacía para conservarla, incluso si cambias el nombre. Si cambias de programa, transporte o destino web, vuelve a introducir las claves.

Apagar un servidor en Ajustes lo desactiva en todos los proyectos que usan esa definición. Cada proyecto conserva su interruptor. Las sesiones nuevas ya usan los cambios. Para las abiertas, **Cambios por aplicar** ofrece **Reiniciar sesiones…**; las ocupadas quedan pendientes hasta que terminen.

> **Ojo:** `.mcp.json` va al repositorio: no escribas ahí valores secretos. Usa `${VARIABLE}` y define la variable en tu entorno.

## Aprobar un servidor del repositorio

Un servidor nuevo de `.mcp.json` sale con **Pendiente de aprobar** y apagado: no arranca hasta que lo apruebas. Enciende su interruptor para aprobarlo en este proyecto. Los que añades tú ya salen aprobados.

## Cuándo se aplican los cambios

Todas las sesiones del proyecto, con cualquier agente, reciben sus servidores al arrancar. Tras un cambio, la barra **Los cambios se aplican al reiniciar las sesiones.** ofrece **Reiniciar sesiones**: reinicia las abiertas del proyecto retomando su conversación, salvo las ocupadas, o **Más tarde**.

## Qué agentes los reciben

- **Todos los agentes** (Claude Code, Codex, OpenCode, Qwen Code y los agentes ACP) reciben lo que muestra esta pestaña: el integrado, los de este proyecto, los del repositorio que hayas aprobado y tus globales, con los interruptores de aquí.
- Un servidor que algún agente no admite lo dice en su fila, por ejemplo **Las sesiones de Codex no lo reciben: no admiten servidores SSE.** A ese agente no le llega, y la sesión lo avisa una vez en el chat.
- Cada agente usa además los servidores de su propia configuración, como `~/.codex/config.toml` en Codex. Esos no salen aquí y esta pestaña no los apaga.

## Pídeselo a Koe

Koe gestiona los servidores de cualquier proyecto: «apaga Stripe en la web», «añade el servidor de GitHub al proyecto de la tienda». Los lista, añade y quita los de un proyecto, y enciende o apaga cualquiera solo en ese proyecto. También gestiona los globales: «crea un servidor global de Sentry», «quita el global de AWS».

- Si le pides para un proyecto un servidor con el nombre de un global, crea uno de este proyecto que parte de la definición del global, con sus valores, y lo sustituye solo aquí: «en lighthouse, usa AWS con el perfil lighthouse».
- Puede quitar un servidor que esté en la configuración de Claude Code de una carpeta: el global del mismo nombre vuelve a aplicarse. Si en cambio le pides cambiarlo, lo pasa a **De este proyecto** y lo quita de esa configuración.

Antes de cada cambio te pregunta, también en modo automático.

Koe nunca te pide una clave en el chat. Si un servidor la necesita, lo añade con el valor vacío, y tú la rellenas: en un servidor del proyecto, aquí con **Falta un valor**; en uno global, en **Ajustes** › **Servidores MCP**.

## Dónde están las claves

- Las de **De este proyecto** las guarda KoeCode, privadas para ese proyecto: no van al repositorio, no las ve otro proyecto, ni siquiera uno con la misma carpeta, y no aparecen en la conversación de Koe ni en un móvil, donde salen tapadas.
- Un `claude` que abras a mano en una terminal no ve los servidores de **De este proyecto**: solo los reciben las sesiones de KoeCode. Sí ve los del repositorio y los globales.
- Los globales siguen en tu configuración de usuario de Claude Code (`~/.claude.json`), y los del repositorio en `.mcp.json`.
