Un **agente** es el programa de IA que trabaja en una sesión: lee el código, escribe, ejecuta órdenes. KoeCode no trae uno propio: usa los que tengas instalados en el ordenador del motor. Todas las apps muestran los mismos agentes con las mismas funciones, porque corren en el motor.

| Agente | Cómo lo usa KoeCode |
|---|---|
| **Claude Code** | Incluye chat, terminal, permisos, planes. |
| **Codex** y **OpenCode** | Con la misma app que Claude Code. |
| **Agentes ACP** | Los que hablan ACP (Agent Client Protocol). KoeCode ya conoce Gemini CLI, Antigravity CLI, GitHub Copilot CLI, Grok Build, Qwen Code, Goose, Kimi Code, Mistral Vibe, Cline, Kiro CLI, Junie y Auggie. Cualquier otro se añade con su comando. |

Los agentes ACP salen en **Ajustes › Agentes** en cuanto los instalas, con un enlace a su página de instalación si aún no lo están. Inicias sesión en cada uno desde su propio programa, como siempre. Grok Build, Junie y Auggie llevan la marca **preview** porque su integración en KoeCode aún está en pruebas.

Si una sesión no arranca porque el agente necesita que inicies sesión, fíjate en el equipo que indica el aviso. Si aparece una orden, pulsa **Copiar** y ejecútala en una terminal de ese equipo. Para Grok Build es `grok login`. Si añadiste el agente tú, sigue las instrucciones de su programa. Cuando hayas iniciado sesión, pulsa **Reintentar** en KoeCode. Nunca pegues contraseñas ni claves de API en el chat.

Antigravity y Copilot necesitan una carpeta de confianza para abrir la terminal. Si la carpeta está sin decidir o rechazaste confiar en ella, puedes seguir en el chat.

Antigravity CLI empieza en modo manual. En Automático, Antigravity decide por su cuenta, sin preguntar, y puede trabajar fuera de la carpeta. En el chat, las preguntas pueden llegar sin botones. Si tu versión y tu cuenta lo permiten, al abrir una sesión aparecerá en los planes.

Copilot CLI 1.0.128 o posterior puede abrir su terminal en sesiones nuevas. Al reanudar se abre el chat, sin los comandos propios de Copilot. Las preguntas pueden llegar como texto. Solo puedes cambiar de modelo si tu cuenta ofrece alternativas.

En **Preguntar**, una sesión nueva de Copilot en la terminal puede aprobar acciones por su cuenta si `defaultPermissionMode` es `assisted` o `allow-all` en tus ajustes de Copilot, o si tu organización fija un valor por defecto. KoeCode no puede anularlo. Para que te pregunte, quítalo o ponlo en `manual`; si lo gestiona tu organización, usa el chat.

Grok Build solo admite permisos manuales en el chat.

OpenCode empieza con **Acceso total** si no eliges otro modo. Ejecuta comandos y edita archivos sin pedir permiso.

## Ajustes › Agentes

Los ajustes son de cada motor: con varios motores, elige el motor arriba.

Pulsa un agente para ver sus opciones. Cada uno muestra solo las que admite:

- **Modelo** y **Esfuerzo:** con los que empiezan sus sesiones nuevas.
- **Permisos:** cuánto puede hacer sin preguntarte (abajo).
- **Mostrar en Nueva sesión:** apágalo para que no salga al crear una.
- **Usar en planes:** apágalo para que los planes no cuenten con él.
- **Quitar agente…:** solo en los que añadiste tú. Sus sesiones guardadas dejarán de arrancar; el programa no se desinstala.

El agente por defecto no se puede ocultar ni excluir: elige antes otro.

::: mac ios desktop
| Permisos | Qué hace el agente |
|---|---|
| **Preguntar** | Te pregunta antes de editar y de ejecutar comandos. |
| **Aceptar ediciones** | Edita sin preguntar; los comandos los pregunta. |
| **Solo lectura** | Lee y planifica, pero no cambia nada. |
| **Auto** | Decide qué ejecuta sin preguntar, con sus propias comprobaciones. |
| **Acceso total** | No pregunta nada. Úsalo con cuidado. |
:::

::: android
| Permisos | Qué hace el agente |
|---|---|
| **Por defecto** | Te pregunta antes de editar y de ejecutar comandos. |
| **Aceptar ediciones** | Edita sin preguntar; los comandos los pregunta. |
| **Solo lectura** | Lee y planifica, pero no cambia nada. |
| **Modo automático** | Decide qué ejecuta sin preguntar, con sus propias comprobaciones. |
| **Sin permisos** | No pregunta nada. Úsalo con cuidado. |
:::

El resto de la página vale para todos:

- **Otros agentes** reúne los que falta instalar o actualizar, o en los que debes iniciar sesión. Tras hacerlo, pulsa **Buscar agentes**.
- KoeCode conserva el agente por defecto desde la primera sesión o plan que lo usa, aunque instales otro después.
- En **Por defecto** eliges el **Agente de las sesiones nuevas**, el **Agente de los planes** (para los pasos que no tengan otro) y el **Agente de Koe**. Cambiar el de Koe inicia otra conversación y conserva su memoria y sus planes.
- **Añadir agente** pide el nombre y el comando del programa instalado. El motor comprueba que funciona antes de añadirlo. Puedes iniciar sesión después.
- **Atribuir la coautoría al agente**, en **Coautoría**, pone al agente como coautor en los commits y las solicitudes de cambios. Vale para todos los agentes del motor, en sesiones y planes.

Los [servidores MCP](koe-guide:mcp) tienen su propia sección en Ajustes.

> **Consejo:** cada sesión elige su agente al crearla; el del proyecto y los de por defecto solo rellenan el formulario.

## El agente de un proyecto

Un proyecto puede tener su propio agente y su modelo: es el que llevan sus sesiones nuevas si no eliges otro. Se elige al crear el proyecto. Cambiarlo no toca las sesiones que ya tienes.

- **Una sesión nueva** lleva el agente que elijas; si no eliges, el del proyecto, si puede arrancar en ese motor; y si no, el agente por defecto de las sesiones nuevas.
- **El modelo del proyecto** solo vale con su agente. Con otro, la sesión lleva el modelo por defecto de ese agente.
- **En los planes** trabaja también el agente del proyecto, si puede trabajar desatendido y está permitido en los planes (ver [Planes](koe-guide:plans)).
- **Koe** no pertenece a ningún proyecto: su agente se elige aparte (ver [Koe por su cuenta](koe-guide:koe)).

::: mac desktop
Para cambiarlo después, elige **Agente del proyecto** en el menú contextual del proyecto.
:::

## Pedir una sesión con otro agente

Koe y las sesiones también crean sesiones con el agente que les pidas, y con su modelo: «abre una sesión con Codex en esta carpeta». Si ese agente no está instalado, no ha iniciado sesión o no ofrece ese modelo, te lo dicen y no crean nada.
