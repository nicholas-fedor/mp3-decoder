// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: Apache-2.0

package frame

import (
	"encoding/binary"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/mp3-decoder/internal/mp3test"
)

// ignoredBits selects the header bits Parse ignores.
//
// They are the private bit, copyright, original and emphasis.
const ignoredBits = 0x0000010f

// FuzzParse checks that the bits Parse ignores do not change its result, and that an accepted
// header's sizes and counts lie in range.
//
// The seed corpus holds one header of each version and layer, free format and a header with no
// sync word.
func FuzzParse(f *testing.F) {
	for _, head := range []mp3test.Header{
		mpeg1Head,
		{Version: mp3test.MPEG2, Layer: mp3test.Layer3, Bitrate: 9, Mode: mp3test.JointStereo, Extension: 2, Padding: true},
		{Version: mp3test.MPEG25, Layer: mp3test.Layer3, Bitrate: 1, Rate: 2, Mode: mp3test.Mono, Protected: true},
		{Version: mp3test.MPEG1, Layer: mp3test.Layer1, Bitrate: 14, Rate: 1},
		{Version: mp3test.MPEG2, Layer: mp3test.Layer2, Bitrate: 1, Rate: 1},
		freeHead,
	} {
		f.Add(head.Bytes())
	}

	f.Add([]byte{0xff, 0xdb, 0x90, 0x00})

	f.Fuzz(func(t *testing.T, b []byte) {
		head, ok := Parse(b)
		if !ok {
			return
		}

		flipped := binary.BigEndian.AppendUint32(nil, binary.BigEndian.Uint32(b)^ignoredBits)
		again, ok := Parse(flipped)
		require.True(t, ok)
		assert.Equal(t, head, again)

		assert.Contains(t, []int{384, 576, 1152}, head.Samples())
		assert.Contains(t, []int{1, 2}, head.Channels())
		assert.Equal(t, head.Free, head.Size() == 0)

		if !head.Free {
			assert.GreaterOrEqual(t, head.Size(), head.DataAt())
		}
	})
}

// FuzzFind checks the offsets Find returns and the frames it confirms.
//
// Every offset lies within the window. A confirmed frame parses to the returned header, and a
// header of its stream follows it. No frame of its bitrate is smaller than a header or larger than
// [MaxSize]. A search that knows the returned header finds the same frame. The frame size that the
// whole window gives a free-format stream fits the window. A final one stays the same when the window
// grows.
//
// The seed corpus holds two frames, junk before them, a window that ends before the second header and
// three free-format streams. One of those has the largest frames, and one has frames of only a header.
func FuzzFind(f *testing.F) {
	two := slices.Concat(mpeg1Head.Frame(417), mpeg1Head.Frame(417))
	free := slices.Concat(freeHead.Frame(300), freeHead.Frame(300), freeHead.Frame(300))

	largest := slices.Repeat(freeHead.Frame(MaxSize-1), 3)
	smallest := slices.Repeat(freeHead.Bytes(), 3)
	junk := slices.Concat([]byte{0xff, 0xfe, 0x00}, two)

	for _, window := range [][]byte{two, junk, free, largest, smallest, two[:419]} {
		f.Add(window)
	}

	f.Fuzz(func(t *testing.T, window []byte) {
		at, head, found := Find(window, nil)

		require.GreaterOrEqual(t, at, 0)
		require.LessOrEqual(t, at, len(window))

		if !found {
			return
		}

		parsed, ok := Parse(window[at:])
		require.True(t, ok)
		assert.True(t, head.SameStream(parsed))
		assert.GreaterOrEqual(t, head.MinSize(), HeaderSize)
		assert.Equal(t, confirmed, follows(window[at:], head, head.Size()))

		again, next, found := head.FindNext(window[at:], nil)
		assert.True(t, found)
		assert.Zero(t, again)
		assert.Equal(t, head, next)

		half, final := head.StreamBitrate(window[at : at+(len(window)-at)/2])

		head.Bitrate, _ = head.StreamBitrate(window[at:])
		if final {
			assert.Equal(t, half, head.Bitrate)
		}

		assert.GreaterOrEqual(t, head.MinSize(), HeaderSize)
		assert.Less(t, head.Size(), len(window)-at)

		head.Padding = true
		assert.LessOrEqual(t, head.Size(), MaxSize)
	})
}
