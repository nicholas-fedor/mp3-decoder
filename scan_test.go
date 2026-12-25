// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: Apache-2.0

package mp3

import (
	"bytes"
	"context"
	"io"
	"math"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/mp3-decoder/frame"
	"github.com/nicholas-fedor/mp3-decoder/internal/mp3test"
)

// TestScanPastUnconfirmable checks that a header in junk whose frame would end past the end of the
// stream stops neither opening nor a resync, when real frames follow it.
//
// The header claims a frame of 1045 bytes at 320 kbit/s, and the two frames after it hold 834. A
// byte of junk before it keeps it from the place where the next frame is expected, where it would
// be the last frame, cut short.
func TestScanPastUnconfirmable(t *testing.T) {
	t.Parallel()

	fake := mp3test.Header{Version: mp3test.MPEG1, Layer: mp3test.Layer3, Bitrate: 14}.Bytes()

	// tests holds streams with that header before or between their frames, and the frames they give.
	tests := []struct {
		name   string
		stream []byte
		want   int
	}{
		{"opening", slices.Concat(fake, frames(stereoHead, 2)), 2},
		{"resync", slices.Concat(frames(stereoHead, 3), []byte{0}, fake, frames(stereoHead, 2)), 5},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			decoder, err := OpenStream(t.Context(), bytes.NewReader(tt.stream))
			require.NoError(t, err)

			got, err := readSamples(decoder)
			require.ErrorIs(t, err, io.EOF)
			assert.Len(t, got, tt.want*frame.MaxSamples)
		})
	}
}

// TestScanMeasuresFirstFrames checks that a free-format stream keeps its frame size when its first
// frame measures a wrong one, or when frames of another size follow a stream joined to it.
//
// The frames hold 417 bytes. Without the second, fourth and sixth header, the first frame measures
// twice that size. With two false headers inside it, it measures 100 bytes.
func TestScanMeasuresFirstFrames(t *testing.T) {
	t.Parallel()

	lost, lookalike := frames(freeHead, 12), frames(freeHead, 12)
	for _, at := range []int{1, 3, 5} {
		clear(lost[at*417 : at*417+frame.HeaderSize])
	}

	copy(lookalike[100:], freeHead.Bytes())
	copy(lookalike[200:], freeHead.Bytes())

	joined := slices.Concat(frames(freeHead, 3), frames(stereoHead, 3), slices.Repeat(freeHead.Frame(300), 10))

	// tests holds streams, with the frames each gives and the resyncs that takes.
	tests := []struct {
		name    string
		data    []byte
		frames  int
		resyncs int64
	}{
		{"headers lost", lost, 9, 3},
		{"false headers", lookalike, 12, 0},
		{"another stream after three frames", joined, 3, 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			decoder, err := OpenStream(t.Context(), bytes.NewReader(tt.data))
			require.NoError(t, err)

			got, err := readSamples(decoder)
			require.ErrorIs(t, err, io.EOF)
			assert.Len(t, got, tt.frames*frame.MaxSamples)
			assert.Equal(t, tt.resyncs, decoder.Stats().Resyncs)
		})
	}
}

// TestScanMeasuresBufferedFrames checks that opening a free-format stream reads no further once the
// longest window that can be measured is buffered.
//
// The stream holds three frames, then zeros to the end of that window. The source fails after it.
func TestScanMeasuresBufferedFrames(t *testing.T) {
	t.Parallel()

	data := make([]byte, 2*frame.StreamHeadSize)
	copy(data, frames(freeHead, 3))

	decoder, err := OpenStream(t.Context(), &failingReader{Reader: bytes.NewReader(data), reads: frame.StreamHeadSize})
	require.NoError(t, err)
	assert.Equal(t, 417, decoder.scanner.first.Size())
}

// TestScanMeasuresLastFrames checks that a resync near the end of a free-format stream still finds a
// frame when damage gave the stream a frame size that reaches past the end.
//
// The frames hold 417 bytes. Only every third of the first 36 is there, with zeros in place of the
// others. The stream's frames thus measure 1251 bytes, which is the size of the three frames after
// the junk. The stream gives 12 frames before the junk and 1 after it.
func TestScanMeasuresLastFrames(t *testing.T) {
	t.Parallel()

	damaged := slices.Repeat(slices.Concat(frames(freeHead, 1), make([]byte, 2*417)), 12)
	data := slices.Concat(damaged, []byte("junk!"), frames(freeHead, 3))

	decoder, err := OpenStream(t.Context(), bytes.NewReader(data))
	require.NoError(t, err)
	require.Equal(t, 1251, decoder.scanner.first.Size())

	got, err := readSamples(decoder)
	require.ErrorIs(t, err, io.EOF)
	assert.Len(t, got, 13*frame.MaxSamples)
	assert.Equal(t, int64(1), decoder.Stats().Resyncs)
}

// TestScannerSeek checks that seeks forward, back and past the end stand the scanner at the frame
// wanted, and that a canceled seek leaves it where it stands.
func TestScannerSeek(t *testing.T) {
	t.Parallel()

	data := slices.Concat(frames(stereoHead, 2), []byte("junk"), frames(stereoHead, 3))

	walker := scanner{source: source{reader: bytes.NewReader(data), file: bytes.NewReader(data), end: int64(len(data))}}
	require.NoError(t, walker.open(t.Context()))

	// The frames after the junk start 4 bytes later.
	starts := []int64{0, 417, 838, 1255, 1672}

	for _, target := range []int64{3, 1, 4, 0, 2, 2} {
		require.NoError(t, walker.seek(t.Context(), target))
		assert.Equal(t, target, walker.frames)

		_, _, _, err := walker.frame(t.Context())
		require.NoError(t, err)
		assert.Equal(t, starts[target]+417, walker.source.passed, "frame %d", target)
	}

	require.NoError(t, walker.seek(t.Context(), math.MaxInt64))
	assert.Equal(t, int64(5), walker.frames)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	require.ErrorIs(t, walker.seek(ctx, 3), context.Canceled)
	assert.Equal(t, int64(5), walker.frames)
}

// TestScannerPreroll checks that a seek starts early enough for the smallest frames before the one
// wanted, even when no walk has met them yet.
//
// The tag counts every frame of three free-format tracks, so opening the file walks none of them. The
// frames of the second track are large enough for the tag's count to fit the audio. Those of the third
// have room for 212 bytes of main data after a CRC, so 3 of them hold the 511 bytes a frame reaches
// back.
func TestScannerPreroll(t *testing.T) {
	t.Parallel()

	audio := slices.Concat(
		slices.Repeat(freeHead.Frame(500), 20),
		slices.Repeat(freeHead.Frame(900), 20),
		slices.Repeat(freeHead.Frame(250), 20),
	)
	tag := mp3test.Place(freeHead.Frame(500), frame.HeaderSize+32, mp3test.Tag{
		Magic: "Info", Flags: mp3test.HasFrames | mp3test.HasBytes, Frames: 60, Size: uint32(500 + len(audio)),
	}.Bytes())

	file := bytes.NewReader(slices.Concat(tag, audio))
	walker := scanner{source: source{reader: file, file: file, end: file.Size()}}

	require.NoError(t, walker.open(t.Context()))

	count, err := walker.countFrames(t.Context())
	require.NoError(t, err)
	require.Equal(t, int64(60), count)
	require.Zero(t, walker.frames)

	require.NoError(t, walker.preroll(t.Context(), 55))
	assert.Equal(t, int64(51), walker.frames)
	assert.Equal(t, 250, walker.track.Size())

	require.NoError(t, walker.preroll(t.Context(), 10))
	assert.Equal(t, int64(6), walker.frames)
	assert.Equal(t, 500, walker.track.Size())
}

// TestScannerSeekAfterError checks that a seek forgets the junk or the tag in which a read error
// stopped the scanner.
func TestScannerSeekAfterError(t *testing.T) {
	t.Parallel()

	// tests holds what lies between the first two frames and the last. The file fails after its first
	// 900 bytes, which end inside it.
	tests := []struct {
		name    string
		between []byte
	}{
		{"junk", make([]byte, 200)},
		{"a tag", mp3test.ID3v2{Body: 200}.Bytes()},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			data := slices.Concat(frames(stereoHead, 2), tt.between, frames(stereoHead, 1))
			file := &failingReader{Reader: bytes.NewReader(data), reads: 900}
			walker := scanner{source: source{reader: file, file: file, end: int64(len(data))}}

			require.NoError(t, walker.open(t.Context()))
			require.ErrorIs(t, walker.seek(t.Context(), 3), errSource)

			file.reads = len(data)

			require.NoError(t, walker.seek(t.Context(), 0))

			_, _, resynced, err := walker.frame(t.Context())
			require.NoError(t, err)
			assert.False(t, resynced)
			assert.Equal(t, int64(417), walker.source.passed)
		})
	}
}

// TestScannerCanceled checks that opening and a seek fail at the read that cancels the context,
// whatever the read gives.
func TestScannerCanceled(t *testing.T) {
	t.Parallel()

	// tests holds bytes that take many reads to move past, and frames that one read gives whole.
	tests := []struct {
		name string
		data []byte
	}{
		{"many tags", bytes.Repeat(mp3test.ID3v1(), 1000)},
		{"one large tag", mp3test.ID3v2{Body: 128000}.Bytes()},
		{"junk", make([]byte, 128000)},
		{"frames", frames(stereoHead, 3)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			file := &cancelingReader{Reader: bytes.NewReader(tt.data), cancel: cancel}
			opener := scanner{source: source{reader: file}}

			require.ErrorIs(t, opener.open(ctx), context.Canceled)
			assert.Equal(t, 1, file.reads, "opening")

			walker := scanner{source: source{reader: bytes.NewReader(frames(stereoHead, 2))}}
			require.NoError(t, walker.open(t.Context()))

			ctx, cancel = context.WithCancel(t.Context())
			defer cancel()

			file = &cancelingReader{Reader: bytes.NewReader(tt.data), cancel: cancel}
			walker.source.reader = file

			require.ErrorIs(t, walker.seek(ctx, 3), context.Canceled)
			assert.Equal(t, 1, file.reads, "seeking")
		})
	}
}
