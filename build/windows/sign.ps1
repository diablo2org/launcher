# Signs Windows files with the launcher's code signing certificate, a Certum
# Open Source Code Signing certificate held in Certum's SimplySign cloud. The
# key never leaves Certum: ssign (github.com/Le-Syl21/ssign, MIT) logs in
# with the account's one-time code, sends each file's hash to the cloud and
# writes the signature it returns, with the certificate chain and an RFC3161
# timestamp from time.certum.pl, so the signature outlives the certificate.
#
# Reads the SimplySign account from the environment:
#   CERTUM_EMAIL  the SimplySign login
#   CERTUM_OTP    the SimplySign authenticator seed (the base32 secret, or
#                 the whole otpauth:// line from the pairing QR code), so no
#                 code is typed. Anyone holding it can sign as the project:
#                 if it leaks, re-issue the QR code in the Certum account.
#
# CI signs tagged releases only (the plan allows 5,000 signings a month).
# NSIS calls this for the launcher, its uninstaller and the installer when
# LAUNCHER_SIGN is set (see nsis/project.nsi); CI calls it for d2pack.
#
#   pwsh -File build/windows/sign.ps1 bin/launcher.exe [more files]

param(
    [Parameter(Mandatory, ValueFromRemainingArguments)]
    [string[]]$Path
)

$ErrorActionPreference = "Stop"

# ssign from its GitHub release, checked against this hash so a changed
# download is never given the account's seed.
$Version = "0.1.11"
$ZipSHA256 = "3dacba75082d2949bae332f6dfac342843a85838db75deba9721b40b43fe73f0"
$ZipURL = "https://github.com/Le-Syl21/ssign/releases/download/v$Version/ssign-windows-x86_64.zip"

# The certificate every file must end up signed with (its SHA-1 thumbprint),
# so a signature by any other certificate fails the build. Renewing the
# certificate means updating this, here and in CI's signature check.
$Thumbprint = "DA2740E54A26C220E04E264FEEAAED40F8E13DD1"

foreach ($name in "CERTUM_EMAIL", "CERTUM_OTP") {
    if (-not [Environment]::GetEnvironmentVariable($name)) {
        throw "$name is not set; signing needs the SimplySign account (see the top of $PSCommandPath)"
    }
}

$Temp = if ($env:RUNNER_TEMP) { $env:RUNNER_TEMP } else { [IO.Path]::GetTempPath() }

# The download is kept between runs, but checked every time, and unpacked
# into a new folder for this run only: anything an earlier build step left
# in a tool folder is never run with the account's seed.
$zip = Join-Path $Temp "ssign-$Version.zip"
$got = if (Test-Path $zip) { (Get-FileHash $zip -Algorithm SHA256).Hash.ToLower() }
if ($got -ne $ZipSHA256) {
    Invoke-WebRequest $ZipURL -OutFile $zip -UseBasicParsing
    $got = (Get-FileHash $zip -Algorithm SHA256).Hash.ToLower()
    if ($got -ne $ZipSHA256) {
        Remove-Item $zip
        throw "ssign download has SHA-256 $got, expected $ZipSHA256"
    }
}

$Tool = Join-Path $Temp ("ssign-" + [guid]::NewGuid())
$Exe = Join-Path $Tool "ssign.exe"

try {
    # Inside the try, so a failed unpack doesn't leave half a folder behind.
    Expand-Archive $zip -DestinationPath $Tool

    foreach ($p in $Path) {
        $file = (Resolve-Path $p).Path

        # NSIS hands over the uninstaller as a .tmp file, so anything that
        # isn't an .exe or .dll is signed as an .exe copy and copied back.
        $work = $file
        if ([IO.Path]::GetExtension($file) -notin ".exe", ".dll") {
            $work = Join-Path $Temp ("sign-" + [guid]::NewGuid() + ".exe")
            Copy-Item $file $work
        }

        # The signature on the file is what counts, not the exit code. ssign
        # keeps its login for 20 minutes, so one one-time code covers the
        # whole build; if Certum refuses a code used moments before, a
        # failure is tried again once the code has changed. The account is
        # read from the environment, never put on the command line.
        for ($try = 1; ; $try++) {
            & $Exe $work
            $exit = $LASTEXITCODE

            $sig = Get-AuthenticodeSignature $work
            if ($exit -eq 0 -and $sig.Status -eq "Valid" -and $sig.TimeStamperCertificate) {
                break
            }
            if ($try -ge 3) {
                throw "signing $file failed: ssign exited $exit, signature status $($sig.Status)$(if (-not $sig.TimeStamperCertificate) { ', no timestamp' })"
            }
            Write-Warning "signing $file didn't take (exit $exit, status $($sig.Status)); trying again with a new code"
            Start-Sleep -Seconds 31
        }

        if ($sig.SignerCertificate.Thumbprint -ne $Thumbprint) {
            throw "$file was signed with certificate $($sig.SignerCertificate.Thumbprint), expected $Thumbprint"
        }

        if ($work -ne $file) {
            Copy-Item $work $file -Force
            Remove-Item $work
        }

        Write-Host "Signed $file with certificate $Thumbprint, timestamped by $($sig.TimeStamperCertificate.Subject)"
    }
}
finally {
    Remove-Item $Tool -Recurse -Force -ErrorAction SilentlyContinue
}

# NSIS checks the exit code of the command that calls this.
exit 0
