Koe lleva las sesiones que tienen su huella, la pisada 🐾 a la derecha de la sesión, encima de su punto de estado. Las conduce mientras haces otra cosa y solo viene a ti cuando tiene algo que decirte. Las sesiones sin pisada son tuyas: Koe no interviene salvo que se lo pidas. No hay modos.

## La huella de Koe

- **Koe coge una sesión** cuando le pides que la supervise, cuando le manda cualquier mensaje o cuando la crea para un trabajo. Mirar una sesión (su historial, su estado) nunca la coge.
- **Tú la recuperas** escribiendo a mano en su chat, desde cualquier dispositivo. Contestar un permiso, pulsar Esc o responder un diálogo no cuenta. También se quita cuando Koe da el trabajo por terminado y cierra la sesión, o cuando la sesión se cierra o se para.
- **Cámbiala a mano** desde el menú de la sesión: **Llévala tú, Koe** o **La llevo yo**.
- La huella no caduca y sobrevive a los reinicios. Decide a quién avisa el motor, no quién puede hacer qué.
- En el chat, lo que Koe mandó a la sesión lleva el zorro, para distinguirlo de lo que escribiste tú.

En una sesión con su huella, Koe lee, contesta sus preguntas o le manda mensajes, la para y te escala lo que haga falta. Los permisos son siempre tuyos. Lo delicado lo vigilan los permisos de cada sesión y el modo automático de su agente: si frenan a Koe, Koe te lo escala y tú dices «dale».

**Pausar a Koe**, en el menú ![](sf:ellipsis) de Koe, hace que no actúe por su cuenta hasta que lo reanudes. Mientras Koe está en pausa, parada o esperándote, su huella no cuenta: lo que necesitan sus sesiones te llega directamente.

**Servidores MCP**: pídeselo a Koe («apaga Stripe en la web», «en lighthouse, usa AWS con el perfil lighthouse»). Los lista, añade y quita los propios de un proyecto, que pueden sustituir a un global del mismo nombre solo en ese proyecto, y enciende o apaga cualquiera solo en ese proyecto. También crea, cambia y quita los globales. Cada cambio te lo pregunta antes. Nunca te pide una clave en el chat: la rellenas tú en la [pestaña MCP](koe-guide:mcp) del proyecto o, si es global, en **Ajustes** › **Servidores MCP**.

## El agente de Koe

En **Ajustes › Agentes › Por defecto › Agente de Koe**. Koe funciona con Claude Code salvo que elijas otro agente. La lista solo ofrece los agentes que pueden llevar a Koe: los que tienen las herramientas de KoeCode, retoman una conversación y cuyo modo automático juzga cada acción. Al cambiarlo, Koe empieza una conversación nueva con el agente nuevo y un traspaso de dónde estaba; su memoria y sus planes se quedan, y la conversación anterior se guarda. Si el agente elegido no está instalado o no ha iniciado sesión, la página lo dice y Koe no arranca hasta que lo arregles o elijas otro.

Ese es el agente de Koe, no el de las sesiones que crea: esas usan el que le pidas, con el modelo que digas («crea una sesión con Codex para esto»). Si no pides ninguno, llevan el agente de su proyecto y, si no tiene o no puede arrancar, el agente por defecto de las sesiones nuevas. El agente de un proyecto nunca cambia el de Koe. Ver [Agentes](koe-guide:agents).

## Qué le llega a Koe

Solo lo que lleva su huella: las preguntas, los bloqueos y los fines de turno de sus sesiones, y los eventos de los planes de los que es dueña o cuya sesión dueña lleva. Los permisos nunca: son tuyos. El poco disco de esta máquina siempre le llega, sea de quien sea el plan: libera cachés de compilación y reanuda, o te dice qué plan se ha parado y por qué.

El motor se lo cuenta con un mensaje interno, que sale en su conversación como **Mensaje de KoeCode**, nunca como tuyo, y nunca toca lo que le estás escribiendo a Koe. Si Koe está leyendo en voz alta, termina antes de atenderlo.

Si Koe termina su turno sin resolver ni escalar algo que le llegó, te llega a ti como si la sesión no tuviera huella.

## Escaladas

Cuando algo te toca decidirlo a ti, o solo puedes hacerlo tú, Koe te lo escala. Cada escalada trae su contexto, sus opciones y la que recomienda Koe, con su razón, y dice su plan o sesión cuando lo hay. Espera en **Lo que te espera**, te llega una notificación y alcanza tu teléfono aunque no haya ningún dispositivo conectado al motor. Lleva por título su tema, en pocas palabras, y debajo la pregunta o la tarea, con una de estas dos etiquetas:

- **Decide**: elige una opción, o escribe otra respuesta y envíala.
- **Te toca**: algo que tienes que hacer tú. Pulsa **Hecho** cuando esté hecho.

Tu respuesta le llega a Koe en cuanto está libre, con el dispositivo desde el que contestaste. Una escalada se cierra al contestarla o cuando su causa desaparece. También puedes contestar hablando con Koe: «dile que sí a lo del plan».

## Lo que hizo Koe

El historial de decisiones, por días y filtrable por proyecto: lo que Koe mandó y por qué, lo que contestaste y desde qué dispositivo, quién resolvió cada asunto de un plan, y las preguntas que Koe contestó o te pasó. Cada mensaje dice cómo acabó, por ejemplo **Entregado y verificado por la sesión**, en cola o caducado.

En el menú ![](sf:ellipsis) de Koe.

::: mac desktop
También en el menú contextual de la banda de Koe.
:::

::: ios
En el iPhone, también en el menú ![](sf:ellipsis.circle) del chat de Koe.
:::

En cada elemento, **Ir a la sesión** o **No estaba de acuerdo**, para contarle a Koe qué habrías hecho tú. Lo guarda como preferencia para la próxima vez.

Lo que Koe manda a una sesión sale allí como mensaje de Koe, no como tuyo. Koe reparte el trabajo con mensajes entre sesiones: lo cuenta [Mensajes entre sesiones](koe-guide:messaging).
