Cuando un plan está en marcha, sus agentes compilan y prueban tu proyecto en copias de trabajo propias. KoeCode les da dos carpetas y vigila el disco para que un plan nunca lo llene.

## Las dos carpetas

- **La carpeta de compilación**, `$KOECODE_BUILD_DIR`: una por copia de trabajo, dentro de la carpeta del plan. Los siguientes pasos de esa copia también la usan, así que las compilaciones siguen siendo incrementales, y se borra cuando el plan se integra, se archiva o se elimina.
- **La carpeta temporal**, `$TMPDIR`: una por agente, que se borra cuando el agente termina.
- Un plan tiene una copia de trabajo para el plan y otra para cada paso que la tiene propia, como los que trabajan a la vez que otros. Los pasos que van uno detrás de otro comparten copia y carpeta de compilación.
- KoeCode no sabe nada de tus herramientas de compilación: no cambia sus ajustes ni sus cachés. Las cachés compartidas que no dependen de dónde está el código siguen compartidas entre planes, igual que en tu máquina.

## Qué debe decir tu proyecto

Algunas herramientas escriben, fuera del proyecto, una carpeta por cada copia del proyecto, con el nombre de su ruta: por ejemplo, la DerivedData de Xcode. Cada copia de trabajo de un plan dejaría una, y se van sumando.

- En las instrucciones de tu proyecto para los agentes (su `CLAUDE.md` o `AGENTS.md`), di que durante un plan esa salida va a `$KOECODE_BUILD_DIR`, con la opción propia de cada herramienta.
- Mejor aún, compila y prueba con los scripts del proyecto, y haz que usen `$KOECODE_BUILD_DIR` cuando esté definida. Así todos los agentes compilan igual, dentro de un plan o fuera.
- Sin `$KOECODE_BUILD_DIR`, los scripts siguen funcionando como siempre.

## El disco

- KoeCode siempre deja libres 20 GB del disco.
- Antes de arrancar un agente, mira el espacio libre y cuánto creció la última compilación de esa copia de trabajo, y solo lo arranca si cabe junto a lo que aún pueden escribir los agentes que ya están en marcha.
- Una compilación que nunca se ha medido arranca sola en su disco, así que las primeras compilaciones de un proyecto van una detrás de otra. A partir de ahí, KoeCode recuerda cuánto ocupa cada compilación, también para los planes siguientes.
- Si no hay sitio mientras otros agentes trabajan, el plan muestra **Esperando disco** y sigue solo en cuanto lo hay: KoeCode vuelve a mirar cada minuto y cada vez que termina un agente.
- Si no hay sitio ni siquiera sin nada más en marcha, el plan muestra **Pausado por falta de disco**. Libera espacio y reanúdalo.
