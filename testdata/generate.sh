#!/usr/bin/env bash
# Copyright (c) Nicholas Fedor 2027 <nick@nickfedor.com>
# SPDX-License-Identifier: Apache-2.0
#
# Regenerates the Layer II and Layer III fixtures in this directory and the references decoded from
# them. Requires ffmpeg, lame, twolame and mpg123. Each fixture encodes 0.5 s of a tone or of noise.
#
# Each reference holds every sample mpg123 or ffmpeg decodes from a fixture as 32-bit
# little-endian floats, interleaved by channel. ffmpeg refuses free format, so free.mp3 has only
# mpg123's reference. Neither tool leaves out the encoder delay and padding,
# and both skip the Info frame. versions.txt records the tools that wrote the files.
#
# mpg123 and ffmpeg pick their code by the processor, and each choice rounds differently. The script
# pins both to their portable code, so the references do not depend on that choice.
#
# mpeg1-noise.mp3 has only mpg123's reference. Its channels differ, unlike those of the tone, and one
# reference is enough to check them.
#
# The Layer II references come from ffmpeg's floating-point decoder, mp2float. ffmpeg skips the
# first frame of layer2-joint.mp2 as junk, so that fixture has only mpg123's reference. The
# free-format Layer II fixtures have no references, since mpg123 takes the wrong allocation table
# for them and ffmpeg refuses them. They are checked against layer2-384.mp2, the same tone at a fixed
# bitrate that takes the same table.
#
# golden.txt records the hash of the samples the decoder gives for each fixture. After regenerating
# the fixtures, rerun the decoder package's tests with -update to record their new hashes.

set -euo pipefail
cd "$(dirname "$0")"

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

# Writes the audio of an ffmpeg filter graph to a WAV file.
synthesize() {
    local name=$1 graph=$2
    ffmpeg -cpuflags 0 -hide_banner -loglevel error -y -fflags +bitexact -f lavfi -i "$graph" \
        -map_metadata -1 -flags:a +bitexact -c:a pcm_s16le "$tmp/${name}.wav"
}

# A 440 Hz tone with a click every 0.1 s, whose sharp onsets make the encoder switch to short blocks.
tone() {
    local rate=$1 layout=$2
    synthesize "${rate}-${layout}" \
        "aevalsrc=0.4*sin(2*PI*440*t)+0.9*lt(mod(t\,0.1)\,0.002)*sin(2*PI*3000*t):s=${rate}:d=0.5,aformat=channel_layouts=${layout}"
}

tone 44100 stereo
tone 44100 mono
tone 22050 stereo
tone 8000 mono

# Pink noise, for the benchmarks and for two channels that differ. The first source goes to the middle
# and the second, more quietly, to the side, so both channels of mid/side stereo hold values.
pink="anoisesrc=color=pink:sample_rate=44100:duration=0.5:amplitude=0.5"
synthesize noise \
    "${pink}:seed=1[mid];${pink}:seed=2[side];[mid][side]amerge=inputs=2,pan=stereo|c0=0.75*c0+0.25*c1|c1=0.75*c0-0.25*c1"

lame --silent -V 2 --noreplaygain "$tmp/44100-stereo.wav" mpeg1-joint.mp3
lame --silent -V 2 --noreplaygain "$tmp/noise.wav" mpeg1-noise.mp3
lame --silent -b 64 --noreplaygain "$tmp/44100-mono.wav" mpeg1-mono.mp3
lame --silent -b 64 --noreplaygain "$tmp/22050-stereo.wav" mpeg2.mp3
lame --silent -b 16 --noreplaygain "$tmp/8000-mono.wav" mpeg25.mp3
lame --silent -p -b 128 --noreplaygain "$tmp/44100-stereo.wav" protected.mp3
lame --silent --freeformat -b 400 --noreplaygain "$tmp/44100-stereo.wav" free.mp3

twolame --talkativity 0 --protect --mode j --bitrate 64 "$tmp/44100-stereo.wav" layer2-joint.mp2
twolame --talkativity 0 --mode m --bitrate 96 "$tmp/44100-mono.wav" layer2-mono.mp2
twolame --talkativity 0 --mode s --bitrate 64 "$tmp/22050-stereo.wav" layer2-mpeg2.mp2
twolame --talkativity 0 --freeformat --mode j --bitrate 400 "$tmp/44100-stereo.wav" layer2-free.mp2
twolame --talkativity 0 --freeformat --mode j --bitrate 128 "$tmp/44100-stereo.wav" layer2-free-128.mp2
twolame --talkativity 0 --mode j --bitrate 384 "$tmp/44100-stereo.wav" layer2-384.mp2

# Writes every sample mpg123 decodes from a fixture.
reference_mpg123() {
    local file=$1
    mpg123 --cpu generic --quiet --no-gapless --encoding f32 --stdout "$file" >"${file%.*}.mpg123.f32"
}

# Writes every sample one of ffmpeg's decoders gives for a fixture.
reference_ffmpeg() {
    local file=$1 decoder=$2
    ffmpeg -cpuflags 0 -hide_banner -loglevel error -y -flags2 +skip_manual -c:a "$decoder" -i "$file" \
        -f f32le -c:a pcm_f32le "${file%.*}.ffmpeg.f32"
}

for name in free mpeg1-joint mpeg1-mono mpeg1-noise mpeg2 mpeg25 protected; do
    reference_mpg123 "$name.mp3"
done

for name in mpeg1-joint mpeg1-mono mpeg2 mpeg25 protected; do
    reference_ffmpeg "$name.mp3" mp3float
done

for name in layer2-joint layer2-mono layer2-mpeg2; do
    reference_mpg123 "$name.mp2"
done

for name in layer2-mono layer2-mpeg2; do
    reference_ffmpeg "$name.mp2" mp2float
done

{
    mpg123 --version | head -n 1
    ffmpeg -version | head -n 1
    lame --version | head -n 1
    # twolame exits with 1 after its help.
    { twolame --help 2>&1 || true; } | grep 'TwoLAME version'
} >versions.txt
