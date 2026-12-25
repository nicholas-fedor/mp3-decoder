// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: Apache-2.0

package frame

import (
	"bytes"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/mp3-decoder/internal/mp3test"
)

// Headers the sync tests build frames from.
var (
	// mpeg1Head is an MPEG-1 Layer III header at 128 kbit/s and 44.1 kHz, whose frames hold 417
	// bytes.
	mpeg1Head = mp3test.Header{Version: mp3test.MPEG1, Layer: mp3test.Layer3, Bitrate: 9}
	// mpeg2Head is an MPEG-2 Layer III header at 64 kbit/s and 22.05 kHz, whose frames hold 208
	// bytes.
	mpeg2Head = mp3test.Header{Version: mp3test.MPEG2, Layer: mp3test.Layer3, Bitrate: 8}
	// layer2Head is an MPEG-1 Layer II header at 128 kbit/s and 44.1 kHz, whose frames hold 417
	// bytes.
	layer2Head = mp3test.Header{Version: mp3test.MPEG1, Layer: mp3test.Layer2, Bitrate: 8}
	// freeHead is a free-format MPEG-1 Layer III header at 44.1 kHz.
	freeHead = mp3test.Header{Version: mp3test.MPEG1, Layer: mp3test.Layer3}
	// layer1FreeHead is a free-format MPEG-1 Layer I header at 44.1 kHz.
	layer1FreeHead = mp3test.Header{Version: mp3test.MPEG1, Layer: mp3test.Layer1}
)

// padded returns head with its padding bit set.
func padded(head mp3test.Header) mp3test.Header {
	head.Padding = true

	return head
}

// TestFind covers confirmed frames, false syncs, the accept filter and windows that end too soon.
func TestFind(t *testing.T) {
	t.Parallel()

	two := slices.Concat(mpeg1Head.Frame(417), mpeg1Head.Frame(417))
	isLayer3 := func(h Header) bool { return h.Layer == Layer3 }

	// tests holds windows, the filter, and where a frame is found. An unconfirmed row gives the offset
	// where the search of a longer window starts.
	tests := []struct {
		name      string
		window    []byte
		accept    func(Header) bool
		at        int
		confirmed bool
	}{
		{name: "frame at the start", window: two, at: 0, confirmed: true},
		{name: "junk before the frame", window: slices.Concat([]byte{0x00, 0x11, 0xff, 0x00}, two), at: 4, confirmed: true},
		{
			name:      "bytes of 0xff before the frame",
			window:    slices.Concat(bytes.Repeat([]byte{0xff}, 9), two),
			at:        9,
			confirmed: true,
		},
		{name: "false sync before the frame", window: slices.Concat(mpeg1Head.Frame(10), two), at: 10, confirmed: true},
		{
			name:   "stream changes at the next header",
			window: slices.Concat(mpeg1Head.Frame(417), mpeg2Head.Frame(208), mpeg2Head.Frame(208)),
			at:     417, confirmed: true,
		},
		{
			name:   "accept skips other frames",
			window: slices.Concat(layer2Head.Frame(417), layer2Head.Frame(417), two),
			accept: isLayer3, at: 834, confirmed: true,
		},
		{name: "window ends before the next header", window: two[:419], at: 0},
		{name: "window ends after a header", window: slices.Concat([]byte{0xff}, mpeg1Head.Bytes()), at: 1},
		{name: "no frame", window: make([]byte, 16), at: 13},
		{name: "shorter than a header", window: []byte{0xff, 0xfb}, at: 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			at, head, confirmed := Find(tt.window, tt.accept)

			assert.Equal(t, tt.at, at)
			assert.Equal(t, tt.confirmed, confirmed)

			if confirmed {
				want, _ := Parse(tt.window[at:])
				assert.Equal(t, want, head)
			}
		})
	}
}

// TestFindFreeFormat checks that Find measures free-format frames of each padding and slot size, down
// to frames that hold only a header, and that the measured bitrate gives the frame sizes back.
func TestFindFreeFormat(t *testing.T) {
	t.Parallel()

	// tests holds windows of three frames and the size of the first one with its padding. The headers
	// off the slot grid lie 50 bytes apart, which is no whole number of 4-byte slots.
	tests := []struct {
		name   string
		window []byte
		size   int
	}{
		{"unpadded first", slices.Concat(freeHead.Frame(300), padded(freeHead).Frame(301), freeHead.Frame(300)), 300},
		{"padded first", slices.Concat(padded(freeHead).Frame(301), freeHead.Frame(300), padded(freeHead).Frame(301)), 301},
		{
			"Layer I slots",
			slices.Concat(layer1FreeHead.Frame(96), padded(layer1FreeHead).Frame(100), layer1FreeHead.Frame(96)), 96,
		},
		{
			"Layer I headers off the slot grid",
			slices.Concat(
				mp3test.Place(layer1FreeHead.Frame(96), 50, layer1FreeHead.Bytes()),
				mp3test.Place(padded(layer1FreeHead).Frame(100), 4, layer1FreeHead.Bytes()),
				layer1FreeHead.Frame(96),
			),
			96,
		},
		{
			"header of another stream halfway through the frame",
			slices.Concat(
				mp3test.Place(freeHead.Frame(300), 150, mpeg2Head.Bytes()), freeHead.Frame(300), freeHead.Frame(300),
			),
			300,
		},
		{
			"headers of its own stream and another one inside the frame",
			slices.Concat(
				mp3test.Place(mp3test.Place(freeHead.Frame(300), 100, freeHead.Bytes()), 150, mpeg2Head.Bytes()),
				freeHead.Frame(300), freeHead.Frame(300),
			),
			300,
		},
		{"only a header", slices.Repeat(freeHead.Bytes(), 3), HeaderSize},
		{"largest unpadded", slices.Repeat(freeHead.Frame(MaxSize-1), 3), MaxSize - 1},
		{"largest padded", slices.Repeat(padded(freeHead).Frame(MaxSize), 3), MaxSize},
		{"largest unpadded in Layer I", slices.Repeat(layer1FreeHead.Frame(MaxSize-layer1Slot), 3), MaxSize - layer1Slot},
		{"largest padded in Layer I", slices.Repeat(padded(layer1FreeHead).Frame(MaxSize), 3), MaxSize},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			at, head, confirmed := Find(tt.window, nil)

			require.True(t, confirmed)
			assert.Zero(t, at)
			assert.True(t, head.Free)
			assert.Equal(t, tt.size, head.Size())
		})
	}
}

// TestFindNext checks that a search in a free-format stream of a known frame size confirms a frame of
// that size by one header, and that it measures frames of another size or another stream.
//
// The window that ends before the next header holds three smaller frames, which [Find] would measure.
func TestFindNext(t *testing.T) {
	t.Parallel()

	_, known, confirmed := Find(slices.Repeat(freeHead.Frame(300), 3), nil)
	require.True(t, confirmed)

	layer2FreeHead := mp3test.Header{Version: mp3test.MPEG1, Layer: mp3test.Layer2}

	// tests holds what follows damage in a stream of 300-byte frames, and the frame found in it.
	tests := []struct {
		name      string
		window    []byte
		at        int
		size      int
		confirmed bool
	}{
		{"junk before two frames", slices.Concat(make([]byte, 5), slices.Repeat(freeHead.Frame(300), 2)), 5, 300, true},
		{"padded", slices.Concat(padded(freeHead).Frame(301), freeHead.Frame(300)), 0, 301, true},
		{"window ends before the next header", slices.Repeat(freeHead.Frame(100), 3), 0, 0, false},
		{"three frames of another size", slices.Repeat(freeHead.Frame(200), 3), 0, 200, true},
		{"two frames of another size", slices.Repeat(freeHead.Frame(200), 2), 0, 0, false},
		{"another stream", slices.Repeat(mpeg1Head.Frame(417), 2), 0, 417, true},
		{"two frames of another free-format stream", slices.Repeat(layer2FreeHead.Frame(300), 2), 0, 0, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			at, head, confirmed := known.FindNext(tt.window, nil)

			assert.Equal(t, tt.at, at)
			assert.Equal(t, tt.confirmed, confirmed)

			if confirmed {
				assert.Equal(t, tt.size, head.Size())
			}
		})
	}
}

// TestStreamBitrate checks that damage and junk among the first frames of a free-format stream do not
// change its bitrate, and neither do the frames after another stream. It also checks that a header
// keeps its own bitrate when no frame can be measured or the stream is not free format, and when a
// longer window is needed.
//
// The header's own bitrate gives frames of 200 bytes.
func TestStreamBitrate(t *testing.T) {
	t.Parallel()

	whole, junk, lost := freeHead.Frame(300), make([]byte, 50), make([]byte, 300)
	large := padded(freeHead).Frame(301)
	lookalike := mp3test.Place(freeHead.Frame(300), 120, freeHead.Bytes())
	halves := mp3test.Place(freeHead.Frame(300), 150, freeHead.Bytes())
	thirds := mp3test.Place(mp3test.Place(freeHead.Frame(300), 100, freeHead.Bytes()), 200, freeHead.Bytes())
	run := mp3test.Place(freeHead.Frame(300), 100, slices.Repeat(freeHead.Bytes(), 12))
	other, otherFree := slices.Repeat(mpeg1Head.Frame(417), 2), slices.Repeat(layer1FreeHead.Frame(96), 3)
	falseHead := mp3test.Place(make([]byte, 50), 20, mpeg1Head.Bytes())

	// tests holds the first bytes of streams, the frame size their bitrate gives, and whether that
	// bitrate is final.
	tests := []struct {
		name   string
		window []byte
		head   mp3test.Header
		size   int
		final  bool
	}{
		{"no damage", slices.Repeat(whole, 10), freeHead, 300, true},
		{"padded frames", slices.Repeat(slices.Concat(padded(freeHead).Frame(301), whole), 5), freeHead, 300, true},
		{"Layer I", slices.Repeat(layer1FreeHead.Frame(96), 10), layer1FreeHead, 96, true},
		{"fixed bitrate", mpeg1Head.Frame(417), mpeg1Head, 200, true},
		{"second header lost", slices.Concat(whole, lost, slices.Repeat(whole, 10)), freeHead, 300, true},
		{
			"every second header lost at first",
			slices.Concat(slices.Repeat(slices.Concat(whole, lost), 5), slices.Repeat(whole, 5)), freeHead, 300, true,
		},
		{
			"every second header lost at first, padded frames",
			slices.Concat(slices.Repeat(slices.Concat(large, make([]byte, 301)), 5), slices.Repeat(large, 5)),
			freeHead, 300, true,
		},
		{
			"equal junk after the first two frames",
			slices.Concat(slices.Repeat(slices.Concat(whole, junk), 2), slices.Repeat(whole, 10)), freeHead, 300, false,
		},
		{
			"equal loss from the first two frames",
			slices.Concat(slices.Repeat(whole[:250], 2), slices.Repeat(whole, 10)), freeHead, 300, false,
		},
		{"bytes like a header in every frame", slices.Repeat(lookalike, 10), freeHead, 300, true},
		{
			"bytes like a header halfway through one frame",
			slices.Concat(slices.Repeat(whole, 5), halves, slices.Repeat(whole, 5)), freeHead, 300, false,
		},
		{
			"bytes like headers at each third of one frame",
			slices.Concat(slices.Repeat(whole, 5), thirds, slices.Repeat(whole, 5)), freeHead, 300, false,
		},
		{
			"a run of bytes like headers in one frame",
			slices.Concat(slices.Repeat(whole, 3), run, slices.Repeat(whole, 6)), freeHead, 300, true,
		},
		{
			"tie between two sizes",
			slices.Concat(slices.Repeat(freeHead.Frame(417), 2), slices.Repeat(whole, 3)), freeHead, 300, false,
		},
		{
			"another stream after three frames",
			slices.Concat(slices.Repeat(whole, 3), other, slices.Repeat(freeHead.Frame(417), 20)), freeHead, 300, true,
		},
		{
			"another free-format stream after three frames",
			slices.Concat(slices.Repeat(whole, 3), otherFree, slices.Repeat(freeHead.Frame(417), 20)),
			freeHead, 300, true,
		},
		{
			"false header of another stream in equal junk",
			slices.Concat(slices.Repeat(slices.Concat(whole, falseHead), 2), slices.Repeat(whole, 10)),
			freeHead, 300, false,
		},
		{"seven frames measured", slices.Repeat(whole, 9), freeHead, 300, false},
		{"no frame measured", slices.Repeat(whole, 2), freeHead, 200, false},
		{"longest window", make([]byte, StreamHeadSize), freeHead, 200, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			head, ok := Parse(tt.head.Bytes())
			require.True(t, ok)

			head.Bitrate = head.freeBitrate(200)

			bitrate, final := head.StreamBitrate(tt.window)
			assert.Equal(t, tt.final, final)

			head.Bitrate = bitrate
			assert.Equal(t, tt.size, head.Size())
		})
	}
}

// TestFindFreeFormatTooLarge checks that Find takes no frame of a free-format stream whose padded
// frames would pass [MaxSize], even where the frame itself does not.
func TestFindFreeFormatTooLarge(t *testing.T) {
	t.Parallel()

	for _, head := range []mp3test.Header{freeHead, layer1FreeHead} {
		_, _, confirmed := Find(slices.Repeat(head.Frame(MaxSize), 3), nil)

		assert.False(t, confirmed)
	}
}

// TestFindFreeFormatUnconfirmed covers free-format frames that the headers after them do not confirm.
func TestFindFreeFormatUnconfirmed(t *testing.T) {
	t.Parallel()

	// tests holds windows and the offset where the search of a longer window starts. That is the frame
	// itself while a longer window may still confirm it, and the end of the window otherwise.
	tests := []struct {
		name   string
		window []byte
		at     int
	}{
		{"window ends before the second header", freeHead.Frame(300), 0},
		{"window ends before the third header", slices.Repeat(freeHead.Frame(300), 2), 0},
		{"no second header", freeHead.Frame(2 * MaxSize), 2*MaxSize - HeaderSize + 1},
		{
			"no third header",
			slices.Concat(freeHead.Frame(300), freeHead.Frame(2*MaxSize)), 300 + 2*MaxSize - HeaderSize + 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			at, _, confirmed := Find(tt.window, nil)

			assert.Equal(t, tt.at, at)
			assert.False(t, confirmed)
		})
	}
}
