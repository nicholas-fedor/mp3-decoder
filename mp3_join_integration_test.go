// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: Apache-2.0

package mp3_test

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/mp3-decoder/frame"
	"github.com/nicholas-fedor/mp3-decoder/internal/layer3"
	"github.com/nicholas-fedor/mp3-decoder/internal/mp3test"
)

// decodedStream is a stream without a tag frame, with where its frames lie and what it decodes to.
type decodedStream struct {
	// name names the stream.
	name string
	// data is the stream.
	data []byte
	// starts holds where each frame starts.
	starts []int
	// want holds the samples of the whole stream.
	want [][2]float64
	// head is the header of the first frame.
	head frame.Header
	// end is the byte a cut must come before, for enough frames to follow it.
	end int
	// settled is the most samples a decode from a cut takes to match the whole decode.
	settled int
}

// TestJoin opens every fixture and a Layer I stream partway through and checks that the samples
// soon match the end of the whole decode exactly, as on joining a radio stream.
//
// The cuts are spread over each stream. A Layer III stream gets up to 700. The others get up to 100,
// since none of their frames needs the data of another.
func TestJoin(t *testing.T) {
	t.Parallel()

	for _, stream := range decodedStreams(t) {
		t.Run(stream.name, func(t *testing.T) {
			t.Parallel()

			cuts := 100
			if stream.head.Layer == frame.Layer3 {
				cuts = 700
			}

			for cut := 1; cut < stream.end; cut += stream.end/cuts + 1 {
				checkJoin(t, &stream, cut)
			}
		})
	}
}

// decodedStreams returns every fixture and a Layer I stream.
func decodedStreams(tb testing.TB) []decodedStream {
	tb.Helper()

	const layer1Frames = 30

	layer1 := decodedStream{name: "Layer I", data: layer1Stream(tb, layer1Frames)}
	for at := range layer1Frames {
		layer1.starts = append(layer1.starts, at*len(layer1.data)/layer1Frames)
	}

	names := fixtureNames(tb, "*.mp[23]")
	streams := make([]decodedStream, 0, 1+len(names))
	streams = append(streams, layer1)

	for _, name := range names {
		data, starts := audioFrames(tb, name)
		streams = append(streams, decodedStream{name: name, data: data, starts: starts})
	}

	for at := range streams {
		stream := &streams[at]

		head, ok := frame.Parse(stream.data)
		require.True(tb, ok)

		// A first frame needs the header after it to confirm it, and a free-format one needs two.
		last := len(stream.starts) - 2
		if head.Free {
			last--
		}

		stream.head = head
		stream.want = decodeBytes(tb, stream.data)
		stream.end = stream.starts[last]
		stream.settled = settling(stream.data, stream.starts, head)
	}

	return streams
}

// settling returns the most samples a decode from a cut takes to match the whole decode.
//
// In Layers I and II only the synthesis filterbank carries samples over. It carries each set of 32
// into the output of the next 15 sets.
//
// In Layer III a frame reaches back at most 511 bytes in MPEG-1 and 255 at the lower sampling
// frequencies. That over the smallest main data of a frame is the most frames that can be silent. The
// two filterbanks then take up to two more frames to hold only what came after the silence.
func settling(data []byte, starts []int, head frame.Header) int {
	if head.Layer != frame.Layer3 {
		return 15 * mp3test.Subbands
	}

	reach, smallest := 511, len(data)
	if head.Version != frame.MPEG1 {
		reach = 255
	}

	for at, start := range starts[:len(starts)-1] {
		this, _ := frame.Parse(data[start:])
		smallest = min(smallest, starts[at+1]-start-this.DataAt())
	}

	return ((reach+smallest-1)/smallest + 2) * head.Samples()
}

// checkJoin decodes a stream from a cut and checks it against the whole decode.
//
// Decoding starts at the first frame at or after the cut and gives every frame's samples from there.
// The Layer III frames whose main data began before the cut give silence.
func checkJoin(tb testing.TB, stream *decodedStream, cut int) {
	tb.Helper()

	samples := stream.head.Samples()
	got := decodeBytes(tb, stream.data[cut:])
	first, _ := slices.BinarySearch(stream.starts, cut)

	require.Len(tb, got, (len(stream.starts)-first)*samples, "the samples after a cut at byte %d", cut)

	settled := min(stream.settled, len(got))
	assert.True(tb, slices.Equal(stream.want[len(stream.want)-len(got)+settled:], got[settled:]),
		"the samples differ from the whole decode %d samples after a cut at byte %d", settled, cut)

	if stream.head.Layer != frame.Layer3 {
		return
	}

	silence := make([][2]float64, samples)

	for at := range silentFrames(tb, stream.data, stream.starts[first:]) {
		assert.True(tb, slices.Equal(silence, got[at*samples:(at+1)*samples]),
			"frame %d after a cut at byte %d sounds, though its main data began before the cut", at, cut)
	}
}

// silentFrames returns how many Layer III frames from the first decoded one begin their main data
// before it.
//
// Each of them reaches back further than the main data of the frames decoded before it.
func silentFrames(tb testing.TB, data []byte, starts []int) int {
	tb.Helper()

	var side layer3.SideInfo

	held := 0

	for at, start := range starts {
		head, ok := frame.Parse(data[start:])
		require.True(tb, ok)
		require.NoError(tb, side.Parse(head, data[start:]))

		if side.MainDataBegin <= held {
			return at
		}

		if at+1 < len(starts) {
			held += starts[at+1] - start - head.DataAt()
		}
	}

	return len(starts)
}
