# Run inside the disposable build folder on the Windows test VM.
param([ValidateSet("check", "capture", "settings")][string]$Mode = "check")
$ErrorActionPreference = "Stop"
Set-Location -LiteralPath $env:KOECODE_BUILD_DIR
if (!(Test-Path screens/screens.html)) { throw "Missing screens bundle" }

function Expand-TestPackage($Package, $Version, $Hash) {
    $file = "$Package.$Version.nupkg"
    if (!(Test-Path $file)) {
        curl.exe -fsSL "https://api.nuget.org/v3-flatcontainer/$Package/$Version/$file" -o $file
        if ($LASTEXITCODE) { throw "Download failed for $Package" }
    }
    if ((Get-FileHash $file).Hash -ne $Hash) { throw "Unexpected hash for $Package" }
    tar.exe xf $file
    if ($LASTEXITCODE) { throw "Extraction failed for $Package" }
}

Expand-TestPackage microsoft.web.webview2 1.0.2903.40 EF128016DD1E51C59178C827ED5B8AA3322C57AFA8675D930F8109505542AD74
Expand-TestPackage interop.uiautomationclient 10.19041.0 0D2ED17DB2CB13A262F0580AB992DB87577651C25A9899053DF4114B4D9FF3B1
Copy-Item lib/net462/Microsoft.Web.WebView2.*.dll,lib/net45/Interop.UIAutomationClient.dll,runtimes/win-x64/native/WebView2Loader.dll .
& "$env:windir\Microsoft.NET\Framework64\v4.0.30319\csc.exe" /nologo /codepage:65001 /r:Microsoft.Web.WebView2.Core.dll,Microsoft.Web.WebView2.WinForms.dll,Interop.UIAutomationClient.dll,System.Web.Extensions.dll connection-webview2.cs
if ($LASTEXITCODE) { throw "Compilation failed" }
.\connection-webview2.exe $Mode
exit $LASTEXITCODE
