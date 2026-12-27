#!/bin/sh
# SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
# SPDX-License-Identifier: GPL-3.0-or-later
#
# KoeCode engine installer.
#
# Generated from packaging/install.sh.in by packaging/gen-installers.sh: edit that file, not this one.
#
#   curl -fsSL https://get.koecode.ai/install.sh | sh
#   curl -fsSL https://get.koecode.ai/install.sh | sh -s -- --no-service
#
# It detects the system, downloads the release manifest and its
# Ed25519 signature (format: packaging/manifest.md), checks the signature
# (with an OpenSSL able to verify Ed25519; on macOS, the binary's Developer
# ID signature stands in for it when there is none; anywhere else it stops,
# unless --allow-unverified), downloads the binary for
# this platform, checks its size and SHA-256, puts it in ~/.local/bin
# atomically, and then runs `koecode doctor`, `koecode service install` and
# `koecode pair`. It never runs as root. See --help for the options and the
# test variables.

set -u

# The release public keys, from packaging/keys/release.pub: the current key
# and the next one, separated by a space; a manifest signed with either is
# good (UNSET: none yet).
RELEASE_PUBKEYS='LypBhwnA5cWy1vSzu9DqrAjC+MS0RvC4nm0DNzYF+fY= WeRYy5Dxk8oPA/1W4++ZSrFwGx+/BR2JkcB2AMjHzBE='
DEFAULT_BASE='https://get.koecode.ai'

# RFC 8032 §7.1 test 2: key, one-byte message 0x72 ("r") and signature.
# Verifying it tells whether the local openssl can verify Ed25519 at all.
PROBE_PUBKEY='PUAXw+hDiVqStwqnTRt+vJyYLM8uxJaMwM1V8Sr0Zgw='
PROBE_SIG='kqAJqfDUyrhyDoILX2QlQKKye1QWUD+Ps3YiI+vbadoIWsHkPhWZbkWPNhPQ8R2MOHsurrQwKu6wDSkWErsMAA=='
# DER prefix that turns 32 raw Ed25519 bytes into an SPKI public key.
SPKI_PREFIX='MCowBQYDK2VwAyEA'
# The Apple team whose Developer ID signs the macOS binary
# (packaging/sign-darwin.sh, .github/workflows/release.yml).
DEVELOPER_TEAM='QS9964F28L'
# The openssl able to verify Ed25519 (ed25519_capable).
OPENSSL=openssl

# ---------------------------------------------------------------------------
# Messages. The installer's own language rule (the engine itself always
# speaks English): the first of LC_ALL, LC_MESSAGES and LANG that is set
# decides; Spanish when it starts with "es", English otherwise.

LANG_CODE=en
for v in "${LC_ALL:-}" "${LC_MESSAGES:-}" "${LANG:-}"; do
	if [ -n "$v" ]; then
		case "$v" in
		[Ee][Ss]*) LANG_CODE=es ;;
		esac
		break
	fi
done

# text <key>: sets MSG to the printf format of <key> in LANG_CODE.
text() {
	case "$LANG_CODE.$1" in
	es.help) MSG='Instala el motor de KoeCode en ~/.local/bin, lo deja como
servicio de tu usuario y abre el emparejamiento con el iPhone.

Uso:
  curl -fsSL https://get.koecode.ai/install.sh | sh
  curl -fsSL https://get.koecode.ai/install.sh | sh -s -- [opciones]

Opciones:
  -h, --help        Muestra esta ayuda.
  --no-service      Instala solo el binario: ni servicio ni emparejamiento.
  --no-pair         Instala el binario y el servicio, sin emparejar.
  --listen DIR      Dirección TCP del motor (p. ej. :18765) para el servicio
                    y para doctor; por defecto :8765.
  --allow-unverified  Instala aunque no se pueda verificar la firma del
                    manifiesto (sin OpenSSL 3), comprobando solo el SHA-256
                    y el tamaño del binario.

Variables de entorno (para pruebas):
  KOECODE_INSTALL_BASE    Origen del manifiesto y de los binarios, en lugar de
                          https://get.koecode.ai (p. ej. http://127.0.0.1:8099).
  KOECODE_INSTALL_PUBKEY  Clave pública Ed25519 (los 32 bytes en base64) con la
                          que se verifica el manifiesto, en lugar de la de este
                          instalador. Solo junto con KOECODE_INSTALL_BASE.

Necesita curl o wget, y sha256sum o shasum. La firma del manifiesto se
verifica con un OpenSSL capaz (OpenSSL 3, también el de Homebrew); sin él,
el instalador se para, salvo con --allow-unverified. En macOS, además, el
binario tiene que llevar la firma Developer ID de KoeCode (codesign), que
sustituye a la del manifiesto cuando no hay OpenSSL 3.' ;;
	en.help) MSG='Installs the KoeCode engine in ~/.local/bin, runs it as a
service of your user and opens pairing with the iPhone.

Usage:
  curl -fsSL https://get.koecode.ai/install.sh | sh
  curl -fsSL https://get.koecode.ai/install.sh | sh -s -- [options]

Options:
  -h, --help        Show this help.
  --no-service      Install the binary only: no service, no pairing.
  --no-pair         Install the binary and the service, without pairing.
  --listen ADDR     The engine'"'"'s TCP address (e.g. :18765), for the service
                    and for doctor; :8765 by default.
  --allow-unverified  Install even when the manifest signature cannot be
                    verified (no OpenSSL 3), checking only the binary'"'"'s
                    SHA-256 and size.

Environment (for tests):
  KOECODE_INSTALL_BASE    Where the manifest and the binaries are, instead of
                          https://get.koecode.ai (e.g. http://127.0.0.1:8099).
  KOECODE_INSTALL_PUBKEY  Ed25519 public key (its 32 bytes in base64) that
                          verifies the manifest, instead of this installer'"'"'s.
                          Only together with KOECODE_INSTALL_BASE.

It needs curl or wget, and sha256sum or shasum. The manifest signature is
verified with an able OpenSSL (OpenSSL 3, Homebrew'"'"'s too); without one the
installer stops, unless --allow-unverified. On macOS the binary must also
carry KoeCode'"'"'s Developer ID signature (codesign), which stands in for the
manifest'"'"'s when there is no OpenSSL 3.' ;;
	es.banner) MSG='Instalador del motor de KoeCode' ;;
	en.banner) MSG='KoeCode engine installer' ;;
	es.unknown_option) MSG='Opción desconocida: %s (mira --help).' ;;
	en.unknown_option) MSG='Unknown option: %s (see --help).' ;;
	es.missing_value) MSG='%s necesita un valor.' ;;
	en.missing_value) MSG='%s needs a value.' ;;
	es.root) MSG='No ejecutes el instalador como root: el motor se instala para un usuario
normal, en su ~/.local/bin y como servicio de ese usuario. Vuelve a
ejecutarlo con tu usuario, sin sudo. No se ha instalado nada.' ;;
	en.root) MSG='Do not run the installer as root: the engine is installed for a normal
user, in their ~/.local/bin and as a service of that user. Run it again as
your user, without sudo. Nothing was installed.' ;;
	es.no_home) MSG='HOME no está definido; no se sabe dónde instalar.' ;;
	en.no_home) MSG='HOME is not set, so there is nowhere to install to.' ;;
	es.unsupported) MSG='Sistema no admitido: %s %s. KoeCode admite Linux (x86_64 y arm64) y
macOS (Apple Silicon e Intel). No se ha descargado nada.' ;;
	en.unsupported) MSG='Unsupported system: %s %s. KoeCode supports Linux (x86_64 and arm64)
and macOS (Apple Silicon and Intel). Nothing was downloaded.' ;;
	es.platform) MSG='Sistema: %s' ;;
	en.platform) MSG='System: %s' ;;
	es.rosetta) MSG='Esta terminal corre bajo Rosetta: se instala el binario nativo de Apple Silicon.' ;;
	en.rosetta) MSG='This shell runs under Rosetta: installing the native Apple Silicon binary.' ;;
	es.no_downloader) MSG='Hace falta curl o wget para descargar el motor. Instala uno de los dos y
vuelve a intentarlo. No se ha instalado nada.' ;;
	en.no_downloader) MSG='curl or wget is needed to download the engine. Install one of them and
try again. Nothing was installed.' ;;
	es.no_sha) MSG='Hace falta sha256sum o shasum para comprobar el binario descargado; sin
ellos no se instala nada.' ;;
	en.no_sha) MSG='sha256sum or shasum is needed to check the downloaded binary; without
them nothing is installed.' ;;
	es.no_tmp) MSG='No se pudo crear una carpeta temporal.' ;;
	en.no_tmp) MSG='Could not create a temporary folder.' ;;
	es.downloading) MSG='Descargando %s' ;;
	en.downloading) MSG='Downloading %s' ;;
	es.download_failed) MSG='No se pudo descargar %s. Comprueba la conexión y vuelve a intentarlo. No
se ha instalado nada.' ;;
	en.download_failed) MSG='Could not download %s. Check the connection and try again. Nothing was
installed.' ;;
	es.bad_pubkey) MSG='KOECODE_INSTALL_PUBKEY no es una clave pública Ed25519 (32 bytes en base64, 44
caracteres). No se ha instalado nada.' ;;
	en.bad_pubkey) MSG='KOECODE_INSTALL_PUBKEY is not an Ed25519 public key (32 bytes in base64, 44
characters). Nothing was installed.' ;;
	es.sig_nokey) MSG='Este instalador aún no lleva clave de firma, así que no puede verificar la
firma del manifiesto. No se ha instalado nada. Para instalar comprobando solo
el SHA-256 y el tamaño del binario, vuelve a ejecutarlo con
--allow-unverified.' ;;
	en.sig_nokey) MSG='This installer carries no signing key yet, so it cannot verify the
manifest signature. Nothing was installed. To install checking only the
binary'"'"'s SHA-256 and size, run it again with --allow-unverified.' ;;
	es.sig_notool) MSG='No hay un OpenSSL capaz de verificar firmas Ed25519 (hace falta OpenSSL 3),
así que la firma del manifiesto no se puede verificar. Instala OpenSSL 3 y
vuelve a ejecutar el instalador. No se ha instalado nada. Para instalar
comprobando solo el SHA-256 y el tamaño del manifiesto, que llega por HTTPS
del mismo origen que este instalador, vuelve a ejecutarlo con
--allow-unverified (las actualizaciones posteriores las verifica el propio
motor).' ;;
	en.sig_notool) MSG='No OpenSSL able to verify Ed25519 signatures here (OpenSSL 3 is needed), so
the manifest signature cannot be verified. Install OpenSSL 3 and run the
installer again. Nothing was installed. To install checking only the
manifest'"'"'s SHA-256 and size, which come over HTTPS from the same origin as
this installer, run it again with --allow-unverified (the engine itself
verifies every later update).' ;;
	es.sig_unverified) MSG='Aviso: la firma del manifiesto no se verifica (--allow-unverified): el
binario se comprueba solo con el SHA-256 y el tamaño del manifiesto.' ;;
	en.sig_unverified) MSG='Warning: the manifest signature is not verified (--allow-unverified): the
binary is checked only against the manifest'"'"'s SHA-256 and size.' ;;
	es.sig_notool_mac) MSG='El OpenSSL de macOS (LibreSSL) no verifica firmas Ed25519, así que la firma
del manifiesto se sustituye por la del binario: tiene que llevar la firma
Developer ID de KoeCode (codesign). Las actualizaciones posteriores las
verifica el propio motor con la firma Ed25519.' ;;
	en.sig_notool_mac) MSG='macOS'"'"'s OpenSSL (LibreSSL) cannot verify Ed25519 signatures, so the
binary'"'"'s signature stands in for the manifest'"'"'s: it must carry KoeCode'"'"'s
Developer ID signature (codesign). The engine itself verifies every later
update with the Ed25519 signature.' ;;
	es.pubkey_needs_base) MSG='KOECODE_INSTALL_PUBKEY solo vale junto con KOECODE_INSTALL_BASE (es para
pruebas): get.koecode.ai se verifica siempre con las claves de este instalador.
No se ha instalado nada.' ;;
	en.pubkey_needs_base) MSG='KOECODE_INSTALL_PUBKEY only applies together with KOECODE_INSTALL_BASE (it is
for tests): get.koecode.ai is always verified with this installer'"'"'s keys.
Nothing was installed.' ;;
	es.codesign_ok) MSG='Firma del binario: Developer ID de KoeCode (equipo %s).' ;;
	en.codesign_ok) MSG='Binary signature: KoeCode'"'"'s Developer ID (team %s).' ;;
	es.codesign_bad) MSG='Verificación fallida: el binario no lleva la firma Developer ID de KoeCode
(equipo %s). No se ha instalado nada.' ;;
	en.codesign_bad) MSG='Verification failed: the binary does not carry KoeCode'"'"'s Developer ID
signature (team %s). Nothing was installed.' ;;
	es.codesign_missing) MSG='No se encuentra codesign, que viene con macOS; sin él no se puede comprobar
la firma del binario. No se ha instalado nada.' ;;
	en.codesign_missing) MSG='codesign, which comes with macOS, is missing; without it the binary'"'"'s
signature cannot be checked. Nothing was installed.' ;;
	es.sig_bad) MSG='Verificación fallida: la firma del manifiesto no es válida para las claves de
este instalador. No se ha instalado nada.' ;;
	en.sig_bad) MSG='Verification failed: the manifest signature is not valid for this
installer'"'"'s keys. Nothing was installed.' ;;
	es.sig_ok) MSG='Firma del manifiesto: válida (Ed25519).' ;;
	en.sig_ok) MSG='Manifest signature: valid (Ed25519).' ;;
	es.manifest_invalid) MSG='El manifiesto %s no es válido (%s). No se ha instalado nada.' ;;
	en.manifest_invalid) MSG='The manifest %s is not valid (%s). Nothing was installed.' ;;
	es.no_platform) MSG='La versión %s no tiene binario para %s. No se ha instalado
nada.' ;;
	en.no_platform) MSG='Version %s has no binary for %s. Nothing was installed.' ;;
	es.version) MSG='Última versión: %s' ;;
	en.version) MSG='Latest version: %s' ;;
	es.size_mismatch) MSG='Verificación fallida: el binario descargado tiene %s bytes y el manifiesto
dice %s. No se ha instalado nada.' ;;
	en.size_mismatch) MSG='Verification failed: the downloaded binary has %s bytes and the manifest
says %s. Nothing was installed.' ;;
	es.sha_mismatch) MSG='Verificación fallida: el SHA-256 del binario descargado no es el del
manifiesto. No se ha instalado nada.
  descargado: %s
  manifiesto: %s' ;;
	en.sha_mismatch) MSG='Verification failed: the SHA-256 of the downloaded binary is not the
manifest'"'"'s. Nothing was installed.
  downloaded: %s
  manifest:   %s' ;;
	es.verified) MSG='Binario verificado: %s bytes, SHA-256 %s.' ;;
	en.verified) MSG='Binary verified: %s bytes, SHA-256 %s.' ;;
	es.binary_broken) MSG='El binario descargado no arranca en este sistema. No se ha instalado nada.' ;;
	en.binary_broken) MSG='The downloaded binary does not run on this system. Nothing was installed.' ;;
	es.install_failed) MSG='No se pudo instalar en %s.' ;;
	en.install_failed) MSG='Could not install to %s.' ;;
	es.installed) MSG='Instalado: %s (versión %s).' ;;
	en.installed) MSG='Installed: %s (version %s).' ;;
	es.path_missing) MSG='%s no está en tu PATH. Añade esta línea a %s y abre una terminal nueva:' ;;
	en.path_missing) MSG='%s is not in your PATH. Add this line to %s and open a new terminal:' ;;
	es.path_shadowed) MSG='Aviso: en tu PATH, «koecode» es %s y no el que se acaba de instalar.' ;;
	en.path_shadowed) MSG='Warning: in your PATH, "koecode" is %s, not the one just installed.' ;;
	es.next_steps) MSG='Solo se ha instalado el binario. Siguientes pasos:
  %s service install   (el motor como servicio de tu usuario)
  %s pair              (emparejar el iPhone)' ;;
	en.next_steps) MSG='Only the binary was installed. Next steps:
  %s service install   (the engine as a service of your user)
  %s pair              (pair the iPhone)' ;;
	es.doctor) MSG='Requisitos (koecode doctor):' ;;
	en.doctor) MSG='Requirements (koecode doctor):' ;;
	es.doctor_failed) MSG='Hay requisitos sin cumplir (arriba). La instalación sigue, pero corrígelos
para que el motor pueda abrir sesiones.' ;;
	en.doctor_failed) MSG='Some requirements are not met (above). The installation goes on, but fix
them so the engine can open sessions.' ;;
	es.service) MSG='Servicio (koecode service install):' ;;
	en.service) MSG='Service (koecode service install):' ;;
	es.service_failed) MSG='No se pudo instalar el servicio. El binario sí está instalado: corrige lo de
arriba y vuelve a ejecutar «%s service install».' ;;
	en.service_failed) MSG='Could not install the service. The binary is installed: fix the above and
run "%s service install" again.' ;;
	es.pair_later) MSG='Empareja el iPhone cuando quieras con: %s pair' ;;
	en.pair_later) MSG='Pair the iPhone whenever you want with: %s pair' ;;
	es.pair_no_tty) MSG='No hay terminal para emparejar aquí. Empareja el iPhone desde una terminal
con: %s pair' ;;
	en.pair_no_tty) MSG='There is no terminal to pair from here. Pair the iPhone from a terminal
with: %s pair' ;;
	es.pair) MSG='Emparejamiento (koecode pair):' ;;
	en.pair) MSG='Pairing (koecode pair):' ;;
	es.pair_failed) MSG='El emparejamiento no terminó. El motor está instalado y en marcha; vuelve a
intentarlo con: %s pair' ;;
	en.pair_failed) MSG='Pairing did not finish. The engine is installed and running; try again
with: %s pair' ;;
	es.finished) MSG='Listo: el motor de KoeCode está instalado.' ;;
	en.finished) MSG='Done: the KoeCode engine is installed.' ;;
	*) MSG="$1" ;;
	esac
}

# say <key> [args...]: prints the message to stdout.
say() {
	text "$1"
	shift
	# shellcheck disable=SC2059 # the format comes from the table above
	printf -- "$MSG\n" "$@"
}

# warn <key> [args...]: prints the message to stderr.
warn() {
	say "$@" >&2
}

# die <key> [args...]: prints the message to stderr and exits with 1.
die() {
	warn "$@"
	exit 1
}

# ---------------------------------------------------------------------------
# Helpers.

TMP_DIR=''
STAGED=''

cleanup() {
	if [ -n "$STAGED" ]; then
		rm -f "$STAGED"
	fi
	if [ -n "$TMP_DIR" ]; then
		rm -rf "$TMP_DIR"
	fi
}

have() {
	command -v "$1" >/dev/null 2>&1
}

# fetch <url> <file>: an https URL never falls back to plain http, not
# even through a redirect (curl); http is only for a test site
# (KOECODE_INSTALL_BASE).
fetch() {
	if have curl; then
		case "$1" in
		https://*) proto='=https' ;;
		*) proto='=http,https' ;;
		esac
		curl --proto "$proto" --proto-redir "$proto" -fsSL --retry 2 -o "$2" "$1" </dev/null
	else
		wget -q -O "$2" "$1" </dev/null
	fi || return 1
	# curl 8.14 ends with 0 on an HTTP error when --retry is given (macOS
	# 27.3 has it): without a file, the download failed.
	[ -f "$2" ]
}

# fetch_or_die <url> <file>
fetch_or_die() {
	if ! fetch "$1" "$2"; then
		die download_failed "$1"
	fi
}

# sha256_of <file>: prints the lowercase hex SHA-256.
sha256_of() {
	if have sha256sum; then
		sha256sum "$1" | awk '{print $1}'
	else
		shasum -a 256 "$1" | awk '{print $1}'
	fi
}

# size_of <file>: prints the size in bytes.
size_of() {
	wc -c <"$1" | tr -d ' \t'
}

# is_base64_key <value>: a base64 Ed25519 public key (44 characters).
is_base64_key() {
	case "$1" in
	*[!A-Za-z0-9+/=]*) return 1 ;;
	esac
	[ "${#1}" -eq 44 ]
}

# write_pem <base64 raw key> <file>
write_pem() {
	printf -- '-----BEGIN PUBLIC KEY-----\n%s%s\n-----END PUBLIC KEY-----\n' "$SPKI_PREFIX" "$1" >"$2"
}

# ed25519_verify <base64 raw key> <message file> <base64 signature file>
ed25519_verify() {
	write_pem "$1" "$TMP_DIR/verify.pem" || return 1
	tr -d ' \t\r\n' <"$3" >"$TMP_DIR/verify.sig.b64" || return 1
	"$OPENSSL" base64 -d -A -in "$TMP_DIR/verify.sig.b64" -out "$TMP_DIR/verify.sig" 2>/dev/null || return 1
	[ "$(size_of "$TMP_DIR/verify.sig")" = 64 ] || return 1
	"$OPENSSL" pkeyutl -verify -pubin -inkey "$TMP_DIR/verify.pem" -rawin \
		-in "$2" -sigfile "$TMP_DIR/verify.sig" >/dev/null 2>&1
}

# ed25519_capable: whether an openssl here verifies Ed25519, tested on the
# RFC 8032 vector (a good signature passes, the same one on another message
# fails), not on the presence of openssl: LibreSSL (macOS's) and OpenSSL 1.1
# lack it. The one in the PATH first, then Homebrew's OpenSSL 3, which is
# not in the PATH; the first able one is OPENSSL.
ed25519_capable() {
	printf '%s\n' "$PROBE_SIG" >"$TMP_DIR/probe.sig"
	printf 'r' >"$TMP_DIR/probe.good"
	printf 's' >"$TMP_DIR/probe.bad"
	for OPENSSL in openssl /opt/homebrew/opt/openssl@3/bin/openssl /usr/local/opt/openssl@3/bin/openssl; do
		case "$OPENSSL" in
		/*) [ -x "$OPENSSL" ] || continue ;;
		*) have "$OPENSSL" || continue ;;
		esac
		ed25519_verify "$PROBE_PUBKEY" "$TMP_DIR/probe.good" "$TMP_DIR/probe.sig" || continue
		ed25519_verify "$PROBE_PUBKEY" "$TMP_DIR/probe.bad" "$TMP_DIR/probe.sig" || return 0
	done
	return 1
}

# flatten_json <file>: prints one "path=value" line per scalar of a JSON
# document whose top level is an object (paths joined with "."; array items
# by index), or fails with the reason on stderr. Enough of JSON for the
# manifest: \u escapes are decoded for ASCII only.
flatten_json() {
	awk '
	function fail(why) { if (err == "") err = why; return 0 }
	function ws(   c) {
		while (pos <= len) {
			c = substr(src, pos, 1)
			if (c != " " && c != "\t" && c != "\n" && c != "\r") return
			pos++
		}
	}
	function hexval(h,   i, n, d) {
		n = 0
		for (i = 1; i <= length(h); i++) {
			d = index("0123456789abcdef", tolower(substr(h, i, 1))) - 1
			if (d < 0) return -1
			n = n * 16 + d
		}
		return n
	}
	function jstring(   c, out, code) {
		pos++
		out = ""
		while (pos <= len) {
			c = substr(src, pos, 1)
			if (c == "\"") { pos++; sval = out; return 1 }
			if (c == "\n") return fail("newline in a string")
			if (c == "\\") {
				pos++
				c = substr(src, pos, 1)
				if (c == "n") c = "\n"
				else if (c == "t") c = "\t"
				else if (c == "r") c = "\r"
				else if (c == "b" || c == "f") c = ""
				else if (c == "u") {
					code = hexval(substr(src, pos + 1, 4))
					if (length(substr(src, pos + 1, 4)) != 4 || code < 0) return fail("bad \\u escape")
					if (code < 32 || code > 126) return fail("non-ASCII \\u escape")
					c = sprintf("%c", code)
					pos += 4
				} else if (c != "\"" && c != "\\" && c != "/") return fail("bad escape")
			}
			out = out c
			pos++
		}
		return fail("unterminated string")
	}
	function jscalar(   start, c, tok) {
		start = pos
		while (pos <= len) {
			c = substr(src, pos, 1)
			if (c ~ /[-+.0-9A-Za-z]/) pos++
			else break
		}
		tok = substr(src, start, pos - start)
		if (tok == "true" || tok == "false" || tok == "null") { sval = tok; return 1 }
		if (tok ~ /^-?(0|[1-9][0-9]*)(\.[0-9]+)?([eE][-+]?[0-9]+)?$/) { sval = tok; return 1 }
		return fail("unexpected \"" substr(src, start, 1) "\"")
	}
	function emit(path, value) { lines[++nlines] = path "=" value }
	function jvalue(path,   c) {
		ws()
		if (pos > len) return fail("unexpected end")
		c = substr(src, pos, 1)
		if (c == "{") return jobject(path)
		if (c == "[") return jarray(path)
		if (c == "\"") {
			if (!jstring()) return 0
			emit(path, sval)
			return 1
		}
		if (!jscalar()) return 0
		emit(path, sval)
		return 1
	}
	function child(path, key) {
		if (path == "") return key
		return path "." key
	}
	function jobject(path,   c, key) {
		pos++
		ws()
		if (substr(src, pos, 1) == "}") { pos++; return 1 }
		for (;;) {
			ws()
			if (substr(src, pos, 1) != "\"") return fail("expected a key")
			if (!jstring()) return 0
			key = sval
			ws()
			if (substr(src, pos, 1) != ":") return fail("expected \":\"")
			pos++
			if (!jvalue(child(path, key))) return 0
			ws()
			c = substr(src, pos, 1)
			pos++
			if (c == ",") continue
			if (c == "}") return 1
			return fail("expected \",\" or \"}\"")
		}
	}
	function jarray(path,   c, n) {
		pos++
		ws()
		if (substr(src, pos, 1) == "]") { pos++; return 1 }
		for (n = 0; ; n++) {
			if (!jvalue(child(path, n))) return 0
			ws()
			c = substr(src, pos, 1)
			pos++
			if (c == ",") continue
			if (c == "]") return 1
			return fail("expected \",\" or \"]\"")
		}
	}
	{ src = src $0 "\n" }
	END {
		len = length(src)
		pos = 1
		err = ""
		ws()
		if (substr(src, pos, 1) != "{") fail("not a JSON object")
		else if (jvalue("")) {
			ws()
			if (pos <= len) fail("text after the object")
		}
		if (err != "") { print err > "/dev/stderr"; exit 1 }
		for (i = 1; i <= nlines; i++) print lines[i]
	}' "$1"
}

# json_get <flattened file> <path>: prints the value of <path>.
json_get() {
	awk -v k="$2=" 'index($0, k) == 1 { print substr($0, length(k) + 1); exit }' "$1"
}

# is_uint <value>
is_uint() {
	case "$1" in
	'' | *[!0-9]*) return 1 ;;
	esac
	return 0
}

# ---------------------------------------------------------------------------
# Steps.

OS=''
ARCH=''
PLATFORM=''

detect_platform() {
	uname_s="$(uname -s 2>/dev/null || echo unknown)"
	uname_m="$(uname -m 2>/dev/null || echo unknown)"
	case "$uname_s" in
	Linux) OS=linux ;;
	Darwin) OS=darwin ;;
	*) die unsupported "$uname_s" "$uname_m" ;;
	esac
	case "$uname_m" in
	x86_64 | amd64) ARCH=amd64 ;;
	aarch64 | arm64) ARCH=arm64 ;;
	*) die unsupported "$uname_s" "$uname_m" ;;
	esac
	# Under Rosetta a Mac with Apple Silicon says x86_64: the native binary
	# runs there too, and it is what the engine should be.
	if [ "$OS" = darwin ] && [ "$ARCH" = amd64 ] &&
		[ "$(sysctl -n sysctl.proc_translated 2>/dev/null)" = 1 ]; then
		ARCH=arm64
		say rosetta
	fi
	PLATFORM="$OS-$ARCH"
	say platform "$PLATFORM"
}

# verify_signature <manifest> <signature file>: stops when the signature
# is not valid, and when it cannot be verified (no key, no able OpenSSL)
# unless --allow-unverified; on macOS with the release keys, the binary's
# Developer ID signature (verify_codesign) stands in for a missing OpenSSL.
verify_signature() {
	keys="${KOECODE_INSTALL_PUBKEY:-$RELEASE_PUBKEYS}"
	if [ -n "${KOECODE_INSTALL_PUBKEY:-}" ] && ! is_base64_key "$KOECODE_INSTALL_PUBKEY"; then
		die bad_pubkey
	fi
	if [ "$keys" = UNSET ] || [ -z "$keys" ]; then
		[ "$ALLOW_UNVERIFIED" = 1 ] || die sig_nokey
		warn sig_unverified
		return 0
	fi
	if ! ed25519_capable; then
		if production_trust && [ "$OS" = darwin ]; then
			say sig_notool_mac
			return 0
		fi
		[ "$ALLOW_UNVERIFIED" = 1 ] || die sig_notool
		warn sig_unverified
		return 0
	fi
	# Any of the keys: the release key file holds the current key and the
	# next one.
	for key in $keys; do
		if ed25519_verify "$key" "$1" "$2"; then
			say sig_ok
			return 0
		fi
	done
	die sig_bad
}

# production_trust: whether this run trusts the installer's own release keys
# (no test key, and keys built in), as every install from get.koecode.ai.
production_trust() {
	[ -z "${KOECODE_INSTALL_PUBKEY:-}" ] && [ "$RELEASE_PUBKEYS" != UNSET ] && [ -n "$RELEASE_PUBKEYS" ]
}

# verify_codesign <binary>: on macOS with the production keys, the binary
# must carry the Developer ID signature of DEVELOPER_TEAM. It is the check
# that does not depend on OpenSSL: macOS's LibreSSL cannot verify Ed25519,
# so without it the manifest would rest on HTTPS alone.
verify_codesign() {
	[ "$OS" = darwin ] && production_trust || return 0
	have codesign || die codesign_missing
	req="=anchor apple generic and certificate 1[field.1.2.840.113635.100.6.2.6] exists"
	req="$req and certificate leaf[field.1.2.840.113635.100.6.1.13] exists"
	req="$req and certificate leaf[subject.OU] = \"$DEVELOPER_TEAM\""
	if ! codesign --verify --strict -R "$req" "$1" >/dev/null 2>&1; then
		die codesign_bad "$DEVELOPER_TEAM"
	fi
	say codesign_ok "$DEVELOPER_TEAM"
}

# resolve_url <url>: absolute URLs as they are (http only when the manifest
# came over http); relative ones next to the manifest, under the rule of
# packaging/manifest.md and release.CheckRelativeURL: a plain path, no
# leading /, no "..", no ?, # or backslash.
resolve_url() {
	case "$1" in
	https://*) printf '%s\n' "$1" ;;
	http://*)
		case "$BASE" in
		http://*) printf '%s\n' "$1" ;;
		*) return 1 ;;
		esac
		;;
	*://* | /* | *..* | *'?'* | *'#'* | *\\* | '') return 1 ;;
	*) printf '%s/%s\n' "$BASE" "$1" ;;
	esac
}

# KOECODE: how to call the installed binary in the hints: plain koecode when
# the PATH finds this one, its full path otherwise.
KOECODE='koecode'

# shellcheck disable=SC2088 # the profile is shown to the user as ~/...
check_path() {
	case ":${PATH:-}:" in
	*":$BIN_DIR:"*)
		found="$(command -v koecode 2>/dev/null || true)"
		if [ -n "$found" ] && [ "$found" != "$BIN_DIR/koecode" ]; then
			warn path_shadowed "$found"
			KOECODE="$BIN_DIR/koecode"
		fi
		return 0
		;;
	esac
	KOECODE="$BIN_DIR/koecode"
	case "$(basename "${SHELL:-sh}")" in
	zsh) profile='~/.zshrc' ;;
	bash)
		if [ "$OS" = darwin ]; then
			profile='~/.bash_profile'
		else
			profile='~/.bashrc'
		fi
		;;
	*) profile='~/.profile' ;;
	esac
	echo
	say path_missing "$BIN_DIR" "$profile"
	# shellcheck disable=SC2016 # the line is printed for the user to paste
	printf '  %s\n' 'export PATH="$HOME/.local/bin:$PATH"'
}

# koecode_listen <args...>: runs the installed koecode with <args> and the
# --listen of the installer, if any, with no standard input.
koecode_listen() {
	if [ -n "$LISTEN" ]; then
		"$BIN_DIR/koecode" "$@" --listen "$LISTEN" </dev/null
	else
		"$BIN_DIR/koecode" "$@" </dev/null
	fi
}

usage() {
	say help
}

main() {
	no_service=0
	no_pair=0
	LISTEN=''
	ALLOW_UNVERIFIED=0
	while [ $# -gt 0 ]; do
		case "$1" in
		-h | --help)
			usage
			exit 0
			;;
		--no-service) no_service=1 ;;
		--no-pair) no_pair=1 ;;
		--allow-unverified) ALLOW_UNVERIFIED=1 ;;
		--listen)
			[ $# -ge 2 ] || {
				warn missing_value "$1"
				exit 2
			}
			LISTEN="$2"
			shift
			;;
		--listen=*) LISTEN="${1#--listen=}" ;;
		--) ;;
		*)
			warn unknown_option "$1"
			exit 2
			;;
		esac
		shift
	done

	say banner
	echo
	if [ "$(id -u)" = 0 ]; then
		die root
	fi
	[ -n "${HOME:-}" ] || die no_home
	detect_platform
	have curl || have wget || die no_downloader
	have sha256sum || have shasum || die no_sha

	TMP_DIR="$(mktemp -d 2>/dev/null || mktemp -d -t koecode)" || die no_tmp
	[ -d "$TMP_DIR" ] || die no_tmp
	trap cleanup EXIT
	trap 'exit 129' HUP
	trap 'exit 130' INT
	trap 'exit 143' TERM

	if [ -n "${KOECODE_INSTALL_PUBKEY:-}" ] && [ -z "${KOECODE_INSTALL_BASE:-}" ]; then
		die pubkey_needs_base
	fi
	BASE="${KOECODE_INSTALL_BASE:-$DEFAULT_BASE}"
	while :; do
		case "$BASE" in
		*/) BASE="${BASE%/}" ;;
		*) break ;;
		esac
	done
	manifest_url="$BASE/stable.json"

	# The manifest, its signature, and the manifest's fields.
	say downloading "$manifest_url"
	fetch_or_die "$manifest_url" "$TMP_DIR/manifest.json"
	fetch_or_die "$manifest_url.sig" "$TMP_DIR/manifest.json.sig"
	verify_signature "$TMP_DIR/manifest.json" "$TMP_DIR/manifest.json.sig"
	if ! why="$(flatten_json "$TMP_DIR/manifest.json" 2>&1 >"$TMP_DIR/manifest.flat")"; then
		die manifest_invalid "$manifest_url" "$why"
	fi
	m_schema="$(json_get "$TMP_DIR/manifest.flat" schema)"
	m_channel="$(json_get "$TMP_DIR/manifest.flat" channel)"
	m_version="$(json_get "$TMP_DIR/manifest.flat" version)"
	if ! is_uint "$m_schema" || [ "$m_schema" -lt 1 ] || [ "$m_schema" -gt 1 ]; then
		die manifest_invalid "$manifest_url" "schema=$m_schema"
	fi
	if [ "$m_channel" != stable ]; then
		die manifest_invalid "$manifest_url" "channel=$m_channel"
	fi
	case "$m_version" in
	'' | *[!A-Za-z0-9._+-]*) die manifest_invalid "$manifest_url" "version=$m_version" ;;
	esac
	say version "$m_version"
	a_url="$(json_get "$TMP_DIR/manifest.flat" "platforms.$PLATFORM.url")"
	a_size="$(json_get "$TMP_DIR/manifest.flat" "platforms.$PLATFORM.size")"
	a_sha="$(json_get "$TMP_DIR/manifest.flat" "platforms.$PLATFORM.sha256")"
	if [ -z "$a_url$a_size$a_sha" ]; then
		die no_platform "$m_version" "$PLATFORM"
	fi
	is_uint "$a_size" || die manifest_invalid "$manifest_url" "platforms.$PLATFORM.size=$a_size"
	case "$a_sha" in
	*[!0-9a-f]*) die manifest_invalid "$manifest_url" "platforms.$PLATFORM.sha256" ;;
	esac
	[ "${#a_sha}" -eq 64 ] || die manifest_invalid "$manifest_url" "platforms.$PLATFORM.sha256"
	binary_url="$(resolve_url "$a_url")" ||
		die manifest_invalid "$manifest_url" "platforms.$PLATFORM.url=$a_url"

	# The binary, checked before anything outside the temporary folder
	# changes.
	say downloading "$binary_url"
	fetch_or_die "$binary_url" "$TMP_DIR/koecode"
	got_size="$(size_of "$TMP_DIR/koecode")"
	if [ "$got_size" != "$a_size" ]; then
		die size_mismatch "$got_size" "$a_size"
	fi
	got_sha="$(sha256_of "$TMP_DIR/koecode")"
	if [ "$got_sha" != "$a_sha" ]; then
		die sha_mismatch "$got_sha" "$a_sha"
	fi
	say verified "$got_size" "$got_sha"
	verify_codesign "$TMP_DIR/koecode"

	# Atomic install: a copy next to the target (the same file system, and
	# not /tmp, which may be noexec), a check that it runs, then a rename over
	# the old binary, so ~/.local/bin/koecode is always a whole binary.
	BIN_DIR="$HOME/.local/bin"
	mkdir -p "$BIN_DIR" || die install_failed "$BIN_DIR"
	STAGED="$BIN_DIR/.koecode.install.$$"
	if ! { cp "$TMP_DIR/koecode" "$STAGED" && chmod 755 "$STAGED"; }; then
		die install_failed "$BIN_DIR"
	fi
	"$STAGED" version </dev/null >/dev/null 2>&1 || die binary_broken
	mv -f "$STAGED" "$BIN_DIR/koecode" || die install_failed "$BIN_DIR/koecode"
	STAGED=''
	say installed "$BIN_DIR/koecode" "$m_version"
	check_path

	if [ "$no_service" = 1 ]; then
		echo
		say next_steps "$KOECODE" "$KOECODE"
		exit 0
	fi

	# Neither doctor nor the service may read the script that sh reads from
	# its standard input (curl | sh): give them /dev/null.
	echo
	say doctor
	if ! koecode_listen doctor; then
		echo
		warn doctor_failed
	fi

	echo
	say service
	if ! koecode_listen service install; then
		echo
		die service_failed "$KOECODE"
	fi

	echo
	if [ "$no_pair" = 1 ]; then
		say pair_later "$KOECODE"
	elif [ -e /dev/tty ] && (: </dev/tty) 2>/dev/null; then
		# /dev/tty exists even without a controlling terminal (docker exec
		# without -t, cron, systemd): only opening it tells.
		say pair
		# Ctrl-C cancels the pairing (koecode pair closes its window), not
		# the installer: a no-op handler, which children do not inherit.
		trap ':' INT
		if ! "$BIN_DIR/koecode" pair </dev/tty; then
			echo
			warn pair_failed "$KOECODE"
		fi
		trap 'exit 130' INT
	else
		say pair_no_tty "$KOECODE"
	fi
	echo
	say finished
}

main "$@"
