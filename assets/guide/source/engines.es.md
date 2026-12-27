Un **motor** es el programa que ejecuta tus sesiones: arranca los agentes, guarda las conversaciones, los proyectos, las tareas y los planes. La app solo se conecta a él y lo muestra. Por eso una sesión sigue trabajando aunque cierres la app, y el móvil ve lo mismo que tu ordenador.

El motor viene con la app de KoeCode en un ordenador Mac, Windows o Linux, o corre solo como servicio en un ordenador o un servidor.

## El motor de este equipo y los de otros

::: mac desktop
| Motor | Qué es |
|---|---|
| **Este equipo** | El que trae la app. Siempre sale el primero de la lista y la app lo arranca si no está en marcha. |
| **Otros equipos** | Un motor de otro equipo o de un servidor, que añades con **Añadir motor**. |

Las sesiones de cada motor salen en la barra lateral, en su grupo.
:::

::: ios android
Un móvil o una tableta no tiene motor propio: se conecta a los motores que vincules con él, y sus sesiones comparten una lista.
:::

Cómo añadir un motor, y cómo funcionan varios juntos: [Móviles y otros dispositivos](koe-guide:devices).

## Abrir la ficha de un motor

::: mac desktop
En **Ajustes › Motores**, pulsa un motor para ver su estado, su versión y sus acciones: cambiarle el nombre o el color, reiniciarlo o quitar el motor de otro equipo (quitarlo no borra nada en él). El motor de este equipo se actualiza con la app.

En la ficha del motor de este equipo, **Dispositivos vinculados** muestra los móviles, tabletas y equipos que pueden entrar. **Vincular dispositivo** añade uno, **Desvincular…** quita uno y **Desvincular todos…** los quita todos.
:::

::: mac
- **Agente de inicio:** **Abrir Ítems de inicio** te lleva a los ajustes del sistema, donde permites que el motor siga en marcha al salir de la app.
- **Registro del motor:** **Mostrar el log** enseña el archivo donde el motor apunta lo que hace. Sirve para investigar un fallo.
:::

::: ios
En **Ajustes › Motores**, toca el botón de información ![](sf:info.circle) junto al motor.
:::

::: android
En **Ajustes › Motores**, toca el motor. Puedes editar el nombre y el color, consultar su versión y su huella, actualizarlo si lo admite y reiniciarlo. **Conexiones que acepta** muestra las direcciones y el relé de cada vía activa. Si vas a cortar la conexión actual, verás un aviso. En **Conexión** verás si la vía es directa o por relé. Si pierdes la conexión, verás cuándo te conectaste por última vez y podrás cambiar la dirección solo para esta app y reintentar.
:::

Los ajustes de **Agentes** y de **Koe** son de cada motor: con varios motores, elige el motor arriba de esas páginas.

## Comprobar por dónde conectas

::: desktop
En **Motor**, escribe el nombre y pulsa Intro para guardarlo o Escape para cancelar. El color y el nombre se comparten con los demás dispositivos. Si el motor es remoto, **Conexión** indica cómo has entrado. Aquí puedes consultar la huella, actualizar el motor si lo admite y reiniciarlo.

Cuando hay una versión nueva de un motor remoto, pulsa **Actualizar** junto a **Versión**. En Linux, **Mantener el motor con la sesión cerrada** permite que tus sesiones sigan trabajando al salir del escritorio.

Para editar la dirección alternativa, pulsa **Añadir…** o **Cambiar…**. Borra el valor y guarda para quitarla.

En **Conexiones que acepta**, cada interruptor muestra sus opciones al activarlo. **Desde tu red** incluye las direcciones con su puerto y la **Dirección alternativa** que compartes con los demás. **Desde cualquier red** permite cambiar el relé. Si vas a cortar la vía que estás usando, la app te avisa antes.

Sin conexión, puedes cambiar la dirección que usa solo esta app y reintentar. **Desvincular este motor…** conserva las sesiones en el motor. Para usarlo otra vez necesitas vincularlo de nuevo.
:::

::: mac ios
En la ficha de un motor vinculado, **Conexión** indica si la vía es directa o por relé. Si se corta, **Última conexión** muestra cuándo se conectó por última vez.

:::

::: mac
- **Este equipo** indica que usas el motor del propio ordenador.
:::

::: mac ios
En **Motor** puedes editar el nombre y el color, consultar la huella y reiniciar el motor. Si hay una actualización para un motor remoto, pulsa **Actualizar ahora**. En **Conexiones que acepta**, activa **Desde tu red** para ver las direcciones y cambiar la **Dirección alternativa** para todos los dispositivos. Si el motor está sin conexión, puedes editar la dirección que usa solo esta app pulsando **Cambiar…** junto a **Dirección**.
:::

## Recuperar la conexión

El arco gris alrededor del avatar indica que la app intenta conectar o reconectar. Si falla, verás un aro rojo fijo, incluso durante los reintentos. Pulsa el avatar para ver el motivo o abrir **Detalles del motor**. Pulsa fuera para cerrar el aviso.

Puedes seguir leyendo la conversación, la terminal y los paneles ya cargados y dejar un mensaje en cola. Al conectar vuelve el color de la sesión.

- **No se puede conectar con el motor**. Comprueba que su equipo está encendido y tiene red. Solo en este caso la app sigue intentándolo sola. **Reintentar** lo intenta ahora.
- **Hay que volver a vincular este motor**. Si el motor ha retirado el acceso o la app no reconoce su certificado, comprueba la identidad del motor y usa **Volver a vincular…** con un código nuevo.
- **Este motor necesita actualizarse**. Actualiza KoeCode en el ordenador del motor y pulsa **Reintentar**.
::: mac desktop
- **El motor no ha podido arrancar**. Pulsa **Reintentar** para volver a arrancarlo en este equipo.
:::

Si el aviso dice **Actualiza KoeCode**, actualiza la app de este dispositivo.

::: ios
**Actualizar** abre el App Store.
:::

::: android
**Actualizar** abre Google Play.
:::

::: mac
**Actualizar** abre la descarga de la imagen de disco de KoeCode (.dmg).
:::

::: desktop
**Actualizar** abre la sección de descargas de la web de KoeCode.
:::

Si un plan en pausa o una sesión bloqueada indica **Sin conexión** pero el motor sigue conectado, es el agente el que no puede llegar a su servicio.

## Moverte por Ajustes

::: mac
Arriba, en la isla junto al título, Ajustes enseña dónde estás con unas migas: el engranaje y, por ejemplo, **Ajustes › Motores › Mac mini**. La última, en negrita, es la página que ves; pulsa una de las anteriores para subir a ese nivel.

- A la izquierda de las migas, el botón de atrás ![](sf:chevron.left) te devuelve a donde estabas, un paso cada vez, y su ayuda dice a dónde (**Volver a** y el sitio). Si abriste un motor desde **Detalles del motor** de una sesión, atrás te lleva de vuelta a esa sesión, y desde la primera página de Ajustes sales a donde estabas.
- **Esc** o **⌘[** hacen lo mismo que atrás, salvo mientras escribes en un campo o con un diálogo abierto.
- Mantén pulsado el botón de atrás, o haz clic derecho en él, para ver todos los sitios por los que has pasado, el más cercano primero, y elegir uno para ir directo.
- Cambiar de apartado en la barra lateral, que se titula **Ajustes**, no se acumula: atrás vuelve a donde estabas antes de abrir Ajustes.
:::

::: ios
En el iPad, Ajustes enseña arriba, en la isla junto al título, dónde estás con unas migas: el engranaje y, por ejemplo, **Ajustes › Motores › Mac mini**. La última, en negrita, es la página que ves; toca una de las anteriores para subir a ese nivel.

- A la izquierda de las migas, el botón de atrás ![](sf:chevron.left) te devuelve a donde estabas, un paso cada vez (**Volver a** y el sitio). Desde la primera página de Ajustes sales a la sesión en la que estabas.
- Con un teclado físico, **Esc** hace lo mismo que atrás, salvo mientras escribes en un campo o con un diálogo abierto.
- Mantén pulsado el botón de atrás para ver todos los sitios por los que has pasado, el más cercano primero, y elegir uno para ir directo.
- El engranaje del pie de la barra lateral solo abre Ajustes. Un motor se abre como una página más, y vuelves con atrás.
:::

::: desktop
Arriba, en la isla del centro, Ajustes enseña dónde estás con unas migas: el engranaje y, por ejemplo, **Ajustes › Motores › studio**. La última es la página que ves; pulsa una de las anteriores para subir a ese nivel.

- A la izquierda de las migas, el botón de atrás ![](sf:chevron.left) te devuelve a donde estabas, un paso cada vez, y su ayuda dice a dónde (**Volver a** y el sitio). Si abriste un motor desde **Detalles del motor** de una sesión, atrás te lleva de vuelta a esa sesión, y desde la primera página de Ajustes sales a donde estabas.
- **Esc** o **Alt+←** hacen lo mismo que atrás, salvo mientras escribes en un campo o con un diálogo abierto.
- Mantén pulsado el botón de atrás, o haz clic derecho en él, para ver todos los sitios por los que has pasado, el más cercano primero, y elegir uno para ir directo.
- Cambiar de apartado en la barra lateral no se acumula: atrás vuelve a donde estabas antes de abrir Ajustes.
:::

::: android
En una tableta, los apartados de **Ajustes** quedan a la izquierda. En un móvil, toca **Motores** en la lista de apartados.

- En el móvil, desde la ficha vuelves a **Motores** y después a **Ajustes**.
- En la tableta, cambiar de apartado en la lista no se acumula: atrás vuelve a donde estabas antes de abrir Ajustes.
:::
