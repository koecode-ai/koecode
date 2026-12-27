// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.testing.engine.domain

import java.io.ByteArrayOutputStream
import java.nio.ByteBuffer
import java.nio.ByteOrder
import java.util.zip.ZipEntry
import java.util.zip.ZipOutputStream

/**
 * The files the demo folder has for the files' viewer, made here (or, the video and the audio, by
 * resources/…/demo/make-media.sh with ffmpeg): nothing taken from elsewhere. Each is what `files.read` gives as
 * `binary` or `too_large`, so a client reads it with `files.read_range`.
 */
object DemoViewerFiles {

    /** A PDF of [pages] pages, each with its number, a coloured band and, with [picture], a [picture]² px image. */
    fun pdf(pages: Int, picture: Int = 0): ByteArray {
        val objects = mutableListOf<ByteArray>()
        fun add(body: ByteArray): Int {
            objects += body
            return objects.size
        }
        fun add(body: String): Int = add(body.toByteArray(Charsets.ISO_8859_1))

        val catalog = add("") // filled in once the pages exist
        val pagesId = add("")
        val font = add("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>")
        val kids = (1..pages).map { number ->
            val image = if (picture > 0) add(stream("/Type /XObject /Subtype /Image /Width $picture /Height $picture /ColorSpace /DeviceRGB /BitsPerComponent 8", pattern(picture, number))) else 0
            val drawing = buildString {
                append("0.04 0.52 1 rg 56 700 500 60 re f\n")
                append("BT /Sans 28 Tf 1 1 1 rg 72 720 Td (Página $number de $pages) Tj ET\n")
                append("BT /Sans 14 Tf 0 0 0 rg 56 660 Td (Un documento de prueba del visor de ficheros de KoeCode.) Tj ET\n")
                for (line in 0 until 20) append("0.85 0.88 0.92 rg 56 ${620 - line * 24} ${500 - (line * 37 + number * 53) % 200} 10 re f\n")
                if (image != 0) append("q 400 0 0 400 106 120 cm /Im Do Q\n")
            }
            val content = add(stream("", drawing.toByteArray(Charsets.ISO_8859_1)))
            val xobject = if (image != 0) "/XObject << /Im $image 0 R >>" else ""
            add("<< /Type /Page /Parent $pagesId 0 R /MediaBox [0 0 612 792] /Resources << /Font << /Sans $font 0 R >> $xobject >> /Contents $content 0 R >>")
        }
        objects[catalog - 1] = "<< /Type /Catalog /Pages $pagesId 0 R >>".toByteArray(Charsets.ISO_8859_1)
        objects[pagesId - 1] = "<< /Type /Pages /Kids [${kids.joinToString(" ") { "$it 0 R" }}] /Count $pages >>".toByteArray(Charsets.ISO_8859_1)

        val out = ByteArrayOutputStream()
        fun write(text: String) = out.write(text.toByteArray(Charsets.ISO_8859_1))
        write("%PDF-1.4\n%âãÏÓ\n")
        val offsets = objects.mapIndexed { index, body ->
            val offset = out.size()
            write("${index + 1} 0 obj\n")
            out.write(body)
            write("\nendobj\n")
            offset
        }
        val xref = out.size()
        write("xref\n0 ${objects.size + 1}\n0000000000 65535 f \n")
        offsets.forEach { write("%010d 00000 n \n".format(it)) }
        write("trailer\n<< /Size ${objects.size + 1} /Root $catalog 0 R >>\nstartxref\n$xref\n%%EOF\n")
        return out.toByteArray()
    }

    private fun stream(dictionary: String, data: ByteArray): ByteArray = ByteArrayOutputStream().apply {
        write("<< $dictionary /Length ${data.size} >>\nstream\n".toByteArray(Charsets.ISO_8859_1))
        write(data)
        write("\nendstream".toByteArray(Charsets.ISO_8859_1))
    }.toByteArray()

    /** [size]² RGB pixels: diagonal bands whose colours change with [seed]. */
    private fun pattern(size: Int, seed: Int): ByteArray {
        val pixels = ByteArray(size * size * 3)
        for (y in 0 until size) for (x in 0 until size) {
            val band = ((x + y) / 48 + seed) % 3
            val i = (y * size + x) * 3
            pixels[i] = (if (band == 0) 0x0A else 0x4F).toByte()
            pixels[i + 1] = (if (band == 1) 0xA6 else 0x84).toByte()
            pixels[i + 2] = 0xFF.toByte()
        }
        return pixels
    }

    /**
     * A 24-bit BMP of [width] × [height] px (over files.read's 10 MB for an image from 1830 × 1830 px): sky blue
     * at the top to the brand's blue at the bottom, a grid every 100 px and a white circle in the middle, so a
     * zoom shows sharp detail.
     */
    fun bmp(width: Int, height: Int): ByteArray {
        val row = (width * 3 + 3) / 4 * 4
        val buffer = ByteBuffer.allocate(54 + row * height).order(ByteOrder.LITTLE_ENDIAN)
        buffer.put('B'.code.toByte()).put('M'.code.toByte()).putInt(54 + row * height).putInt(0).putInt(54)
        buffer.putInt(40).putInt(width).putInt(height).putShort(1).putShort(24).putInt(0).putInt(row * height).putInt(2835).putInt(2835).putInt(0).putInt(0)
        val radius = minOf(width, height) / 4
        for (fromBottom in 0 until height) {
            val y = height - 1 - fromBottom
            val start = buffer.position()
            for (x in 0 until width) {
                val dx = x - width / 2
                val dy = y - height / 2
                val ring = dx * dx + dy * dy
                val (r, g, b) = when {
                    x % 100 < 2 || y % 100 < 2 -> Triple(255, 255, 255)
                    ring in (radius - 6) * (radius - 6)..radius * radius -> Triple(255, 255, 255)
                    else -> Triple(10 + 70 * (height - y) / height, 132 + 34 * (height - y) / height, 255)
                }
                buffer.put(b.toByte()).put(g.toByte()).put(r.toByte())
            }
            repeat(row - (buffer.position() - start)) { buffer.put(0) }
        }
        return buffer.array()
    }

    /** A Word document (OOXML) with a title and two paragraphs. */
    fun docx(title: String, paragraphs: List<String>): ByteArray {
        fun paragraph(text: String, bold: Boolean = false) =
            "<w:p><w:r>${if (bold) "<w:rPr><w:b/><w:sz w:val=\"36\"/></w:rPr>" else ""}<w:t xml:space=\"preserve\">$text</w:t></w:r></w:p>"
        val parts = linkedMapOf(
            "[Content_Types].xml" to """<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>""",
            "_rels/.rels" to """<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>""",
            "word/document.xml" to """<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>${paragraph(title, bold = true)}${paragraphs.joinToString("") { paragraph(it) }}</w:body></w:document>""",
        )
        val out = ByteArrayOutputStream()
        ZipOutputStream(out).use { zip ->
            parts.forEach { (name, xml) ->
                zip.putNextEntry(ZipEntry(name))
                zip.write(xml.toByteArray())
                zip.closeEntry()
            }
        }
        return out.toByteArray()
    }

    /** A file of resources/ai/koecode/testing/engine/demo/ (make-media.sh). */
    fun resource(name: String): ByteArray =
        checkNotNull(DemoViewerFiles::class.java.getResourceAsStream("/ai/koecode/testing/engine/demo/$name")) { "no demo file $name" }
            .use { it.readBytes() }
}
