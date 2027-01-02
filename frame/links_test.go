// Copyright (c) Nicholas Fedor 2027 <nick@nickfedor.com>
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

// freeHeads returns a header of each free-format stream.
func freeHeads() []mp3test.Header {
	heads := make([]mp3test.Header, 0, freeStreams)

	for _, version := range []uint32{mp3test.MPEG1, mp3test.MPEG2, mp3test.MPEG25} {
		for _, layer := range []uint32{mp3test.Layer1, mp3test.Layer2, mp3test.Layer3} {
			for rate := range uint32(rateReserved) {
				heads = append(heads, mp3test.Header{Version: version, Layer: layer, Rate: rate})
			}
		}
	}

	return heads
}

// falseHeaders returns junk of free-format headers that confirm no frame, one every step bytes.
//
// No three headers of one stream lie at even spacing. A place where every one of heads would break
// that stays empty. The first head tried changes from place to place, so the junk mixes the streams.
// The junk ends in enough zeros to keep its headers from reaching a frame after it.
func falseHeaders(size, step int, heads []mp3test.Header) []byte {
	junk := make([]byte, size+MaxSize)
	streams := slices.Repeat([]int{-1}, size)

	for at := 0; at < size; at += step {
		for turn := range heads {
			stream := (at/step + turn) % len(heads)
			if evenlySpaced(streams, at, step, stream) {
				continue
			}

			streams[at] = stream

			copy(junk[at:], heads[stream].Bytes())

			break
		}
	}

	return junk
}

// evenlySpaced reports whether a header of a stream at an offset would be the third of that stream at
// one spacing.
//
// The stream at each earlier offset is given, or -1 where no header starts.
func evenlySpaced(streams []int, at, step, stream int) bool {
	for spacing := step; spacing <= min(MaxSize, at/2); spacing += step {
		if streams[at-spacing] == stream && streams[at-2*spacing] == stream {
			return true
		}
	}

	return false
}

// TestHeaderLinks checks that the links from a header lead to every later header of its stream up to
// the end of the largest frame, and to no other.
//
// Each window is several times as long as the links reach, so later headers take the places of
// earlier ones.
func TestHeaderLinks(t *testing.T) {
	t.Parallel()

	other := mp3test.Header{Version: mp3test.MPEG1, Layer: mp3test.Layer3, Rate: 1}

	// tests holds the bytes from one header of a stream to the next. A header of another stream lies
	// halfway between them.
	tests := []struct {
		name    string
		spacing int
	}{
		{"headers side by side", 2 * HeaderSize},
		{"a few headers in reach", 1000},
		{"one header in reach", MaxSize},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var links headerLinks

			pair := slices.Concat(freeHead.Frame(tt.spacing/2), other.Frame(tt.spacing/2))
			links.window = slices.Repeat(pair, 4*MaxSize/tt.spacing)

			for from := 0; from < len(links.window); from += tt.spacing {
				head, ok := Parse(links.window[from:])
				require.True(t, ok)

				links.start(from, head)

				got, want := []int{}, []int{}
				limit := min(from+MaxSize+HeaderSize, len(links.window))

				for at, ok := links.after(from, limit); ok; at, ok = links.after(at, limit) {
					got = append(got, at)
				}

				for at := from + tt.spacing; at+HeaderSize <= limit; at += tt.spacing {
					want = append(want, at)
				}

				require.Equal(t, want, got, "from %d", from)
			}
		})
	}
}

// TestHeaderLinksReach checks headers about as far apart as the links reach. A later header is found
// up to the end of the largest frame, and no header is linked to itself.
func TestHeaderLinksReach(t *testing.T) {
	t.Parallel()

	// tests holds the least and the most bytes between two headers, and whether the later one is found.
	tests := []struct {
		name  string
		least int
		most  int
		found bool
	}{
		{"within the largest frame", MaxSize - 2*headerGap, MaxSize, true},
		{"past the largest frame", MaxSize + 1, linkReach - 1, false},
		{"past the reach", linkReach, linkReach + 2*headerGap, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			for from := range headerGap {
				for distance := tt.least; distance <= tt.most; distance++ {
					var links headerLinks

					links.window = make([]byte, from+2*distance+HeaderSize)
					copy(links.window[from:], freeHead.Bytes())
					copy(links.window[from+distance:], freeHead.Bytes())

					head, ok := Parse(links.window[from:])
					require.True(t, ok)

					links.start(from, head)

					at, ok := links.after(from, from+MaxSize+HeaderSize)
					assert.Equal(t, tt.found, ok, "from %d at distance %d", from, distance)

					if ok {
						assert.Equal(t, from+distance, at)
					}

					links.start(from+distance, head)

					_, ok = links.after(from+distance, len(links.window))
					assert.False(t, ok, "from %d at distance %d", from, distance)
				}
			}
		})
	}
}

// TestHeaderLinksStreams checks that the links have room for the stream of every free-format header.
func TestHeaderLinksStreams(t *testing.T) {
	t.Parallel()

	var links headerLinks

	for low := range uint32(1) << syncShift {
		// Only the bitrate index 0 means free format.
		if low>>bitrateShift&fourBits != 0 {
			continue
		}

		head, ok := Parse(binary.BigEndian.AppendUint32(nil, syncWord<<syncShift|low))
		if ok {
			links.add(int(low)*HeaderSize, head)
		}
	}

	assert.Equal(t, freeStreams, links.streams)
}

// TestFindFalseHeaders checks that junk full of free-format headers hides the frame after it no more
// than other junk, and that a search takes none of those headers for a frame.
func TestFindFalseHeaders(t *testing.T) {
	t.Parallel()

	// tests holds the bytes from one header to the next and the headers in the junk. Headers 3 bytes
	// apart share a byte, and no two can lie closer.
	tests := []struct {
		name  string
		step  int
		heads []mp3test.Header
	}{
		{"every stream, headers that overlap", 3, freeHeads()},
		{"every stream, headers side by side", 4, freeHeads()},
		{"one stream", 4, []mp3test.Header{freeHead}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			junk := falseHeaders(2*linkReach, tt.step, tt.heads)
			window := slices.Concat(junk, slices.Repeat(mpeg1Head.Frame(417), 2))

			at, head, confirmed := Find(window, nil)
			assert.True(t, confirmed)
			assert.Equal(t, len(junk), at)
			assert.False(t, head.Free)
		})
	}
}
