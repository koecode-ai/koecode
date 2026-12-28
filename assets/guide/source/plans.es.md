Un **plan** es un trabajo grande repartido en un árbol de pasos, que hacen y revisan agentes por su cuenta. Lo ves en la pestaña **Plan** de cualquier sesión del proyecto.

En un plan, los agentes trabajan sin pedir permiso y sus comandos pueden escribir fuera de la carpeta del proyecto. Usa los planes en proyectos de confianza.

## De la idea a tu rama

1. **Pídelo hablando.** No hay botón: dile a cualquier sesión del proyecto, o a Koe, algo como «preparemos un plan para la migración a la nueva API». El agente lo prepara contigo a partir de una plantilla (ver abajo): sus pasos, qué va uno detrás de otro y qué a la vez, y un contrato y una revisión para cada bloque.
2. **Lánzalo** con **Lanzar plan**, o pídeselo al agente. A partir de ahí funciona solo.
3. **Responde lo que pida.** Por el camino le pide algunas cosas a su dueño: aprobar un contrato, responder a un paso parado (ver abajo).
4. **Intégralo** cuando quede **Completado** (te llega un aviso): revisa la rama y pulsa **Integrar**. Lleva la rama del plan a tu rama y limpia la copia de trabajo; si hay conflictos o cambios tuyos sin guardar en medio, se detiene sin tocar nada.

## Cómo funciona un plan

- **Un árbol de pasos.** Cada paso lo hace un agente nuevo, o contiene otros pasos que van uno detrás de otro o a la vez.
- **Bloques con contrato y revisión.** Un bloque empieza por su contrato: un agente escribe qué debe cumplir el bloque y cómo se comprueba cada cosa. Y acaba en su revisión: otro agente, que no ha construido nada, juzga lo hecho contra ese contrato sin cambiar nada. Lo que encuentra que impide darlo por bueno se corrige y se revisa otra vez, hasta dos veces, sin que hagas nada. El revisor comprueba cada hallazgo pendiente y todo lo que cambió la corrección, incluso fuera del bloque original. Solo pasa las pruebas de los paquetes modificados. Los problemas sin resolver siguen bloqueando. El estilo solo bloquea si lo exige un criterio del contrato. Los fallos que ya existían antes del plan quedan como notas.
- **Qué agente hace cada paso.** El que elija el paso o, si no, el plan. Si nadie lo eligió, el del proyecto, siempre que pueda trabajar desatendido y esté permitido en los planes; y si no, el agente por defecto de los planes, que está en **Ajustes › Agentes**. El modelo del proyecto solo vale para su agente.
- **Cambia mientras trabaja.** Un paso planificador añade los pasos que construyen su bloque, y un paso puede repartirse en varios.
- **Nada limita lo que gasta.** Lo gastado se informa, pero no para el plan.

## Lo que le pide a su dueño

Su dueño es la sesión que lo lanzó, Koe o tú. Una sesión o Koe deciden lo técnico y te traen lo que te toca decidir a ti.

- **Aprobar un contrato.** El plan se para cuando el contrato de un bloque está escrito, y no construye nada de ese bloque hasta que se aprueba. Si no convence, se devuelve diciendo qué debe cambiar y un agente nuevo lo reescribe.
- **Responder u omitir un paso parado.** Un paso se para cuando su agente tiene una duda o no puede seguir, cuando una revisión acaba sus dos rondas con algo sin corregir, o cuando algo falla. Dice por qué. Se le da una respuesta, y un agente nuevo rehace el paso con ella; se deja seguir como está; o se omite, y el plan sigue sin él.
- **Aceptar cambios sin revisar.** Si algún paso cambió ficheros que ninguna revisión cubre, el plan queda **Sin revisar**. Al integrarlo dice qué pasos son, y no integra nada hasta que quien lo integra lo acepta: una sesión o Koe te lo preguntan antes, y Koe nunca lo acepta por su cuenta.

Lo que pida un plan se puede responder siempre hablando con una sesión del proyecto o con Koe.

Koe integra un plan por su cuenta solo cuando está completado, no se omitió ningún paso, ninguna revisión se dio por buena con algo sin corregir y no queda ningún cambio sin revisar, tampoco el conjunto de lo que se hizo en paralelo. Si el dueño del plan contestó con un texto a una revisión que se había parado, o si se cambió el contrato después de una revisión, tampoco lo integra por su cuenta. Cualquier otro te lo trae para que lo decidas tú.

En la pestaña **Plan**, la cabecera dice cuántos pasos están hechos, cuánto lleva el plan, cuántos pasos trabajan y cuántos te esperan. Debajo, cada cosa que te espera es una tarjeta naranja con su botón.

- **Aprobar un contrato.** Pulsa **Revisar contrato**: el paso se abre con sus criterios y con cómo se comprueba cada uno. Pulsa **Aprobar** y empieza el paso siguiente. Si algo no convence, pulsa **Pedir cambios**, escribe qué debe cambiar y pulsa **Enviar cambios**.
- **Responder a un paso parado.** Ábrelo desde su tarjeta, pulsa **Responder**, escribe tu respuesta y pulsa **Responder y continuar**. Si puede seguir sin ella, otro botón dice cómo: **Aceptar**, **Aceptar como está**, **Entregar como está**, **Seguir como está**, **Reintentar** o **Reintentar sin responder**.
- **Omitir un paso.** Ábrelo y elige **Omitir el paso** en el menú del paso ![](sf:ellipsis.circle). Pide confirmación.
- **Integrar.** Al acabar, la tarjeta dice **Hecho y revisado: te toca integrarlo**, con el botón **Integrar**. Un plan sin revisar lleva la etiqueta **Sin revisar**, y también cada paso que la causa: **Integrar** los nombra, y solo integra si eliges **Integrar sin revisar**.

Un plan de Koe no te pide nada con tarjetas: sus pasos parados dicen **Espera a Koe**, pero también puedes abrirlos y responder tú.

## La tabla de pasos y sus detalles

**Pasos** es la tabla del plan. Cada paso lleva su número, su tipo (**Contrato**, **Construcción**, **Revisión**, **Corrección**…), su agente y su modelo, su estado y su tiempo: lo que tardó, o lo que lleva. Una revisión dice también si pasa y cuánto encontró.

Si un paso está listo y espera, su estado dice por qué. Ábrelo para leer el texto completo. Empezará solo cuando estén disponibles su copia, un agente o los recursos del equipo que ejecuta el motor. Si el plan se pausa o un agente necesita que inicies sesión, sigue el aviso del plan.

El agente y el modelo se ven desde antes de lanzar el plan: en gris, los previstos, que cambian si cambias los ajustes; en color normal, los que ya hicieron el paso. **Predeterminado** es que nadie eligió modelo y el agente usa el suyo.

- **Plegar y desplegar.** Los bloques empiezan plegados y dicen cuántos de sus pasos están hechos. Pulsa un bloque por su flecha ![](sf:chevron.right) para ver sus pasos, o **Desplegar todo** para verlos todos.
- **Abrir un paso.** Púlsalo: en un ordenador se abre al lado de la tabla, que sigue a la vista si hay sitio; en un móvil, en su propia pantalla. Lo que estabas escribiendo en él sigue ahí si lo cierras y vuelves.
- **Qué cuenta un paso.** En qué bloque está, cuánto tardó y quién lo hizo o lo hará. Sus pestañas son su **Contrato**, su **Veredicto**, su **Traspaso** (lo que contó el agente al acabar) y su **Encargo**: cada paso tiene las de su tipo. Una revisión que no pasó dice qué paso la corrigió y cómo acabó. Al final, **Lo que gastó**: el tiempo de sus agentes, sus tokens y su coste.
- **Más datos del plan**, debajo de la tabla, guarda su rama, sus worktrees, cuánto han trabajado sus agentes y lo que costaron.

## Mientras trabaja

- Los agentes trabajan en una copia aparte del repositorio, en una rama del plan: tu carpeta no se toca hasta que integras. Los pasos que trabajan a la vez tienen cada uno su copia.
- Puedes **Pausar**, **Reanudar** o **Abortar** el plan en cualquier momento. Abortar para los agentes, pero conserva la rama y lo hecho.
- El plan avisa con **Esperando disco** o **Pausado por falta de disco** cuando falta espacio. Lo cuenta [Cómo compila un plan tu proyecto](koe-guide:plan-builds).
- Junto al estado del plan está su botón de marcha, como **Pausar** o **Reanudar**. **Abortar** está en el menú ![](sf:ellipsis.circle) del plan.

> **Ojo:** cuando un paso se para, te llega un aviso a tus dispositivos, a través de la sesión dueña del plan. El resto sigue; el plan pasa a **Necesita atención** cuando ya no puede avanzar sin ti.

> **Ojo:** mientras el equipo del motor duerme, el plan se para y sigue al despertar. En un portátil con batería, cerrar la tapa lo duerme.

::: mac desktop
> **Consejo:** **Prevenir suspensión**, en [General](koe-guide:general), mantiene despierto este equipo mientras trabaja un plan.
:::

## Tener varios planes

Un proyecto puede tener varios planes abiertos.

::: mac desktop
Con más de uno, arriba de la pestaña **Plan** sale una tarjeta por plan, y los terminados están en **Cerrados**.
:::

::: ios android
El plan sale una vez, con su título arriba. Toca el título para ver los demás: los abiertos como tarjetas y los terminados en **Cerrados**.
:::

- Puedes preparar todos los que quieras a la vez.
- Un plan no se lanza si trabaja en las mismas carpetas que otro que esté en marcha: el botón te dice cuál.
- El menú ![](sf:ellipsis.circle) del plan tiene **Archivar plan** y **Eliminar plan**.

## Seguir su avance

La barra del proyecto muestra cada plan abierto con su progreso: en verde mientras trabaja, en naranja cuando necesita atención. Tócalo para abrir su pestaña **Plan**.

::: mac ios
En el Mac y en el iPad, el icono de la pestaña **Plan** lleva un globo rojo con cuántos pasos te esperan. Los que esperan a Koe no cuentan.
:::

::: desktop
El icono de la pestaña **Plan** lleva un globo naranja con cuántos pasos te esperan. Los que esperan a Koe no cuentan.
:::

::: ios android
En un móvil, la pantalla del proyecto muestra una tarjeta por plan abierto, con su estado y progreso (naranja si necesita atención). Tócala para abrir el plan, con lo que te espera arriba.
:::

## Plantillas de plan

Un plan parte de una **plantilla**: un esqueleto de pasos con su guía, que el agente copia y adapta a lo que pides. KoeCode trae cuatro: `software-full` para trabajo delicado, con requisitos y diseño escritos antes de construir; `software-light` para el trabajo de cada día; `research` para investigar; y `document` para escribir un documento largo.

Puedes tener las tuyas:

- **Qué forma tiene.** Una plantilla es una carpeta con su nombre, en minúsculas, cifras y guiones. Dentro, `template.json` dice cuándo usarla y trae el esqueleto de pasos, y `GUIDE.md` es su guía: cuándo usarla, qué adaptar y qué no quitar. Puede llevar más ficheros de texto, para que los lean los agentes de sus pasos.
- **Dónde se deja.** En `.koecode/plan-templates/` de la carpeta raíz del proyecto, y viaja con su repositorio. O en la carpeta de plantillas del motor, y vale para todos tus proyectos. Si varias tienen el mismo nombre, se usa la del proyecto, y si no la del motor.
- **Cómo se escribe.** Pídesela a una sesión del proyecto: conoce la forma exacta del esqueleto y dónde está cada carpeta. Deja en cada bloque su contrato y su revisión: sin ellos el plan acaba sin revisar. Una plantilla mal escrita no se usa, y el agente te dice por qué.

## Koe, el orquestador

**Koe** es una sesión especial que no pertenece a ningún proyecto: vive en la franja del zorro, al pie de la lista de sesiones, y cada motor tiene el suyo. Ve el estado de todas tus sesiones y proyectos, crea y ajusta proyectos, repasa lo que ha hecho cada sesión, prepara planes contigo, reparte trabajo enviando mensajes a las sesiones y guarda el conocimiento global (mira [Base de conocimiento](koe-guide:knowledge)). Tiene memoria propia, que se conserva entre conversaciones.

Háblale como a un jefe de proyecto: «¿cómo van mis proyectos?», «encárgale a la sesión de la web que revise los formularios y avísame cuando acabe». Más en [Koe por su cuenta](koe-guide:koe).
