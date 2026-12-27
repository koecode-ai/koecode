# Android permissions

Check the [app manifest](../../app/src/main/AndroidManifest.xml) and the
merged release manifest, which also includes library declarations.

- Internet and network state support connections and reconnection.
- Camera access lets the user scan a pairing code. Test PIN pairing
  on the local network with camera access denied.
- Recording, audio settings and the microphone foreground service
  support voice input and route changes. Test text input with recording denied.
- Notification permission controls alert display. Test live session
  updates separately from system notifications.
