// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.text

import kotlin.test.Test
import kotlin.test.assertEquals

/** [MarkdownText.plain] with answers as Koe writes them: the marks go, every word stays. */
class MarkdownTextTest {
    private fun plain(text: String) = MarkdownText.plain(text)

    @Test
    fun `emphasis loses its marks`() {
        assertEquals(
            "He revisado la rama y está lista para integrar. Solo falta que la pruebes en el Pixel.",
            plain("He revisado la rama y **está lista para integrar**. Solo falta que _la pruebes_ en el *Pixel*."),
        )
        assertEquals("Es muy importante y ya no vale.", plain("Es **muy _importante_** y ~~ya no~~ vale."))
        assertEquals("Hecho.", plain("__Hecho.__"))
    }

    @Test
    fun `headings, bullets, numbers and quotes lose their marks and keep their lines`() {
        val koe = """
            ## Resumen del día
            Tienes tres sesiones abiertas:
            - **KoeCode**: trabajando en la voz.
            * Orbit Docs, esperando tu respuesta.
            1. Primero, prueba el APK.
            2) Después, dime si lo integro.
            - [x] El chat
            - [ ] La voz
            > Ojo: el emulador sigue encendido.
        """.trimIndent()
        assertEquals(
            listOf(
                "Resumen del día",
                "Tienes tres sesiones abiertas:",
                "KoeCode: trabajando en la voz.",
                "Orbit Docs, esperando tu respuesta.",
                "Primero, prueba el APK.",
                "Después, dime si lo integro.",
                "El chat",
                "La voz",
                "Ojo: el emulador sigue encendido.",
            ),
            plain(koe).lines(),
        )
    }

    @Test
    fun `code keeps its text without backticks or fences, and nothing in it reads as markdown`() {
        assertEquals("Cambié parse_args en main.kt y el test pasa.", plain("Cambié `parse_args` en `main.kt` y el test **pasa**."))
        assertEquals("Usa a`b aquí.", plain("Usa ``a`b`` aquí."))
        assertEquals("Mira **esto**: x = 2 * 3", plain("Mira `**esto**`: `x = 2 * 3`"))
        assertEquals(
            "Lánzalo así:\n./gradlew test --tests '*Voice*'\n# no es un título\nY ya está.",
            plain("Lánzalo así:\n```bash\n./gradlew test --tests '*Voice*'\n# no es un título\n```\nY ya está."),
        )
    }

    @Test
    fun `code between triple backticks on one line is inline code, not a fence`() {
        assertEquals("npm test\nY luego esto y aquello.", plain("```npm test```\nY luego **esto** y *aquello*."))
    }

    @Test
    fun `a compact table separator and a link with parentheses read well`() {
        assertEquals("a, b\n1, 2", plain("|a|b|\n|:-|:-:|\n|1|2|"))
        assertEquals("Mira Foo.", plain("Mira [Foo](https://es.wikipedia.org/wiki/Foo_(bar))."))
    }

    @Test
    fun `a link or an image keeps its text, not its address`() {
        assertEquals(
            "Abrí la tarea 1a2b3c4d y la captura del chat.",
            plain("Abrí [la tarea 1a2b3c4d](https://koecode.app/tasks/1a2b3c4d) y ![la captura del chat](shot.png)."),
        )
    }

    @Test
    fun `a table reads as its cells, without separators or rules`() {
        assertEquals(
            "Rama, Estado\nandroid/chat, aprobada\n\nPor encima.",
            plain("| Rama | Estado |\n|---|:---:|\n| android/chat | **aprobada** |\n\n---\nPor encima."),
        )
    }

    @Test
    fun `what is not markdown is left as it is`() {
        val text = "snake_case_name, 2 * 3 * 4, a*b*c, el 50% de *, ~/KoeCode y si a < b > c, __init__.py, 2**10, src/**/*.kt y test/*.kt"
        assertEquals(text, plain(text))
        assertEquals("*", plain("*"))
    }
}
