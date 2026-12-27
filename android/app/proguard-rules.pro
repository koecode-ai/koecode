# R8 rules of the app (release, and the local minified build that tests it: docs/release/signing.md).
# Library modules ship their own consumer rules. What is loaded by name, through reflection or from native code,
# reviewed library by library, and checked running by scripts/minified-smoke.sh:
#
#   - sherpa-onnx (Silero VAD, Parakeet; JNI): the rule below, its AAR brings none;
#   - koewire: its own code uses no reflection, but msgpack-core, under it, loads its buffers by name: below;
#   - Termux's terminal (third_party/termux-terminal): our copy has no native code and no reflection, no rule;
#   - CameraX and zxing-cpp (the QR scanner): their AARs bring their rules (zxing-cpp: -keep class zxingcpp.**);
#   - kotlinx.serialization (the navigation's routes, the alert memory): its rules come in its jar.

# sherpa-onnx (Silero VAD, Parakeet): its JNI code reads the config classes' fields and calls back into Kotlin by
# name, so none of them may be renamed or removed.
-keep class com.k2fsa.sherpa.onnx.** { *; }

# msgpack-core (koewire's MessagePack frames): MessageBuffer's static initializer picks its implementation
# with Class.forName("org.msgpack.core.buffer.MessageBufferU" on Android, or …MessageBuffer/…MessageBufferBE) and
# takes its (byte[], int, int) and (ByteBuffer) constructors by reflection. Without this the first KoeWire message
# fails with ClassNotFoundException (found by the minified smoke test).
-keep class org.msgpack.core.buffer.MessageBuffer,
            org.msgpack.core.buffer.MessageBufferU,
            org.msgpack.core.buffer.MessageBufferBE {
    <init>(byte[], int, int);
    <init>(java.nio.ByteBuffer);
}
# Kept, MessageBuffer reaches DirectBufferAccess, which names the JDK's sun.nio.ch.DirectBuffer: Android has none
# (the debug build lacks it as well), and msgpack takes the universal buffer there.
-dontwarn sun.nio.ch.DirectBuffer
