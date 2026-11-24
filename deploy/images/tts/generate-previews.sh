#!/bin/sh
set -eu
assets=${1:?asset directory required}
adapter=${2:?reka-tts executable required}
dialogue=$("$adapter" dialogue)
for voice in alba mary vera anna marius charles; do
    nice -n 19 "$assets/pocket-tts" generate --config "$assets/english.yaml" \
        --voice "$assets/voices/$voice.safetensors" --text "$dialogue" \
        --output-path "$assets/previews/$voice.wav"
done
