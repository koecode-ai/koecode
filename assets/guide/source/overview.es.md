KoeCode te deja trabajar con agentes de programación hablando: **Claude Code**, el agente de programación de Anthropic, y también Codex, OpenCode y otros agentes que hablan ACP. Los agentes se ejecutan en el **motor** de KoeCode; la app se conecta con él y muestra sus sesiones. Cada **sesión** es un agente trabajando en una carpeta, con su terminal, su conversación, sus archivos, su Git y sus tareas; los **proyectos** agrupan sesiones.

## Qué puedes hacer

- [Hablar con el agente](koe-guide:voice): te escucha, trabaja y te contesta en voz alta.
- [Proyectos y sesiones](koe-guide:projects): organízate por proyectos, con una sesión principal y otras en paralelo.
- [Dentro de una sesión](koe-guide:session) y [Archivos y Git](koe-guide:files-git): ve lo que hace el agente en la terminal o el chat, sus archivos, Git y una terminal propia.
- [Tareas](koe-guide:tasks): lleva tus tareas en un tablero que el agente también usa.
- [Procesos del proyecto](koe-guide:processes): deja corriendo un servidor de desarrollo y mira su salida.
- [Base de conocimiento](koe-guide:knowledge): que los agentes recuerden cómo se hacen las cosas y lo que conviene saber.
- [Planes y Koe](koe-guide:plans): encarga un trabajo grande que hacen y revisan agentes paso a paso, o deja que Koe gobierne tus proyectos.
- [Mensajes entre sesiones](koe-guide:messaging): que una sesión le encargue trabajo a otra.
- [Agentes](koe-guide:agents) y [Motores](koe-guide:engines): qué agentes ejecuta un motor, y cómo usar motores de otros equipos.
- [Móviles y otros dispositivos](koe-guide:devices): síguelo todo desde el móvil, también con voz.

## Antes de empezar

- **Necesitas el motor.** Los agentes se ejecutan en él, en un ordenador tuyo: la app KoeCode en un Mac, Windows o Linux trae uno, y en un servidor corre solo, como servicio. El ordenador tiene que estar encendido.
- **Necesitas un agente en el equipo del motor**, instalado y con tu cuenta iniciada allí. **Claude Code** es el agente por defecto; si el motor tiene otros, puedes elegir uno para cada proyecto, que llevarán sus sesiones nuevas, o para una sesión al crearla.
::: mac
- **El motor va dentro de la app KoeCode**, que tiene que estar abierta. La app también puede conectarse con motores de otros equipos.
:::
::: desktop
- **Si no hay ningún motor en marcha en este equipo, la app arranca el suyo.** También puede conectarse con motores de otros equipos, y sus sesiones salen en la barra lateral, cada motor en su grupo.
- **La voz funciona en este equipo.** El reconocedor de voz y las voces se descargan una vez y funcionan sin conexión.
:::
::: ios android
- **Este dispositivo es un mando a distancia.** Ve y maneja las sesiones de todos tus motores a la vez y crea en ellos proyectos y sesiones; en el dispositivo no se ejecuta nada.
:::

::: mac
> **Consejo:** cerrar la ventana no detiene las sesiones: siguen activas y vuelves con el icono del Dock.
:::
::: desktop
> **Consejo:** al salir de la app puedes dejar el motor de este equipo en marcha con tus sesiones, o detenerlas: la app te lo pregunta al salir.
:::

## Lo que no hace

- **No puedes interrumpir al agente hablando** mientras te contesta: el botón **Saltar** ![](sf:forward.fill) corta la lectura y **Cancelar** ![](sf:xmark.circle.fill) detiene el trabajo.
- **La vista de Git no cambia de rama ni muestra el historial**: revisa, prepara, descarta y hace commits. Lo demás, pídeselo al agente o hazlo en una terminal.
- **Algunos agentes son solo de chat**: no tienen terminal propia, y la sesión dice **Solo chat**.

## Formas habituales de usarlo

- **Programar paseando**: activas la voz en el móvil con los auriculares puestos, explicas qué quieres y escuchas cómo va.
- **Delegar y seguir con lo tuyo**: le encargas algo, silencias el micro y, si trabajas con varias sesiones, un tono te avisa cuando otra termina.
::: mac desktop
- **Ver los cambios mientras trabaja**: deja el agente a la izquierda y Git a la derecha.
:::
::: ios
- **Revisar desde el sofá**: el iPad tiene las mismas pestañas que el Mac (archivos, Git, tareas, plan).
:::
