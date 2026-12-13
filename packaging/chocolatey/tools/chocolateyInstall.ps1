$ErrorActionPreference = 'Stop'

$processor = Get-CimInstance -ClassName Win32_Processor | Select-Object -First 1
if ($null -eq $processor -or -not [Environment]::Is64BitOperatingSystem) {
    throw 'Kranz requires 64-bit Windows on an x64 or ARM64 processor.'
}

$version = $env:chocolateyPackageVersion
$releaseUrl = "https://github.com/kranz-org/kranz/releases/download/v${version}"

switch ([int]$processor.Architecture) {
    9 {
        Install-ChocolateyZipPackage -PackageName 'kranz' `
            -Url "$releaseUrl/kranz_${version}_Windows_x86_64.zip" `
            -UnzipLocation $PSScriptRoot -Checksum '__SHA256_X64__' -ChecksumType 'sha256'
    }
    12 {
        Install-ChocolateyZipPackage -PackageName 'kranz' `
            -Url "$releaseUrl/kranz_${version}_Windows_arm64.zip" `
            -UnzipLocation $PSScriptRoot -Checksum '__SHA256_ARM64__' -ChecksumType 'sha256'
    }
    default {
        throw 'Kranz requires an x64 or ARM64 processor.'
    }
}
