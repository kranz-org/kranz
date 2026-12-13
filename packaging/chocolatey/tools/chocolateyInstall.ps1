$ErrorActionPreference = 'Stop'

$archives = @{
    9  = @{ Architecture = 'x86_64'; Checksum = '__SHA256_X64__' }
    12 = @{ Architecture = 'arm64'; Checksum = '__SHA256_ARM64__' }
}
$processor = Get-CimInstance -ClassName Win32_Processor | Select-Object -First 1
if ($null -eq $processor -or -not [Environment]::Is64BitOperatingSystem) {
    throw 'Kranz requires 64-bit Windows on an x64 or ARM64 processor.'
}
$archive = $archives[[int]$processor.Architecture]
if ($null -eq $archive) {
    throw 'Kranz requires an x64 or ARM64 processor.'
}

$version = $env:chocolateyPackageVersion
$architecture = $archive.Architecture
$package = @{
    PackageName   = 'kranz'
    Url           = "https://github.com/kranz-org/kranz/releases/download/v${version}/kranz_${version}_Windows_${architecture}.zip"
    UnzipLocation = $PSScriptRoot
    Checksum      = $archive.Checksum
    ChecksumType  = 'sha256'
}
Install-ChocolateyZipPackage @package
