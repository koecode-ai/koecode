// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.files

/**
 * How the viewer shows a file that `files.read` does not give whole (binary, too large, or an image it cannot
 * decode): inside the app, or with another app of the device («Abrir con…»). Decided by the file's extension, as
 * the engine decides what is an image; the content is not looked at.
 */
enum class FilePreview {
    /** Its pages, with the system's PDF renderer. */
    Pdf,

    /** A large image, decoded from the downloaded copy. */
    Image,

    /** The system's player, with the picture. */
    Video,

    /** The system's player, with the file's name. */
    Audio,

    /** Any other type: offered to the device's apps («Abrir con…»), downloaded only when asked. */
    OpenWith,
    ;

    /** Whether it is shown inside the app, and so downloaded as soon as the file opens. */
    val inside: Boolean get() = this != OpenWith

    companion object {
        /** What the viewer does with the file at [path]. */
        fun of(path: String): FilePreview {
            val extension = extensionOf(path)
            return when {
                extension == "pdf" -> Pdf
                extension in IMAGES -> Image
                extension in VIDEOS -> Video
                extension in AUDIOS -> Audio
                else -> OpenWith
            }
        }

        /** The engine's image extensions (`files.read`'s `image`). */
        private val IMAGES = setOf("png", "jpg", "jpeg", "gif", "bmp", "tiff", "tif", "heic", "heif", "webp", "ico", "svg")
        private val VIDEOS = setOf("mp4", "m4v", "webm", "mkv", "3gp", "mov")
        private val AUDIOS = setOf("mp3", "m4a", "aac", "wav", "ogg", "oga", "opus", "flac")
    }
}

/** The lower-case extension of [path]'s name, without the dot; empty when it has none. */
fun extensionOf(path: String): String {
    val name = nameOf(path)
    val dot = name.lastIndexOf('.')
    return if (dot <= 0) "" else name.substring(dot + 1).lowercase()
}

/**
 * The MIME type the device's apps are offered the file at [path] as («Abrir con…»), by its extension; [system]
 * is the platform's table (`MimeTypeMap`), asked for what this one does not list. Unknown:
 * `application/octet-stream`.
 */
fun mimeTypeOf(path: String, system: (String) -> String? = { null }): String {
    val extension = extensionOf(path)
    return MIME_TYPES[extension] ?: extension.takeIf(String::isNotEmpty)?.let(system) ?: OCTET_STREAM
}

const val OCTET_STREAM = "application/octet-stream"

private val MIME_TYPES = mapOf(
    "pdf" to "application/pdf",
    "doc" to "application/msword",
    "docx" to "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
    "xls" to "application/vnd.ms-excel",
    "xlsx" to "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
    "ppt" to "application/vnd.ms-powerpoint",
    "pptx" to "application/vnd.openxmlformats-officedocument.presentationml.presentation",
    "odt" to "application/vnd.oasis.opendocument.text",
    "ods" to "application/vnd.oasis.opendocument.spreadsheet",
    "odp" to "application/vnd.oasis.opendocument.presentation",
    "rtf" to "application/rtf",
    "pages" to "application/vnd.apple.pages",
    "numbers" to "application/vnd.apple.numbers",
    "key" to "application/vnd.apple.keynote",
    "epub" to "application/epub+zip",
    "zip" to "application/zip",
    "csv" to "text/csv",
    "txt" to "text/plain",
    "log" to "text/plain",
    "md" to "text/markdown",
    "json" to "application/json",
    "html" to "text/html",
    "png" to "image/png",
    "jpg" to "image/jpeg",
    "jpeg" to "image/jpeg",
    "gif" to "image/gif",
    "bmp" to "image/bmp",
    "webp" to "image/webp",
    "heic" to "image/heic",
    "heif" to "image/heif",
    "tif" to "image/tiff",
    "tiff" to "image/tiff",
    "ico" to "image/x-icon",
    "svg" to "image/svg+xml",
    "mp4" to "video/mp4",
    "m4v" to "video/mp4",
    "webm" to "video/webm",
    "mkv" to "video/x-matroska",
    "3gp" to "video/3gpp",
    "mov" to "video/quicktime",
    "mp3" to "audio/mpeg",
    "m4a" to "audio/mp4",
    "aac" to "audio/aac",
    "wav" to "audio/wav",
    "ogg" to "audio/ogg",
    "oga" to "audio/ogg",
    "opus" to "audio/opus",
    "flac" to "audio/flac",
)

/** A time in a player, from milliseconds: «0:07», «12:34», «1:02:03» (never negative). */
fun mediaTime(millis: Long): String {
    val seconds = millis.coerceAtLeast(0) / 1000
    val (h, m, s) = Triple(seconds / 3600, seconds / 60 % 60, seconds % 60)
    return if (h > 0) String.format(java.util.Locale.ROOT, "%d:%02d:%02d", h, m, s) else String.format(java.util.Locale.ROOT, "%d:%02d", m, s)
}
