Toca **una vez** el botón de la onda ![](sf:waveform) y la conversación sigue sola, turno a turno: hablas, haces una pausa, el agente trabaja y te contesta en voz alta. Es una conversación, no un botón que se mantiene pulsado. Para terminar, toca **«Finalizar»**.

## Activar y apagar la voz

1. Toca una vez el botón redondo de la onda ![](sf:waveform), abajo a la derecha de la sesión.
2. Tras un momento de carga suena un tono: ya te escucha.
3. Mientras la voz está activa, el botón se convierte en **«Finalizar»**, con un medidor del nivel del micro. Tócalo para apagar la voz.

::: ios
> **Ojo:** no lo mantengas pulsado ni lo toques tras cada frase. Si lo mantienes 2,5 s se activa el [modo grabación](koe-guide:recording); si te pasa sin querer, toca «Finalizar».
:::

::: desktop
> **Ojo:** la primera vez, la barra ofrece **Descargar** el reconocedor de voz (Parakeet) y la voz. Funcionan sin conexión, en este equipo.
:::

## Cómo va un turno

1. **Hablas** con naturalidad cuando suena el tono. Lo que dices va apareciendo en el chat como tu siguiente mensaje; en otras pestañas, flota sobre la barra. Si prefieres no verlo, desactiva **Mostrar lo que digo mientras hablo** en [Conversación](koe-guide:conversation): se envía igual.
2. **Haces una pausa** y se envía solo: KoeCode transcribe tu frase y se la manda al agente. Suena un tono de enviado.
3. **El agente trabaja**: oirás sonidos suaves mientras usa herramientas.
4. **Te contesta en voz alta**; al acabar suena el tono y vuelve a escucharte.

> **Consejo:** si te corta a mitad de una idea, sube **Ajustes › Conversación › Enviar tras un silencio de**; si tarda en enviar, bájalo. En un dictado largo, pasados 10 s hablando, espera al menos 3 s antes de enviar, para que puedas pararte a pensar.

## Qué indica el color de «Finalizar»

| Color | Qué pasa |
|---|---|
| ![blue](sf:circle.fill) Azul | Te está escuchando: es tu turno. |
| ![green](sf:circle.fill) Verde | Está oyendo tu voz. |
| ![orange](sf:circle.fill) Naranja | Preparándose, transcribiendo, esperando al agente o hablando. No te escucha. |
| ![gray](sf:circle.fill) Gris | Has silenciado el micro. |

Mientras el agente trabaja o habla, el micro está en pausa: **no puedes interrumpirlo hablando**. Usa los botones de la barra.

## Los botones de la barra en modo voz

::: mac desktop
Los botones de voz quedan a la izquierda y **«Finalizar»** a la derecha. En el chat puedes escribir o pegar en el campo del centro y pulsar **Intro**. El micro sigue como estaba y oirás la respuesta si tienes el altavoz activo.

Si estás dictando, la frase y el texto se envían por separado. Si se está leyendo una respuesta, enviar el texto salta esa lectura. En las demás pestañas el borrador queda guardado hasta que vuelvas al chat o termines el modo voz.
:::

::: ios android watch
En modo voz la barra es la misma en todas las pestañas y no tiene campo de texto: los botones a la izquierda y **«Finalizar»** a la derecha. Lo que tenías escrito espera escondido y vuelve al terminar.
:::

| Botón | Qué hace |
|---|---|
| ![](sf:mic.fill) Micrófono | Silencia el micro sin salir del modo voz (por ejemplo, para hablar con alguien a tu lado). |
| ![](sf:speaker.wave.2.fill) Altavoz | Deja de leer las respuestas; tras cada una suena el tono y vuelve a escucharte. |
| ![](sf:stop.fill) Parar | Aparece mientras el agente trabaja y detiene lo que está haciendo, como en el chat. |
| ![](sf:forward.fill) Saltar | Aparece mientras habla y corta la lectura de la respuesta. |

Si silencias el micro mientras se transcribe una frase que ya terminaste, la frase queda en el campo de texto sin enviarse. Si estabas contestando a un permiso, este sigue pendiente.

::: mac
**Esc** hace lo que toque en cada momento:

| Si… | Esc… |
|---|---|
| está hablando | salta la lectura |
| te está oyendo | descarta lo que estás diciendo |
| hay un permiso pendiente | lo deniega |
| está trabajando | cancela el trabajo |
:::

::: android
La notificación en curso tiene los mismos controles, así que manejas la voz sin abrir la app.
:::

::: ios android
Con el micro silenciado, lo que muestra la voz en la pantalla bloqueada dice **Micrófono silenciado** y, a continuación, lo que hace la sesión: por ejemplo, «Micrófono silenciado · Procesando...».
:::

::: ios
Silenciado, el iPhone deja de grabar y se apaga el punto naranja, pero el modo voz sigue en segundo plano y te lee las respuestas.
:::

> **Ojo:** si el micrófono se pone rojo con una interrogación, solo llega silencio: suele estar silenciado fuera de la app (el coche, unos auriculares, la tapa del portátil cerrada).

## Responder a un permiso

Cuando el agente necesita permiso (editar un archivo, ejecutar un comando…), te dice «Necesito permiso para…» y te ofrece las opciones. Contesta en voz alta:

| Di | Y pasa |
|---|---|
| «Permitir» (o «sí», «vale», «adelante») | Lo permite esta vez. |
| «Siempre» | Lo permite y no vuelve a preguntar por lo mismo. |
| «Cancelar» (o «no») | Lo deniega. |

Si no te entiende, te repite las opciones. Una pregunta con opciones se responde diciendo la opción.

Si lo pide mientras dictas, lo que estabas diciendo no cuenta como respuesta: se queda en el campo de texto y después oyes el permiso.

## Situaciones habituales

- **Trabajo con varias sesiones:** la voz habla con la sesión abierta. Al volver a una con una respuesta sin oír, te la lee; si otra termina con la voz activa, suena un tono corto.
- **Llega una respuesta cuando es tu turno** (un mensaje de otra sesión, el aviso de una tarea de fondo): no te habla encima; te la lee cuando llevas 2 s callado.
- **Bloqueo el móvil o cambio de app:** la voz sigue, con la pantalla bloqueada o la app en segundo plano.
- **Paso a otro dispositivo:** activar la voz en uno la apaga en el otro.
- **Lo que oye no va para el agente** (hablas con otra persona, suena la tele): tras dos mensajes seguidos así, el agente apaga el modo voz él solo. Suena un tono de cierre y el chat dice que lo ha cerrado el agente y por qué; actívalo de nuevo cuando quieras.
- **Quiero apagar la voz sin tocar nada:** di «cierra el modo voz», a Koe o a cualquier sesión, y el agente lo apaga en el dispositivo desde el que hablas.
- **Me quito los auriculares Bluetooth:** el modo voz se apaga, para no seguir por el altavoz (salvo que otro dispositivo, como el coche, tome la conversación).
- **Prefiero escribir:** usa el campo **Escribe al agente** debajo del chat, o la terminal del agente (mira [Dentro de una sesión](koe-guide:session)).

## Ajustes de la voz

El idioma, las voces, los sonidos, la pausa antes de enviar y las descargas se eligen en [Conversación](koe-guide:conversation).
