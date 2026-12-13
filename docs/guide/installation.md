# Installation

## Supported platforms

Kranz runs natively on macOS, Linux, and Windows. Each platform has x86-64
and ARM64 builds.

| Operating system | x86-64 build | ARM64 build | Installation options |
| --- | --- | --- | --- |
| macOS | Intel | Apple silicon | [Homebrew](#homebrew) or [.tar.gz](#github-releases) |
| Linux | Intel / AMD | ARM64 | [Homebrew](#homebrew), [.deb](#debian-and-ubuntu), [.rpm](#fedora-rhel-and-rocky), or [.tar.gz](#github-releases) |
| Windows | x64 | ARM64 | [Native .zip](#windows-native) |

Linux package filenames use `amd64` for x86-64. If you work inside WSL 2,
[install the Linux build inside your distribution](#windows-wsl-2).

## Homebrew

On macOS or Linux:

```bash
brew install kranz-org/tap/kranz
kranz --version
```

Homebrew installs a published release archive and verifies its checksum.

## Linux package updates

For releases available in the [Kranz package repository](https://broadcasts.cloudsmith.com/kranz/packages),
follow the repository setup instructions for your distribution. Once configured,
install `kranz` with `sudo apt install kranz` or `sudo dnf install kranz` and
receive updates through your package manager. The direct downloads below also
support installing a specific release.

[Cloudsmith](https://cloudsmith.com) provides free hosting for the Kranz package repository.

## Debian and Ubuntu

```bash
read -r -p 'Release version (without v): ' VERSION
ARCH=amd64  # use arm64 on an ARM64 machine
curl -fLO "https://github.com/kranz-org/kranz/releases/download/v${VERSION}/kranz_${VERSION}_linux_${ARCH}.deb"
sudo apt install "./kranz_${VERSION}_linux_${ARCH}.deb"
kranz --version
```

Use the version of your chosen [GitHub release](https://github.com/kranz-org/kranz/releases).
The package installs the binary into `/usr/bin`, shell completions for Bash,
Zsh, and Fish, and the documentation into `/usr/share/doc/kranz`.

Remove it with `sudo apt remove kranz`.

## Fedora, RHEL, and Rocky

```bash
read -r -p 'Release version (without v): ' VERSION
ARCH=amd64  # use arm64 on an ARM64 machine
sudo dnf install "https://github.com/kranz-org/kranz/releases/download/v${VERSION}/kranz_${VERSION}_linux_${ARCH}.rpm"
kranz --version
```

Remove it with `sudo dnf remove kranz`.

The packages define no system account, no unit file, and start no service on
install. Kranz supervises processes owned by whoever invokes it and keeps its
runtime state under that user's directories, so there is nothing system-wide to
configure afterwards.

## Windows native

[Download the Windows ZIP for your architecture](#github-releases) and
`checksums.txt` from the same release. In PowerShell, change to the download
directory and set `$archive` to the ZIP you downloaded. Compare the printed
SHA-256 hash with the value for the same file in `checksums.txt`.

```powershell
$archive = Get-Item -LiteralPath (Read-Host 'Downloaded ZIP filename')
Get-FileHash -LiteralPath $archive.FullName -Algorithm SHA256
```

Then extract the archive and run the executable.

```powershell
Expand-Archive -LiteralPath $archive.FullName -DestinationPath .\kranz
.\kranz\kranz.exe --version
```

Add the extracted directory to your user `Path` to run `kranz` from any
project in PowerShell or Command Prompt. Open a new terminal after changing
`Path`. You can also invoke `kranz.exe` by its full path. Follow the
[quickstart](./getting-started) for a Windows Procfile.

## Windows (WSL 2)

Kranz runs under WSL 2 as an ordinary Linux install. Inside your distribution,
use the Debian or Fedora instructions above, or `go install`.

Keep the project on the Linux filesystem. File watching under `/mnt/c` can
miss configuration edits, and process startup is slower there. Use a project
directory under `$HOME` for automatic edit detection.

Use the same WSL distribution and Linux user to attach to a WSL runtime.
Use the native Windows executable to attach to a native Windows runtime.
Port discovery inspects processes in the environment where the runtime runs.

## GitHub releases

Choose a [GitHub release](https://github.com/kranz-org/kranz/releases) that
has an asset for your system. In these filenames, `VERSION` is the release
number without the leading `v`.

| Operating system | x86-64 archive | ARM64 archive |
| --- | --- | --- |
| macOS | `kranz_VERSION_Darwin_x86_64.tar.gz` | `kranz_VERSION_Darwin_arm64.tar.gz` |
| Linux | `kranz_VERSION_Linux_x86_64.tar.gz` | `kranz_VERSION_Linux_arm64.tar.gz` |
| Windows | `kranz_VERSION_Windows_x86_64.zip` | `kranz_VERSION_Windows_arm64.zip` |

Verify the archive against `checksums.txt` from the same release. On macOS or
Linux, extract it and put `kranz` on your `PATH`. For Windows, follow the
[PowerShell extraction steps](#windows-native).

## Go install

With Go 1.26 or newer, use this command on any supported platform:

```bash
go install github.com/kranz-org/kranz/cmd/kranz@latest
```

## Build from source

```bash
git clone https://github.com/kranz-org/kranz.git
cd kranz
make build
./bin/kranz
```

`make install` installs the current checkout into `GOBIN` or `GOPATH/bin`, and
`make dev` builds `bin/kranz-dev` so you can exercise a checkout without
replacing an installed `kranz`.

On Windows, run these commands from the repository root after cloning it:

```powershell
go build -o .\bin\kranz-dev.exe ./cmd/kranz
.\bin\kranz-dev.exe --version
```

## Shell completion

The Linux packages install completions already. For other installations using
Bash, Zsh, or Fish:

```bash
kranz completion bash > /usr/share/bash-completion/completions/kranz
kranz completion zsh  > "${fpath[1]}/_kranz"
kranz completion fish > ~/.config/fish/completions/kranz.fish
```

In PowerShell 7, load completion for the current session with:

```powershell
& ([scriptblock]::Create((kranz completion powershell | Out-String)))
```

Add the same line to your PowerShell profile to load it in new sessions.

Completion covers commands, subcommands, and each command's own options,
including the values of options that take a fixed set.
