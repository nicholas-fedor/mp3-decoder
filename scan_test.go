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

// TestScanMeasuresLastFrames checks that a resync near the end of a free-format stream still finds a
// frame when damage gave the stream a frame size that reaches past the end.
//
// The frames hold 417 bytes. Without the third header, the first frame measures 1251 bytes, which is
// the size of the three frames after the junk. The stream thus gives 3 frames before the junk and 1
// after it.
func TestScanMeasuresLastFrames(t *testing.T) {
	t.Parallel()

	damaged := frames(freeHead, 9)
	clear(damaged[2*417 : 2*417+frame.HeaderSize])
	data := slices.Concat(damaged, []byte("junk!"), frames(freeHead, 3))

	decoder, err := OpenStream(t.Context(), bytes.NewReader(data))
	require.NoError(t, err)
	require.Equal(t, 1251, decoder.scanner.first.Size())

	got, err := readSamples(decoder)
	require.ErrorIs(t, err, io.EOF)
	assert.Len(t, got, 4*frame.MaxSamples)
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
