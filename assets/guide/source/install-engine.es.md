Instala el motor por separado para trabajar en un equipo sin interfaz gráfica. Si ya usas la app de KoeCode en ese equipo, la app incluye el motor.

## Prepara el servidor

Entra con el usuario propietario de tus proyectos. En Linux necesitas un sistema x86 o ARM de 64 bits con systemd, OpenSSL 3, curl y sha256sum. También puedes usar un Mac sin la app.

Instala Git y [un agente de programación](koe-guide:agents). Inicia sesión en el agente y ejecútalo una vez en esa misma terminal.

## Instala el motor

Ejecuta `curl -fsSL --proto-default https get.koecode.ai/install.sh | sh` con tu usuario habitual.

El instalador coloca el motor en `~/.local/bin`, comprueba el equipo y arranca un servicio de usuario. Si la terminal no encuentra koecode, añade esa carpeta al PATH.

En Linux, si el instalador avisa de que el servicio se detendrá al cerrar sesión, pide al administrador que active la opción linger para tu usuario.

## Conecta la app

Escanea el código QR con la app de tu [móvil o tableta](koe-guide:devices). Mantén el código en privado. Un dispositivo vinculado puede ejecutar órdenes con los permisos de tu usuario.

Ejecuta `koecode pair` para obtener otro código. Si no consigues conectar, ejecuta `koecode doctor` en el servidor y comprueba el servicio y el inicio de sesión del agente.
