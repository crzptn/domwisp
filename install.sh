#!/bin/sh
set -eu

repo=crzptn/domwisp
dir=$HOME/.domwisp/bin
version=${VERSION:-latest}

case "$(uname -s) $(uname -m)" in
    "Linux x86_64") target=linux_amd64 ;;
    "Linux aarch64"|"Linux arm64") target=linux_arm64 ;;
    "Darwin x86_64") target=darwin_amd64 ;;
    "Darwin arm64") target=darwin_arm64 ;;
    *) echo 'No prebuilt binary for this system. Build Domwisp from source.' >&2; exit 1 ;;
esac

if [ "$version" = latest ]; then
    url=https://github.com/$repo/releases/latest/download
else
    url=https://github.com/$repo/releases/download/$version
fi

mkdir -p "$dir"
tmp=$(mktemp -d "$dir/.install.XXXXXXXX")
trap 'rm -rf "$tmp"' EXIT
cd "$tmp"

# GoReleaser includes the version in each archive name.
curl -fsSL "$url/checksums.txt" -o checksums.txt
awk -v target="$target" '
    $2 ~ ("^domwisp_[0-9A-Za-z.+-]+_" target "[.]tar[.]gz$") { print; matches++ }
    END { exit matches != 1 }
' checksums.txt > checksum || {
    echo "Expected one release archive for $target in checksums.txt" >&2
    exit 1
}
read -r _ asset < checksum
echo "Downloading $asset"
curl -fsSL "$url/$asset" -o "$asset"
if command -v sha256sum >/dev/null 2>&1; then
    sha256sum -c checksum
else
    shasum -a 256 -c checksum
fi

tar -xzf "$asset"
if [ -f LICENCE ]; then
    install -m 644 LICENCE "$HOME/.domwisp/LICENCE"
fi
chmod 755 domwisp
mv -f domwisp "$dir/domwisp"

# shellcheck disable=SC2016
path_line='export PATH="$HOME/.domwisp/bin:$PATH"'
shell_name=${SHELL:-sh}
case "${shell_name##*/}" in
    zsh) profile=${ZDOTDIR:-$HOME}/.zshrc ;;
    fish)
        profile=${XDG_CONFIG_HOME:-$HOME/.config}/fish/config.fish
        # shellcheck disable=SC2016
        path_line='fish_add_path "$HOME/.domwisp/bin"'
        ;;
    bash)
        profile=$HOME/.bashrc
        case "$target" in darwin_*) profile=$HOME/.bash_profile ;; esac
        ;;
    *) profile=$HOME/.profile ;;
esac
mkdir -p "$(dirname "$profile")"
grep -Fqx "$path_line" "$profile" 2>/dev/null || printf '\n%s\n' "$path_line" >> "$profile"
echo "Installed Domwisp to $dir/domwisp"
printf 'Restart your shell or run the following command\n%s\n' "$path_line"
