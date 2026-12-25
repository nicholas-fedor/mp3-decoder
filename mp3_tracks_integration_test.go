// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: Apache-2.0

package mp3_test

import (
	"bytes"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/mp3-decoder"
	"github.com/nicholas-fedor/mp3-decoder/frame"
	"github.com/nicholas-fedor/mp3-decoder/internal/mp3test"
)

// TestFreeFormatTracks checks that a free-format track joined to one with another frame size decodes
// as it does alone, whatever lies between the two.
//
// The filterbanks carry samples from one track into the next, so the samples of the second track's
// first two frames are not compared.
func TestFreeFormatTracks(t *testing.T) {
	t.Parallel()

	layer2Small, _ := audioFrames(t, "layer2-free-128.mp2")
	layer2Large, _ := audioFrames(t, "layer2-free.mp2")
	layer3Small := freeFormat(t, "mpeg1-mono.mp3")
	layer3Large, _ := audioFrames(t, "free.mp3")

	// tests holds two tracks, what lies between them, and the resyncs that takes.
	tests := []struct {
		name    string
		first   []byte
		between []byte
		second  []byte
		resyncs int64
	}{
		{"Layer II, larger frames", layer2Small, nil, layer2Large, 0},
		{"Layer II, smaller frames", layer2Large, nil, layer2Small, 0},
		{"Layer III, larger frames", layer3Small, nil, layer3Large, 0},
		{"Layer III, smaller frames", layer3Large, nil, layer3Small, 0},
		{"after a tag", layer2Large, mp3test.ID3v1(), layer2Small, 0},
		{"after junk", layer2Large, make([]byte, 77), layer2Small, 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			decoder := openFile(t, slices.Concat(tt.first, tt.between, tt.second))
			length, _ := decoder.Len()
			got := readAll(t, decoder, 1000)

			first, second := decodeBytes(t, tt.first), decodeBytes(t, tt.second)
			skipped := 2 * frame.MaxSamples

			require.Len(t, got, len(first)+len(second))
			assert.Equal(t, int64(len(got)), length)
			assert.True(t, slices.Equal(first, got[:len(first)]), "the first track's samples differ")
			assert.True(t, slices.Equal(second[skipped:], got[len(first)+skipped:]), "the second track's samples differ")
			assert.Equal(t, tt.resyncs, decoder.Stats().Resyncs)
		})
	}
}

// TestFreeFormatTrackMultiples checks that no frame is lost when the frames of one free-format track
// are a multiple of another's size, so that a header lies wherever the first track's size puts one.
func TestFreeFormatTrackMultiples(t *testing.T) {
	t.Parallel()

	// tests holds the sizes of the frames of two tracks.
	tests := []struct {
		name   string
		first  int
		second int
	}{
		{"half the size", 600, 300},
		{"a third of the size", 900, 300},
		{"twice the size", 300, 600},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			head := mp3test.Header{Version: mp3test.MPEG1, Layer: mp3test.Layer2}
			stream := slices.Concat(slices.Repeat(head.Frame(tt.first), 20), slices.Repeat(head.Frame(tt.second), 20))

			assert.Len(t, decodeBytes(t, stream), 40*frame.MaxSamples)
		})
	}
}

// TestFreeFormatTrackRetried checks that a read error near the start of a second free-format track
// loses no sample and does not change the track's frame size.
//
// The second track starts at byte 16680. The source gives 500 bytes a read and fails once, at each of
// the reads from byte 15000 to byte 32000 in turn.
func TestFreeFormatTrackRetried(t *testing.T) {
	t.Parallel()

	small, _ := audioFrames(t, "layer2-free-128.mp2")
	large, _ := audioFrames(t, "layer2-free.mp2")

	stream := slices.Concat(small, small, large)
	want := decodeBytes(t, stream)

	for at := int64(15000); at < 32000; at += 500 {
		source := &interruptedFile{Reader: bytes.NewReader(stream), interrupt: func() error { return errRead }, at: at}

		decoder, err := mp3.OpenStream(t.Context(), source)
		require.NoError(t, err)

		got := make([][2]float64, len(want))

		read, err := decoder.Read(got)
		require.ErrorIs(t, err, errRead)

		source.interrupt = nil

		got = append(got[:read], readAll(t, decoder, 1000)...)

		require.True(t, slices.Equal(want, got), "the samples differ after a failure at byte %d", at)
	}
}

// freeFormat reads a fixture as [audioFrames] does and makes its frames free format.
//
// It clears each header's bitrate index, which changes nothing else in a frame without a CRC.
func freeFormat(tb testing.TB, name string) []byte {
	tb.Helper()

	data, starts := audioFrames(tb, name)
	for _, start := range starts {
		data[start+2] &= 0x0f
	}

	return data
}
