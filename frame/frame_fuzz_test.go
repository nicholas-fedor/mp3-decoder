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

// FuzzFind checks that Find finds what a search that tries every offset and every spacing finds.
//
// A header of its stream follows a confirmed frame at the size the returned header gives. No frame of
// its bitrate is smaller than a header or larger than [MaxSize]. A search that knows the returned
// header finds the same frame, and the stream keeps that header's bitrate there. The frame size that
// the whole window gives the start of a free-format stream fits the window. A final bitrate stays the
// same when the window grows, at the start of a stream and after frames of only a header.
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

		wantAt, wantHead, wantFound := findEverywhere(window)
		require.Equal(t, wantAt, at)
		require.Equal(t, wantHead, head)
		require.Equal(t, wantFound, found)

		if !found {
			return
		}

		assert.GreaterOrEqual(t, head.MinSize(), HeaderSize)
		assert.Equal(t, confirmed, follows(window[at:], head, head.Size()))

		again, next, found := head.FindNext(window[at:], nil)
		assert.True(t, found)
		assert.Zero(t, again)
		assert.Equal(t, head, next)

		own, final := head.StreamBitrate(window[at:])
		assert.True(t, final)
		assert.Equal(t, head.Bitrate, own)

		var start Header

		before := head
		before.Bitrate = head.freeBitrate(HeaderSize)

		for _, known := range []Header{start, before} {
			whole, _ := known.StreamBitrate(window[at:])

			half, final := known.StreamBitrate(window[at : at+(len(window)-at)/2])
			if final {
				assert.Equal(t, whole, half)
			}
		}

		head.Bitrate, _ = start.StreamBitrate(window[at:])

		assert.GreaterOrEqual(t, head.MinSize(), HeaderSize)
		assert.Less(t, head.Size(), len(window)-at)

		head.Padding = true
		assert.LessOrEqual(t, head.Size(), MaxSize)
	})
}

// findEverywhere finds the first confirmed frame in window as [Find] does, but parses a header at
// every offset.
func findEverywhere(window []byte) (int, Header, bool) {
	at := 0

	for ; at+HeaderSize <= len(window); at++ {
		head, ok := Parse(window[at:])
		if !ok {
			continue
		}

		judged := follows(window[at:], head, head.Size())
		if head.Free {
			head, judged = measureEverywhere(window[at:], head)
		}

		if judged != rejected {
			return at, head, judged == confirmed
		}
	}

	return at, Header{}, false
}

// measureEverywhere measures a free-format frame by the two headers after it, but tries every spacing
// a frame can have.
func measureEverywhere(frame []byte, head Header) (Header, verdict) {
	for spacing := HeaderSize; spacing+head.slot() <= MaxSize; spacing += head.slot() {
		size := spacing + head.padding()

		judged := follows(frame, head, size)
		if judged == confirmed {
			next, _ := Parse(frame[size:])
			judged = follows(frame, head, size+spacing+next.padding())
		}

		if judged == confirmed {
			head.Bitrate = head.freeBitrate(spacing)
		}

		if judged != rejected {
			return head, judged
		}
	}

	return head, rejected
}
