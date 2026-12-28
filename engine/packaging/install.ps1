# SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
# SPDX-License-Identifier: GPL-3.0-or-later
#
# KoeCode engine installer for Windows.
#
# Generated from packaging/install.ps1.in by packaging/gen-installers.sh: edit that file, not this one.
#
#   powershell -NoProfile -ExecutionPolicy Bypass -File install.ps1 [options]
#
# It does on Windows what install.sh does on Linux and macOS: it downloads
# the release manifest and its Ed25519 signature
# (packaging/manifest.md), checks the signature with an OpenSSL able to
# verify Ed25519 (the one on the PATH, or Git for Windows'; without one it
# stops, unless -AllowUnverified), downloads the binary for this platform,
# checks its size and SHA-256, puts it in %LOCALAPPDATA%\KoeCode\bin in one
# step, adds that folder to the user's PATH (HKCU\Environment), and then
# runs `koecode doctor`, `koecode service install` (a scheduled task at
# logon) and `koecode pair`. It needs no administrator; run elevated (a
# window opened as administrator, an administrator's SSH session, or with
# UAC off), it installs the same, for the same user; elevated with another
# account's password, for that account. See -Help for the options and the
# test variables.

param(
    [switch]$NoService,
    [switch]$NoPair,
    [string]$Listen = '',
    [switch]$AllowUnverified,
    [switch]$Help
)

Set-StrictMode -Version 2.0
$ErrorActionPreference = 'Stop'
# Without it, Windows PowerShell draws a progress bar that slows the
# download many times over.
$ProgressPreference = 'SilentlyContinue'

# The release public keys, from packaging/keys/release.pub: the current key
# and the next one, separated by a space; a manifest signed with either is
# good (UNSET: none yet).
$ReleasePubkeys = 'LypBhwnA5cWy1vSzu9DqrAjC+MS0RvC4nm0DNzYF+fY= WeRYy5Dxk8oPA/1W4++ZSrFwGx+/BR2JkcB2AMjHzBE='
$DefaultBase = 'https://get.koecode.ai'

# RFC 8032 §7.1 test 2: key, one-byte message 0x72 ("r") and signature.
# Verifying it tells whether an openssl can verify Ed25519 at all.
$ProbePubkey = 'PUAXw+hDiVqStwqnTRt+vJyYLM8uxJaMwM1V8Sr0Zgw='
$ProbeSig = 'kqAJqfDUyrhyDoILX2QlQKKye1QWUD+Ps3YiI+vbadoIWsHkPhWZbkWPNhPQ8R2MOHsurrQwKu6wDSkWErsMAA=='
# DER prefix that turns 32 raw Ed25519 bytes into an SPKI public key.
$SpkiPrefix = 'MCowBQYDK2VwAyEA'

# ---------------------------------------------------------------------------
# Messages. The installer's own language rule (the engine itself always
# speaks English): the first of LC_ALL, LC_MESSAGES and LANG that is set
# decides, as in install.sh; without them, Windows' display language.
# Spanish when it starts with "es", English otherwise.

$Lang = 'en'
$langVar = @($env:LC_ALL, $env:LC_MESSAGES, $env:LANG) | Where-Object { $_ } | Select-Object -First 1
if ($langVar) {
    if ($langVar -match '^[Ee][Ss]') { $Lang = 'es' }
} elseif ((Get-UICulture).TwoLetterISOLanguageName -eq 'es') {
    $Lang = 'es'
}

$Texts = @{
    'es.help'              = @'
Instala el motor de KoeCode en %LOCALAPPDATA%\KoeCode\bin, lo
añade a tu PATH, lo deja como servicio de tu usuario (una tarea programada
al iniciar sesión) y abre el emparejamiento con el iPhone. Sin administrador.

Uso:
  powershell -NoProfile -ExecutionPolicy Bypass -File install.ps1 [opciones]

Opciones:
  -Help             Muestra esta ayuda.
  -NoService        Instala solo el binario: ni servicio ni emparejamiento.
  -NoPair           Instala el binario y el servicio, sin emparejar.
  -Listen DIR       Dirección TCP del motor (p. ej. :18765) para el servicio
                    y para doctor; por defecto :8765.
  -AllowUnverified  Instala aunque no se pueda verificar la firma del
                    manifiesto (sin un OpenSSL capaz), comprobando solo el
                    SHA-256 y el tamaño del binario.

Variables de entorno (para pruebas):
  KOECODE_INSTALL_BASE     Origen del manifiesto y de los binarios, en lugar
                           de https://get.koecode.ai.
  KOECODE_INSTALL_PUBKEY   Clave pública Ed25519 (32 bytes en base64) con la
                           que se verifica el manifiesto, en lugar de la de
                           este instalador. Solo junto con KOECODE_INSTALL_BASE.
  KOECODE_INSTALL_ENV_KEY  Clave del registro, bajo HKCU, cuyo valor Path
                           recibe la carpeta, en lugar de Environment.

La firma del manifiesto se verifica con un OpenSSL capaz de Ed25519 (el del
PATH o el de Git for Windows).
'@
    'en.help'              = @'
Installs the KoeCode engine in %LOCALAPPDATA%\KoeCode\bin,
adds it to your PATH, runs it as a service of your user (a scheduled task
at logon) and opens pairing with the iPhone. No administrator needed.

Usage:
  powershell -NoProfile -ExecutionPolicy Bypass -File install.ps1 [options]

Options:
  -Help             Show this help.
  -NoService        Install the binary only: no service, no pairing.
  -NoPair           Install the binary and the service, without pairing.
  -Listen ADDR      The engine's TCP address (e.g. :18765), for the service
                    and for doctor; :8765 by default.
  -AllowUnverified  Install even when the manifest signature cannot be
                    verified (no able OpenSSL), checking only the binary's
                    SHA-256 and size.

Environment (for tests):
  KOECODE_INSTALL_BASE     Where the manifest and the binaries are, instead
                           of https://get.koecode.ai.
  KOECODE_INSTALL_PUBKEY   Ed25519 public key (32 bytes in base64) that
                           verifies the manifest, instead of this
                           installer's. Only together with KOECODE_INSTALL_BASE.
  KOECODE_INSTALL_ENV_KEY  The registry key, under HKCU, whose Path value
                           gets the folder, instead of Environment.

The manifest signature is verified with an OpenSSL able to verify Ed25519
(the one on the PATH, or Git for Windows').
'@
    'es.banner'            = 'Instalador del motor de KoeCode para Windows'
    'en.banner'            = 'KoeCode engine installer for Windows'
    'es.unsupported'       = 'Arquitectura no admitida: {0}. KoeCode admite Windows x64 y ARM64. No se ha descargado nada.'
    'en.unsupported'       = 'Unsupported architecture: {0}. KoeCode supports Windows x64 and ARM64. Nothing was downloaded.'
    'es.no_appdata'        = 'No se encuentra la carpeta de datos locales del usuario (LOCALAPPDATA). No se ha instalado nada.'
    'en.no_appdata'        = 'The user''s local data folder (LOCALAPPDATA) is not there. Nothing was installed.'
    'es.platform'          = 'Sistema: {0}'
    'en.platform'          = 'System: {0}'
    'es.downloading'       = 'Descargando {0}'
    'en.downloading'       = 'Downloading {0}'
    'es.download_failed'   = "No se pudo descargar {0}: {1}`nComprueba la conexión y vuelve a intentarlo. No se ha instalado nada."
    'en.download_failed'   = "Could not download {0}: {1}`nCheck the connection and try again. Nothing was installed."
    'es.not_https'         = '{0} llegó por {1}, no por HTTPS. No se ha instalado nada.'
    'en.not_https'         = '{0} came over {1}, not HTTPS. Nothing was installed.'
    'es.pubkey_needs_base' = 'KOECODE_INSTALL_PUBKEY solo vale junto con KOECODE_INSTALL_BASE (es para pruebas). No se ha instalado nada.'
    'en.pubkey_needs_base' = 'KOECODE_INSTALL_PUBKEY only applies together with KOECODE_INSTALL_BASE (it is for tests). Nothing was installed.'
    'es.bad_pubkey'        = 'KOECODE_INSTALL_PUBKEY no es una clave pública Ed25519 (32 bytes en base64). No se ha instalado nada.'
    'en.bad_pubkey'        = 'KOECODE_INSTALL_PUBKEY is not an Ed25519 public key (32 bytes in base64). Nothing was installed.'
    'es.sig_nokey'         = "Este instalador aún no lleva clave de firma, así que no puede verificar la`nfirma del manifiesto. No se ha instalado nada. Para instalar comprobando`nsolo el SHA-256 y el tamaño del binario, vuelve a ejecutarlo con -AllowUnverified."
    'en.sig_nokey'         = "This installer carries no signing key yet, so it cannot verify the`nmanifest signature. Nothing was installed. To install checking only the`nbinary's SHA-256 and size, run it again with -AllowUnverified."
    'es.sig_notool'        = "No hay un OpenSSL capaz de verificar firmas Ed25519 (ni en el PATH ni el de`nGit for Windows), así que la firma del manifiesto no se puede verificar.`nInstala Git for Windows y vuelve a ejecutar el instalador. No se ha instalado`nnada. Para instalar comprobando solo el SHA-256 y el tamaño, vuelve a`nejecutarlo con -AllowUnverified (las actualizaciones posteriores las verifica`nel propio motor)."
    'en.sig_notool'       = "No OpenSSL able to verify Ed25519 signatures (neither on the PATH nor Git`nfor Windows'), so the manifest signature cannot be verified. Install Git for`nWindows and run the installer again. Nothing was installed. To install`nchecking only the SHA-256 and size, run it again with -AllowUnverified (the`nengine itself verifies every later update)."
    'es.sig_unverified'    = "Aviso: la firma del manifiesto no se verifica (-AllowUnverified): el binario`nse comprueba solo con el SHA-256 y el tamaño del manifiesto."
    'en.sig_unverified'    = "Warning: the manifest signature is not verified (-AllowUnverified): the`nbinary is checked only against the manifest's SHA-256 and size."
    'es.sig_ok'            = 'Firma del manifiesto: válida (Ed25519).'
    'en.sig_ok'            = 'Manifest signature: valid (Ed25519).'
    'es.sig_bad'           = 'Verificación fallida: la firma del manifiesto no es válida. No se ha instalado nada.'
    'en.sig_bad'           = 'Verification failed: the manifest signature is not valid. Nothing was installed.'
    'es.manifest_invalid'  = 'El manifiesto {0} no es válido ({1}). No se ha instalado nada.'
    'en.manifest_invalid'  = 'The manifest {0} is not valid ({1}). Nothing was installed.'
    'es.version'           = 'Última versión: {0}'
    'en.version'           = 'Latest version: {0}'
    'es.no_platform'       = 'La versión {0} no tiene binario para {1}. No se ha instalado nada.'
    'en.no_platform'       = 'Version {0} has no binary for {1}. Nothing was installed.'
    'es.size_mismatch'     = 'El binario descargado mide {0} bytes, y el manifiesto dice {1}. No se ha instalado nada.'
    'en.size_mismatch'     = 'The downloaded binary is {0} bytes, and the manifest says {1}. Nothing was installed.'
    'es.sha_mismatch'      = "El SHA-256 del binario descargado no es el del manifiesto:`n  descargado {0}`n  manifiesto {1}`nNo se ha instalado nada."
    'en.sha_mismatch'      = "The downloaded binary's SHA-256 is not the manifest's:`n  downloaded {0}`n  manifest   {1}`nNothing was installed."
    'es.verified'          = 'Binario comprobado: {0} bytes, SHA-256 {1}'
    'en.verified'          = 'Binary checked: {0} bytes, SHA-256 {1}'
    'es.binary_broken'     = 'El binario descargado no se ejecuta en esta máquina. No se ha instalado nada.'
    'en.binary_broken'     = 'The downloaded binary does not run on this machine. Nothing was installed.'
    'es.install_failed'    = 'No se pudo instalar en {0}: {1}'
    'en.install_failed'    = 'Could not install into {0}: {1}'
    'es.installed'         = 'Instalado {0} (versión {1})'
    'en.installed'         = 'Installed {0} (version {1})'
    'es.path_added'        = 'Añadido {0} a tu PATH: las ventanas que abras desde ahora encuentran koecode.'
    'en.path_added'        = 'Added {0} to your PATH: the windows you open from now on find koecode.'
    'es.path_shadowed'     = 'Aviso: tu PATH encuentra antes otro koecode ({0}); este instalador usa {1}.'
    'en.path_shadowed'     = 'Warning: your PATH finds another koecode first ({0}); this installer uses {1}.'
    'es.next_steps'        = "Siguiente paso: {0} service install para dejar el motor como servicio, y`n{1} pair para emparejar el iPhone."
    'en.next_steps'        = "Next: {0} service install to run the engine as a service, and {1} pair`nto pair the iPhone."
    'es.doctor'            = 'Comprobando el sistema (koecode doctor)...'
    'en.doctor'            = 'Checking the system (koecode doctor)...'
    'es.doctor_failed'     = 'Aviso: koecode doctor encontró problemas (arriba). El servicio se instala igualmente.'
    'en.doctor_failed'     = 'Warning: koecode doctor found problems (above). The service is installed anyway.'
    'es.service'           = 'Instalando el servicio (koecode service install)...'
    'en.service'           = 'Installing the service (koecode service install)...'
    'es.service_failed'    = 'No se pudo instalar el servicio (arriba). El binario está instalado; vuelve a intentarlo con {0} service install.'
    'en.service_failed'    = 'Could not install the service (above). The binary is installed; try again with {0} service install.'
    'es.pair'              = 'Emparejando el iPhone (koecode pair; Ctrl+C para hacerlo más tarde)...'
    'en.pair'              = 'Pairing the iPhone (koecode pair; Ctrl+C to do it later)...'
    'es.pair_failed'       = 'El emparejamiento no terminó. Puedes repetirlo con {0} pair.'
    'en.pair_failed'       = 'Pairing did not finish. You can run it again with {0} pair.'
    'es.pair_later'        = 'Para emparejar el iPhone más tarde: {0} pair'
    'en.pair_later'        = 'To pair the iPhone later: {0} pair'
    'es.pair_no_console'   = 'No hay una consola interactiva: para emparejar el iPhone, ejecuta {0} pair.'
    'en.pair_no_console'   = 'No interactive console: to pair the iPhone, run {0} pair.'
    'es.finished'          = 'Listo.'
    'en.finished'          = 'Done.'
}

function Text([string]$key, [object[]]$fmt) {
    $t = $Texts["$Lang.$key"]
    if ($fmt) { return ($t -f $fmt) }
    return $t
}

function Say([string]$key) { Write-Host (Text $key $args) }
function Warn([string]$key) { Write-Host (Text $key $args) -ForegroundColor Yellow }

# InstallStop ends the installer with its message (Fail) and exit code.
class InstallStop : System.Exception {
    [int]$Code
    InstallStop([string]$message, [int]$code) : base($message) { $this.Code = $code }
}

function Fail([string]$key) { throw [InstallStop]::new((Text $key $args), 1) }

# ---------------------------------------------------------------------------

# Native runs a program with args and returns its exit code, its output
# discarded: what a program says is never read, its exit code is the
# answer.
function Native([string]$exe, [string[]]$argv) {
    $ErrorActionPreference = 'Continue'
    & $exe @argv *> $null
    return $LASTEXITCODE
}

function Random-Hex([int]$n) {
    $b = New-Object byte[] ($n / 2)
    [Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($b)
    return (($b | ForEach-Object { $_.ToString('x2') }) -join '')
}

function Get-Platform {
    $arch = ''
    try {
        $arch = [string][Runtime.InteropServices.RuntimeInformation]::OSArchitecture
    } catch {
        $arch = $env:PROCESSOR_ARCHITEW6432
        if (-not $arch) { $arch = $env:PROCESSOR_ARCHITECTURE }
    }
    switch -Regex ($arch) {
        '^(X64|AMD64)$' { return 'windows-amd64' }
        '^(Arm64|ARM64)$' { return 'windows-arm64' }
    }
    Fail unsupported $arch
}

# Fetch downloads url into path; over https, a redirect to plain http is
# refused (install.sh pins curl to https the same way).
function Fetch([string]$url, [string]$path) {
    try {
        $r = Invoke-WebRequest -Uri $url -OutFile $path -PassThru -UseBasicParsing
    } catch {
        Fail download_failed $url $_.Exception.Message
    }
    $final = $null
    if ($r.BaseResponse.PSObject.Properties['ResponseUri']) {
        $final = $r.BaseResponse.ResponseUri
    } elseif ($r.BaseResponse.PSObject.Properties['RequestMessage']) {
        $final = $r.BaseResponse.RequestMessage.RequestUri
    }
    if ($url.StartsWith('https://') -and $final -and $final.Scheme -ne 'https') {
        Fail not_https $url $final.Scheme
    }
}

# Test-Integer: a JSON integer as ConvertFrom-Json gives it: Int32 in
# Windows PowerShell, Int64 in PowerShell 7.
function Test-Integer($v) { return ($v -is [int] -or $v -is [long]) }

function Test-Base64Key([string]$key) {
    if ($key -notmatch '^[A-Za-z0-9+/=]{44}$') { return $false }
    try { return ([Convert]::FromBase64String($key).Length -eq 32) } catch { return $false }
}

# Ed25519-Verify: whether openssl verifies sig (base64) of the file msg with
# key (32 raw bytes in base64), by its exit code.
function Ed25519-Verify([string]$openssl, [string]$key, [string]$msg, [string]$sig) {
    try { $raw = [Convert]::FromBase64String(($sig -replace '\s', '')) } catch { return $false }
    if ($raw.Length -ne 64) { return $false }
    $pem = Join-Path $TmpDir 'verify.pem'
    $sigFile = Join-Path $TmpDir 'verify.sig'
    [IO.File]::WriteAllText($pem, "-----BEGIN PUBLIC KEY-----`n$SpkiPrefix$key`n-----END PUBLIC KEY-----`n")
    [IO.File]::WriteAllBytes($sigFile, $raw)
    return ((Native $openssl @('pkeyutl', '-verify', '-pubin', '-inkey', $pem, '-rawin', '-in', $msg, '-sigfile', $sigFile)) -eq 0)
}

# Find-OpenSSL is the first openssl able to verify Ed25519, tested on the
# RFC 8032 vector (a good signature passes, the same one on another message
# fails), not on the presence of openssl: the one on the PATH, then Git for
# Windows' (next to the git on the PATH, or in Program Files). $null when
# there is none.
function Find-OpenSSL {
    $good = Join-Path $TmpDir 'probe.good'
    $bad = Join-Path $TmpDir 'probe.bad'
    [IO.File]::WriteAllText($good, 'r')
    [IO.File]::WriteAllText($bad, 's')
    $candidates = @()
    $onPath = Get-Command openssl -CommandType Application -ErrorAction SilentlyContinue | Select-Object -First 1
    if ($onPath) { $candidates += $onPath.Source }
    $git = Get-Command git -CommandType Application -ErrorAction SilentlyContinue | Select-Object -First 1
    if ($git) {
        $root = Split-Path (Split-Path $git.Source)
        $candidates += (Join-Path $root 'usr\bin\openssl.exe'), (Join-Path $root 'mingw64\bin\openssl.exe')
    }
    if ($env:ProgramFiles) { $candidates += Join-Path $env:ProgramFiles 'Git\usr\bin\openssl.exe' }
    foreach ($c in $candidates) {
        if (-not (Test-Path -LiteralPath $c -PathType Leaf)) { continue }
        if (-not (Ed25519-Verify $c $ProbePubkey $good $ProbeSig)) { continue }
        if (Ed25519-Verify $c $ProbePubkey $bad $ProbeSig) { continue }
        return $c
    }
    return $null
}

# Verify-Signature stops when the manifest's signature is not valid, and
# when it cannot be verified (no key, no able OpenSSL) unless
# -AllowUnverified.
function Verify-Signature([string]$manifest, [string]$sigFile) {
    $keys = $ReleasePubkeys
    if ($env:KOECODE_INSTALL_PUBKEY) {
        if (-not (Test-Base64Key $env:KOECODE_INSTALL_PUBKEY)) { Fail bad_pubkey }
        $keys = $env:KOECODE_INSTALL_PUBKEY
    }
    if ($keys -eq 'UNSET' -or -not $keys) {
        if (-not $AllowUnverified) { Fail sig_nokey }
        Warn sig_unverified
        return
    }
    $openssl = Find-OpenSSL
    if (-not $openssl) {
        if (-not $AllowUnverified) { Fail sig_notool }
        Warn sig_unverified
        return
    }
    $sig = [IO.File]::ReadAllText($sigFile)
    # Any of the keys: the release key file holds the current key and the
    # next one.
    foreach ($key in ($keys -split ' ')) {
        if (Ed25519-Verify $openssl $key $manifest $sig) {
            Say sig_ok
            return
        }
    }
    Fail sig_bad
}

# Resolve-Url: absolute URLs as they are (http only when the manifest came
# over http); relative ones next to the manifest, under the rule of
# packaging/manifest.md and release.CheckRelativeURL: a plain path, no
# leading /, no "..", no ?, # or backslash. $null when it breaks the rule.
function Resolve-Url([string]$url, [string]$base) {
    if ($url.StartsWith('https://')) { return $url }
    if ($url.StartsWith('http://')) {
        if ($base.StartsWith('http://')) { return $url }
        return $null
    }
    if ($url -eq '' -or $url.Contains('://') -or $url.StartsWith('/') -or $url.Contains('..') -or
        $url.Contains('?') -or $url.Contains('#') -or $url.Contains('\')) {
        return $null
    }
    return "$base/$url"
}

# Install-Binary puts src at target in one step, also over a target that
# runs (the service's engine): Windows refuses to replace or delete the
# last name of a running program, but not one that has a second name. So
# the target first gets a second name (a hard link), and the old binary
# keeps it, as a leftover the engine deletes at its next start (its update
# leftovers: .koecode.exe.update-*).
function Install-Binary([string]$src, [string]$target) {
    if (-not ('KoeCodeInstall.Native' -as [type])) {
        Add-Type -Namespace KoeCodeInstall -Name Native -MemberDefinition @'
[DllImport("kernel32.dll", CharSet = CharSet.Unicode, SetLastError = true)]
public static extern bool MoveFileEx(string from, string to, int flags);
[DllImport("user32.dll", CharSet = CharSet.Unicode, SetLastError = true)]
public static extern IntPtr SendMessageTimeout(IntPtr hWnd, uint msg, UIntPtr wParam, string lParam, uint flags, uint timeout, out UIntPtr result);
'@
    }
    $old = $null
    if (Test-Path -LiteralPath $target) {
        $old = Join-Path (Split-Path $target) ('.' + (Split-Path $target -Leaf) + '.update-old-' + (Random-Hex 16))
        New-Item -ItemType HardLink -Path $old -Target $target | Out-Null
    }
    # MOVEFILE_REPLACE_EXISTING | MOVEFILE_WRITE_THROUGH
    if (-not [KoeCodeInstall.Native]::MoveFileEx($src, $target, 9)) {
        $err = New-Object ComponentModel.Win32Exception ([Runtime.InteropServices.Marshal]::GetLastWin32Error())
        if ($old) { Remove-Item -LiteralPath $old -Force -ErrorAction SilentlyContinue }
        Fail install_failed $target $err.Message
    }
    if ($old) { Remove-Item -LiteralPath $old -Force -ErrorAction SilentlyContinue }
}

# Add-UserPath adds dir to the user's PATH in the registry (HKCU\Environment,
# or KOECODE_INSTALL_ENV_KEY's key in the tests), keeping the value's kind
# and its %VARIABLES% unexpanded, and tells the running programs that the
# environment changed. It returns whether it added it.
function Add-UserPath([string]$dir) {
    $keyName = 'Environment'
    if ($env:KOECODE_INSTALL_ENV_KEY) { $keyName = $env:KOECODE_INSTALL_ENV_KEY }
    $key = [Microsoft.Win32.Registry]::CurrentUser.CreateSubKey($keyName)
    try {
        $kind = [Microsoft.Win32.RegistryValueKind]::ExpandString
        $raw = ''
        if ($key.GetValueNames() -contains 'Path') {
            $kind = $key.GetValueKind('Path')
            $raw = [string]$key.GetValue('Path', '', [Microsoft.Win32.RegistryValueOptions]::DoNotExpandEnvironmentNames)
        }
        $parts = @($raw -split ';' | Where-Object { $_ -ne '' })
        $want = $dir.TrimEnd('\')
        foreach ($p in $parts) {
            if ([Environment]::ExpandEnvironmentVariables($p).TrimEnd('\') -ieq $want) { return $false }
        }
        $key.SetValue('Path', (($parts + $dir) -join ';'), $kind)
    } finally {
        $key.Close()
    }
    # WM_SETTINGCHANGE "Environment", as the system's dialog sends it, so
    # Explorer gives the new PATH to the windows it opens from now on.
    $result = [UIntPtr]::Zero
    [void][KoeCodeInstall.Native]::SendMessageTimeout([IntPtr]0xffff, 0x1A, [UIntPtr]::Zero, 'Environment', 2, 5000, [ref]$result)
    return $true
}

# Run-Koecode runs the installed binary with args in this console, its
# output straight to it (koecode writes UTF-8, which PowerShell would
# decode with the console's code page if it went through it), and returns
# its exit code.
function Run-Koecode([string]$exe, [string[]]$argv) {
    $p = Start-Process -FilePath $exe -ArgumentList $argv -NoNewWindow -Wait -PassThru
    return $p.ExitCode
}

# Koecode is Run-Koecode with the installer's -Listen, if any.
function Koecode([string]$exe, [string[]]$argv) {
    if ($Listen) { $argv += @('--listen', $Listen) }
    return (Run-Koecode $exe $argv)
}

function Main {
    if ($Help) {
        Write-Host (Text help @())
        return
    }
    Say banner
    Write-Host ''
    if (-not $env:LOCALAPPDATA -or -not (Test-Path -LiteralPath $env:LOCALAPPDATA -PathType Container)) { Fail no_appdata }
    $platform = Get-Platform
    Say platform $platform
    [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12

    if ($env:KOECODE_INSTALL_PUBKEY -and -not $env:KOECODE_INSTALL_BASE) { Fail pubkey_needs_base }
    $base = $DefaultBase
    if ($env:KOECODE_INSTALL_BASE) { $base = $env:KOECODE_INSTALL_BASE }
    $base = $base.TrimEnd('/')
    $manifestUrl = "$base/stable.json"

    # The manifest, its signature, and the manifest's fields.
    $manifest = Join-Path $TmpDir 'manifest.json'
    $sig = Join-Path $TmpDir 'manifest.json.sig'
    Say downloading $manifestUrl
    Fetch $manifestUrl $manifest
    Fetch "$manifestUrl.sig" $sig
    Verify-Signature $manifest $sig
    try {
        $m = [IO.File]::ReadAllText($manifest) | ConvertFrom-Json
    } catch {
        Fail manifest_invalid $manifestUrl $_.Exception.Message
    }
    if (-not ($m.PSObject.Properties['schema'] -and (Test-Integer $m.schema) -and $m.schema -eq 1)) {
        Fail manifest_invalid $manifestUrl 'schema'
    }
    if (-not $m.PSObject.Properties['channel'] -or $m.channel -ne 'stable') {
        Fail manifest_invalid $manifestUrl 'channel'
    }
    if (-not ($m.PSObject.Properties['version'] -and $m.version -is [string] -and $m.version -cmatch '^[A-Za-z0-9._+-]+$')) {
        Fail manifest_invalid $manifestUrl 'version'
    }
    $version = $m.version
    Say version $version
    $a = $null
    if ($m.PSObject.Properties['platforms'] -and $m.platforms -and $m.platforms.PSObject.Properties[$platform]) {
        $a = $m.platforms.$platform
    }
    if (-not $a) { Fail no_platform $version $platform }
    if (-not ($a.PSObject.Properties['size'] -and (Test-Integer $a.size) -and $a.size -ge 0)) {
        Fail manifest_invalid $manifestUrl "platforms.$platform.size"
    }
    if (-not ($a.PSObject.Properties['sha256'] -and $a.sha256 -is [string] -and $a.sha256 -cmatch '^[0-9a-f]{64}$')) {
        Fail manifest_invalid $manifestUrl "platforms.$platform.sha256"
    }
    $binaryUrl = $null
    if ($a.PSObject.Properties['url'] -and $a.url -is [string]) { $binaryUrl = Resolve-Url $a.url $base }
    if (-not $binaryUrl) { Fail manifest_invalid $manifestUrl "platforms.$platform.url" }

    # The binary, checked before anything outside the temporary folder
    # changes.
    $download = Join-Path $TmpDir 'koecode.exe'
    Say downloading $binaryUrl
    Fetch $binaryUrl $download
    $size = (Get-Item -LiteralPath $download).Length
    if ($size -ne $a.size) { Fail size_mismatch $size $a.size }
    $sha = (Get-FileHash -LiteralPath $download -Algorithm SHA256).Hash.ToLowerInvariant()
    if ($sha -ne $a.sha256) { Fail sha_mismatch $sha $a.sha256 }
    Say verified $size $sha

    # The install: a copy next to the target (the same volume), a check
    # that it runs, then the copy put in the target's place in one step
    # (Install-Binary), so koecode.exe is always a whole binary. The copy's
    # name is one of the engine's update leftovers, which it deletes at its
    # next start if the installer stops halfway.
    $binDir = Join-Path $env:LOCALAPPDATA 'KoeCode\bin'
    $exe = Join-Path $binDir 'koecode.exe'
    try {
        New-Item -ItemType Directory -Force -Path $binDir | Out-Null
        $staged = Join-Path $binDir ('.koecode.exe.update-' + (Random-Hex 16) + '.exe')
        Copy-Item -LiteralPath $download -Destination $staged
    } catch {
        Fail install_failed $binDir $_.Exception.Message
    }
    try {
        if ((Native $staged @('version')) -ne 0) { Fail binary_broken }
        if ((Native $staged @('--prepare-conpty')) -ne 0) { Fail binary_broken }
        Install-Binary $staged $exe
    } finally {
        Remove-Item -LiteralPath $staged -Force -ErrorAction SilentlyContinue
    }
    Say installed $exe $version

    # The PATH: the user's, for the windows opened from now on, and this
    # window's.
    if (Add-UserPath $binDir) { Say path_added $binDir }
    if (-not (($env:Path -split ';') | Where-Object { $_.TrimEnd('\') -ieq $binDir })) {
        $env:Path = ($env:Path.TrimEnd(';') + ';' + $binDir)
    }
    $found = Get-Command koecode -CommandType Application -ErrorAction SilentlyContinue | Select-Object -First 1
    if ($found -and $found.Source -ine $exe) { Warn path_shadowed $found.Source $exe }

    if ($NoService) {
        Write-Host ''
        Say next_steps 'koecode' 'koecode'
        return
    }

    Write-Host ''
    Say doctor
    if ((Koecode $exe @('doctor')) -ne 0) {
        Write-Host ''
        Warn doctor_failed
    }

    Write-Host ''
    Say service
    if ((Koecode $exe @('service', 'install')) -ne 0) {
        Write-Host ''
        Fail service_failed 'koecode'
    }

    Write-Host ''
    if ($NoPair) {
        Say pair_later 'koecode'
    } elseif ([Environment]::UserInteractive -and -not [Console]::IsInputRedirected) {
        Say pair
        if ((Run-Koecode $exe @('pair')) -ne 0) {
            Write-Host ''
            Warn pair_failed 'koecode'
        }
    } else {
        Say pair_no_console 'koecode'
    }
    Write-Host ''
    Say finished
}

$TmpDir = Join-Path ([IO.Path]::GetTempPath()) ('koecode-install-' + (Random-Hex 16))
$code = 0
try {
    New-Item -ItemType Directory -Path $TmpDir | Out-Null
    Main
} catch [InstallStop] {
    Write-Host $_.Exception.Message -ForegroundColor Red
    $code = $_.Exception.Code
} finally {
    Remove-Item -LiteralPath $TmpDir -Recurse -Force -ErrorAction SilentlyContinue
}
# Run as a file, the exit code is the installer's; run in the user's own
# window (a script block), exit would close it.
if ($PSCommandPath) { exit $code }
$global:LASTEXITCODE = $code
