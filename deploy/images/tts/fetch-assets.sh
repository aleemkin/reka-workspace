#!/bin/sh
set -eu

assets=${1:?asset directory required}
mkdir -p "$assets/voices" "$assets/previews"
cd "$assets"
assets=$(pwd)
release=https://github.com/kyutai-labs/pocket-tts/releases/download/v4.0.1
archive=pocket-tts-3.3.0-x86_64-unknown-linux-gnu.tar.gz
model=https://huggingface.co/kyutai/pocket-tts-without-voice-cloning/resolve/a7056f505a4a8ca72d8b5fb1440071d6f1a35739/languages/english_2026-10

fetch() {
    path=$1
    checksum=$2
    url=$3
    if [ ! -f "$path" ] || ! printf '%s  %s\n' "$checksum" "$path" | sha256sum -c --status; then
        curl -fsSL --retry 3 --max-time 180 "$url" -o "$path.part"
        printf '%s  %s\n' "$checksum" "$path.part" | sha256sum -c
        mv "$path.part" "$path"
    fi
}

fetch "$archive" 9abff0aa138a804e44052952d8c3bdaae247fb267ca8f4b83fe178897d1a0559 "$release/$archive"
prefix=pocket-tts-3.3.0-x86_64-unknown-linux-gnu
tar -xzf "$archive" --strip-components=1 "$prefix/pocket-tts"
fetch model.safetensors 4c56cbd171c63e8a26ea61f5d48b8a0cd8f3c51f4652c0ab9a19bfcced8c931d "$model/model.safetensors"
fetch tokenizer.json f498428e1eafee50492f7be13dc9bfafcfc12e508cd0eb1b01c92ecd5d8c6687 "$model/tokenizer.json"
while read -r voice checksum; do
    fetch "voices/$voice.safetensors" "$checksum" "$model/embeddings/$voice.safetensors"
done <<'VOICES'
alba 5850f417028fb2bf6de31e5e395e56ee7a21ac0e52ef31aebd4a6a2847d72e9c
mary fc75f7c7cefa8c0b1957ac564037dfaac053dd067ceeffff27982f87314b5a35
vera fe136ebb9c88b65803e73ab8fc04fcc7faaa5aa790559bdab3d2382826eea44a
anna 626a19a37e3cbf5cac1e6893748c3f0dd2081b26b1ce787ae0deb42cb1ddb7f6
marius 05621a1fa88bfe110063dd6fd206d0262891e374a36a04edc309317e961f14c9
charles 007c66f069aa3a564139974e5d4e1e1902ae95d91e76963bee64f4309a75cf8f
VOICES
fetch english.upstream.yaml dd92bc4b65b4721dc4f25b9d7664500cc90f7130526c4f0bdb832f686c54b3be https://raw.githubusercontent.com/kyutai-labs/pocket-tts/v4.0.1/pocket_tts/config/english_2026-10.yaml
sed -E "s|^(weights_path(_without_voice_cloning)?:).*|\1 $assets/model.safetensors|; s|^( +tokenizer_path:).*|\1 $assets/tokenizer.json|" english.upstream.yaml > english.yaml
{
    tar -xzOf "$archive" "$prefix/LICENSE"
    printf '\n'
    cat "${REKA_TTS_NOTICES:?set the path to the project third-party notices}"
} > THIRD_PARTY_NOTICES
rm "$archive" english.upstream.yaml
