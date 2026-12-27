Las sesiones pueden mandarse mensajes: una le encarga trabajo a otra, o Koe reparte tareas entre tus proyectos, sin que tengas que copiar y pegar.

## Encargar algo a otra sesión

No hay botón de enviar: pídeselo a un agente.

- «Pídele a la sesión de la web que actualice el formulario de contacto.»
- «Cuando la sesión de la API termine, avísame.»

Cada sesión se localiza por su nombre (la principal, por el del proyecto). Si la sesión de destino está cerrada, el agente puede arrancarla en segundo plano para dejarle el encargo.

- El mensaje llega aunque la otra sesión esté trabajando: lo lee entre una herramienta y la siguiente.
- La sesión que lo recibe sabe que viene de otra sesión y no de ti: con él no puede aprobar permisos.

## Qué ves

- Tarjetas **Mensaje de…** y **Mensaje a…** en la conversación, plegadas si son largas (**Ver más**). Se ven en todas las apps.
- «Avísame cuando termine», cuando una sesión pide que le avisen al terminar otra.
- **Mensaje de KoeCode** o **Mensaje de una tarea en segundo plano**: avisos que la app o Claude Code escriben en la conversación (por ejemplo, de un plan), para que no parezcan tuyos.

Si la sesión que recibe el mensaje es la de tu voz, no se lee el mensaje en voz alta: solo la respuesta de su agente.

## Mensajes esperando a una sesión

Mientras una sesión está ocupada, lo que le envían espera su turno. Encima del campo de mensaje de su chat, una línea dice cuántos son y de quién, como **2 mensajes esperando: de Billing, Koe**. Tócala o haz clic en ella para ver cada uno: quién lo envió, cuándo, el principio del mensaje y cuándo entra (**Se envía cuando respondas**, **Se envía cuando la sesión acabe su turno**…).

- La línea se actualiza sola y desaparece cuando no queda nada esperando.
- Si tu motor no muestra la línea, es que aún no informa de sus mensajes en espera.

## Mensajes de Koe

Cuando pides a Koe que le pase algo a una sesión («dile a Billing que despliegue en staging»), le llega como un mensaje de Koe, igual que cualquier mensaje entre sesiones. En el chat de la sesión lleva el zorro 🦊 delante del nombre, para que veas de un vistazo lo que vino de Koe.

La sesión lo toma como un mensaje de otra sesión, no tuyo: con él no puede aprobar permisos. Lo que Koe hace por su cuenta, y lo que siempre te deja a ti, está en la página [Koe por su cuenta](koe-guide:koe).

## Aprobar un mensaje retenido

Según los permisos de cada sesión, Claude Code puede retener un mensaje hasta que lo apruebes. La sesión indica «Mensaje de otra sesión pendiente de aprobar», aparece en **Lo que te espera** como un permiso y te llega un aviso.

1. Abre esa sesión.
2. Apruébalo **en su terminal**: la app no puede hacerlo por ti.

> **Ojo:** si no lo apruebas en unos 5 minutos, caduca y la sesión que lo envió se entera.

## Requisitos

Entre sesiones de Claude Code usa la mensajería propia de Claude Code, que tienen todas las versiones con las que funciona KoeCode.
