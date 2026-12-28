# SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
# SPDX-License-Identifier: GPL-3.0-or-later
#
# Authenticode for everything KoeCode ships on Windows, with Azure Artifact Signing. The engine's release
# and the desktop app's sign and check with this one script:
#
#   windows-signing.ps1 setup            gets Microsoft's signing client and leaves signtool ready
#   windows-signing.ps1 sign <file>...   signs and timestamps (also Tauri's signCommand, one file at a time)
#   windows-signing.ps1 verify <file>... fails unless every file is validly signed by its publisher (our signatures must be timestamped)
#
# setup reads SIGNING_ENDPOINT, SIGNING_ACCOUNT and SIGNING_PROFILE, and hands signtool's folder and the
# client's paths to the next steps of a GitHub job. The client signs as whoever `az` is logged in as.
param(
    [Parameter(Mandatory)][ValidateSet('setup', 'sign', 'verify')][string]$Command,
    [Parameter(ValueFromRemainingArguments)][string[]]$Files
)
$ErrorActionPreference = 'Stop'

# The version Microsoft's own GitHub action pins. A new one needs its digest here.
$clientVersion = '1.0.128'
$clientSha256 = '74BD7D27E6CE1051409C38D9B46BC8DF0400ECD643D51FFBF2AC00869061E40B'
# Older signtools do not load the client.
$oldestSdk = [version]'10.0.22621.755'
$organization = 'Think Big Labs'

function Install-Client {
    foreach ($name in 'SIGNING_ENDPOINT', 'SIGNING_ACCOUNT', 'SIGNING_PROFILE') {
        if (-not [Environment]::GetEnvironmentVariable($name)) { throw "$name is empty (see engine/docs/release.md)" }
    }
    $folder = Join-Path $env:RUNNER_TEMP 'artifact-signing'
    $package = Join-Path $env:RUNNER_TEMP 'artifact-signing.zip'
    Invoke-WebRequest -OutFile $package -Uri ('https://api.nuget.org/v3-flatcontainer/microsoft.artifactsigning.client/' +
        "$clientVersion/microsoft.artifactsigning.client.$clientVersion.nupkg")
    $digest = (Get-FileHash -LiteralPath $package -Algorithm SHA256).Hash
    if ($digest -ne $clientSha256) { throw "the signing client $clientVersion has the SHA-256 $digest" }
    Expand-Archive -LiteralPath $package -DestinationPath $folder

    $kits = Join-Path ${env:ProgramFiles(x86)} 'Windows Kits/10/bin'
    $sdk = Get-ChildItem -LiteralPath $kits -Directory -Filter '10.*' |
        Where-Object { [version]$_.Name -ge $oldestSdk -and (Test-Path (Join-Path $_.FullName 'x64/signtool.exe')) } |
        Sort-Object { [version]$_.Name } | Select-Object -Last 1
    if (-not $sdk) { throw "no signtool of Windows SDK $oldestSdk or later in $kits" }

    # Only the login of azure/login: no other identity the machine may have.
    $metadata = Join-Path $folder 'metadata.json'
    @{
        Endpoint               = $env:SIGNING_ENDPOINT
        CodeSigningAccountName = $env:SIGNING_ACCOUNT
        CertificateProfileName = $env:SIGNING_PROFILE
        ExcludeCredentials     = @(
            'EnvironmentCredential', 'WorkloadIdentityCredential', 'ManagedIdentityCredential',
            'SharedTokenCacheCredential', 'VisualStudioCredential', 'VisualStudioCodeCredential',
            'AzurePowerShellCredential', 'AzureDeveloperCliCredential', 'InteractiveBrowserCredential')
    } | ConvertTo-Json | Set-Content -LiteralPath $metadata

    Add-Content -LiteralPath $env:GITHUB_PATH -Value (Join-Path $sdk.FullName 'x64')
    Add-Content -LiteralPath $env:GITHUB_ENV -Value @(
        "KOECODE_SIGN_DLIB=$(Join-Path $folder 'bin/x64/Azure.CodeSigning.Dlib.dll')"
        "KOECODE_SIGN_METADATA=$metadata")
    Write-Output "signtool of Windows SDK $($sdk.Name), signing client $clientVersion"
}

function Test-ConPTY([string]$File) {
    return [IO.Path]::GetFileName($File) -in 'conpty.dll', 'OpenConsole.exe'
}

function Add-Signature {
    foreach ($file in $Files) {
        if (Test-ConPTY $file) { throw "Cannot replace Microsoft's signature on $file" }
    }
    if (-not $env:KOECODE_SIGN_DLIB -or -not $env:KOECODE_SIGN_METADATA) { throw 'run setup first' }
    # The certificate lasts three days. The timestamp is what keeps the signature valid after them.
    signtool sign /fd SHA256 /tr http://timestamp.acs.microsoft.com /td SHA256 `
        /d KoeCode /du https://koecode.ai `
        /dlib $env:KOECODE_SIGN_DLIB /dmdf $env:KOECODE_SIGN_METADATA @Files
    if ($LASTEXITCODE -ne 0) { throw "signtool ended with $LASTEXITCODE" }
}

function Get-Problem([string]$File) {
    if (-not (Test-Path -LiteralPath $File -PathType Leaf)) { return 'there is no such file' }
    $signature = Get-AuthenticodeSignature -LiteralPath $File
    if ($signature.Status -ne 'Valid') { return "$($signature.Status): $($signature.StatusMessage)" }
    if (Test-ConPTY $File) {
        if ($signature.SignerCertificate.GetNameInfo('SimpleName', $false) -ne 'Microsoft Corporation') {
            return "expected Microsoft Corporation, got $($signature.SignerCertificate.Subject)"
        }
        return
    }
    if ($signature.SignerCertificate.Subject -notmatch "(^|, )O=`"?$organization\b") {
        return "signed by $($signature.SignerCertificate.Subject)"
    }
    if (-not $signature.TimeStamperCertificate) { return 'it has no timestamp' }
}

function Test-Signatures {
    $failed = 0
    foreach ($file in $Files) {
        $problem = Get-Problem $file
        if ($problem) {
            Write-Output "::error::${file}: $problem"
            $failed++
        } elseif (Test-ConPTY $file) {
            Write-Output "${file}: signed by Microsoft Corporation"
        } else {
            Write-Output "${file}: signed by $organization and timestamped"
        }
    }
    if ($failed) { throw "$failed of $($Files.Count) files are not signed as they must be" }
}

if ($Command -ne 'setup' -and -not $Files) { throw "$Command needs files" }
switch ($Command) {
    'setup' { Install-Client }
    'sign' { Add-Signature }
    'verify' { Test-Signatures }
}
