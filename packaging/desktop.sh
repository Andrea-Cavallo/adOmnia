#!/usr/bin/env bash
# Run from the checkout root with the release files already in the output directory.
set -euo pipefail
v=${1:?version}
dest=${2:?release directory}
[[ $v =~ ^[0-9]+[.][0-9]+[.][0-9]+$ ]] || exit 2
prefix="$dest/adomnia-$v"
hash() { sha256sum "$1" | cut -d' ' -f1; }
win=$(hash "$prefix-windows-amd64-setup.exe")
mac=$(hash "$prefix-macos-universal.dmg")
linux=$(hash "$prefix-linux-amd64-gtk3-webkitgtk-4.1.tar.gz")
sed -e "s/__VERSION__/$v/g" -e "s/__SHA256_SETUP__/${win^^}/g" packaging/winget/AndreaCavallo.adOmnia.yaml > "$dest/AndreaCavallo.adOmnia.yaml"
sed -e "s/__VERSION__/$v/g" -e "s/__SHA256_MACOS__/$mac/g" packaging/homebrew/Casks/adomnia.rb > "$dest/adomnia.rb"
sed -e "s/__VERSION__/$v/g" -e "s/__SHA256_LINUX__/$linux/g" packaging/flatpak/com.adomnia.app.yml > "$dest/com.adomnia.app.yml"
ruby -c "$dest/adomnia.rb"
# Export the precompiled application offline. Use the same install commands and
# permissions as the builder manifest without installing a full GNOME SDK.
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
mkdir -p "$work/app/files"
cp "$prefix-linux-amd64-gtk3-webkitgtk-4.1.tar.gz" "$work/"
ruby -ryaml -e '
  spec = YAML.load_file(ARGV[0])
  Dir.chdir(ARGV[1]) do
    id, runtime, sdk, branch = spec.values_at("app-id", "runtime", "sdk", "runtime-version")
    File.write("app/metadata", "[Application]\nname=#{id}\nruntime=#{runtime}/x86_64/#{branch}\nsdk=#{sdk}/x86_64/#{branch}\n")
    spec.fetch("modules").first.fetch("build-commands").each do |cmd|
      system("bash", "-ec", cmd.gsub("/app/", "./app/files/"), exception: true)
    end
    system("flatpak", "build-finish", "--command=adomnia", *spec.fetch("finish-args"), "app", exception: true)
  end
' "$dest/com.adomnia.app.yml" "$work"
flatpak build-export "$work/repo" "$work/app" stable
flatpak build-bundle --runtime-repo=https://flathub.org/repo/flathub.flatpakrepo "$work/repo" "$prefix-x86_64.flatpak" com.adomnia.app stable
