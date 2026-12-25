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
	"github.com/nicholas-fedor/mp3-decoder/internal/layer3"
	"github.com/nicholas-fedor/mp3-decoder/internal/mp3test"
)

// TestStats checks the counts of clean and damaged streams in each layer.
//
// The underflows after junk or a join are the frames whose main data begins before it, as their
// side information gives. Every frame of the fixture that LAME encoded with CRCs passes its CRC. A
// frame whose CRC is damaged decodes all the same, so the samples do not change. The CRC of a
// Layer I frame covers its allocations, so the forbidden allocation fails the CRC too, and the
// frame gives silence.
func TestStats(t *testing.T) {
	t.Parallel()

	protected, starts := audioFrames(t, "protected.mp3")
	frames := int64(len(starts))

	damaged := slices.Clone(protected)
	damaged[starts[5]+frame.HeaderSize] ^= 0xff

	layer2, layer2Starts := audioFrames(t, "layer2-joint.mp2")

	layer2Damaged := slices.Clone(layer2)
	layer2Damaged[layer2Starts[5]+frame.HeaderSize] ^= 0xff

	layer1 := layer1Stream(t, 10)
	layer1Size := len(layer1) / 10

	layer1Damaged := slices.Clone(layer1)
	layer1Damaged[5*layer1Size+frame.HeaderSize] ^= 0xff

	// An allocation of 15 in the first subband of the left channel, which no encoder writes.
	layer1Forbidden := slices.Clone(layer1)
	layer1Forbidden[3*layer1Size+frame.HeaderSize+2] |= 0xf0

	joint, jointStarts := audioFrames(t, "mpeg1-joint.mp3")
	junk := insert(joint, jointStarts[6], []byte("junk!"))

	free, freeStarts := audioFrames(t, "layer2-free.mp2")
	freeJunk := insert(free, freeStarts[len(freeStarts)-2], []byte("junk!"))

	// tests holds streams and what the decoder counts in each.
	tests := []struct {
		name string
		data []byte
		want mp3.Stats
	}{
		{"clean", protected, mp3.Stats{Frames: frames}},
		{"a damaged CRC", damaged, mp3.Stats{Frames: frames, CRCMismatches: 1}},
		{"junk", junk, mp3.Stats{
			Frames: int64(len(jointStarts)), Resyncs: 1, Underflows: reachingBefore(t, joint, jointStarts, 6),
		}},
		{"junk before the last two free-format frames", freeJunk, mp3.Stats{
			Frames: int64(len(freeStarts)), Resyncs: 1,
		}},
		{"joined midway", joint[jointStarts[3]:], mp3.Stats{
			Frames: int64(len(jointStarts) - 3), Underflows: reachingBefore(t, joint, jointStarts, 3),
		}},
		{"a clean Layer II stream with CRCs", layer2, mp3.Stats{Frames: int64(len(layer2Starts))}},
		{"a damaged Layer II CRC", layer2Damaged, mp3.Stats{Frames: int64(len(layer2Starts)), CRCMismatches: 1}},
		{"a clean Layer I stream", layer1, mp3.Stats{Frames: 10}},
		{"a damaged Layer I CRC", layer1Damaged, mp3.Stats{Frames: 10, CRCMismatches: 1}},
		{"a forbidden Layer I allocation", layer1Forbidden, mp3.Stats{Frames: 10, CRCMismatches: 1, Undecodable: 1}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			decoder, err := mp3.OpenStream(t.Context(), bytes.NewReader(tt.data))
			require.NoError(t, err)

			samples := readAll(t, decoder, 1000)
			assert.Equal(t, tt.want, decoder.Stats())

			switch tt.name {
			case "a damaged CRC":
				assert.True(t, slices.Equal(decodeBytes(t, protected), samples), "the samples change")
			case "a damaged Layer II CRC":
				assert.True(t, slices.Equal(decodeBytes(t, layer2), samples), "the samples change")
			case "a damaged Layer I CRC":
				assert.True(t, slices.Equal(decodeBytes(t, layer1), samples), "the samples change")
			case "a forbidden Layer I allocation":
				assert.Equal(t, make([][2]float64, 384), samples[3*384:4*384], "the frame is not silent")
			default:
			}
		})
	}
}

// TestStatsSeek checks that the frames a seek decodes before its sample are not counted, though
// the first of them may give silence, while the frame that holds the sample is.
//
// A seek past the last frame counts none. A tag that counts more frames than the file holds allows
// one.
func TestStatsSeek(t *testing.T) {
	t.Parallel()

	data, starts := audioFrames(t, "mpeg1-joint.mp3")
	decoder := openFile(t, data)

	require.NoError(t, decoder.Seek(t.Context(), 20*1152+5))
	assert.Equal(t, mp3.Stats{Frames: 1}, decoder.Stats())

	readAll(t, decoder, 1000)
	assert.Equal(t, mp3.Stats{Frames: int64(len(starts) - 20)}, decoder.Stats())

	// The tag follows the header and the 32 bytes of stereo side information.
	tag := mp3test.Header{Version: mp3test.MPEG1, Layer: mp3test.Layer3, Bitrate: 9}.Frame(417)
	mp3test.Place(tag, frame.HeaderSize+32, mp3test.Tag{
		Magic:  "Info",
		Flags:  mp3test.HasFrames | mp3test.HasBytes,
		Frames: uint32(len(starts) + 5),
		Size:   uint32(len(tag) + len(data)),
	}.Bytes())

	decoder = openFile(t, slices.Concat(tag, data))
	length, _ := decoder.Len()

	require.NoError(t, decoder.Seek(t.Context(), length-1))
	assert.Zero(t, decoder.Stats())
}

// TestStatsTinyFrames checks that a whole free-format frame too small for its side information or
// its CRC keeps its place in the stream, and that the frame after it still reaches the main data
// before it.
func TestStatsTinyFrames(t *testing.T) {
	t.Parallel()

	mono := mp3test.Header{Version: mp3test.MPEG2, Layer: mp3test.Layer3, Mode: mp3test.Mono}

	stereo, protected := mono, mono
	stereo.Mode, protected.Protected = mp3test.Stereo, true

	// Each mono frame of 14 bytes holds 1 byte of main data. The frame after the tiny one reaches back
	// to the 3 bytes of the frames before it.
	before := bytes.Repeat(mono.Frame(14), 3)
	after := mp3test.Place(mono.Frame(14), frame.HeaderSize, mono.SideInfo(&mp3test.SideInfo{MainDataBegin: 3}))

	// headers builds a stream of frames that hold only a header. One frame claims a CRC, with count
	// frames before it and 3 after it.
	headers := func(layer uint32, count int) []byte {
		head := mp3test.Header{Version: mp3test.MPEG1, Layer: layer}
		plain := head.Bytes()

		head.Protected = true

		return slices.Concat(bytes.Repeat(plain, count), head.Bytes(), bytes.Repeat(plain, 3))
	}

	// tests holds streams with one frame that is too small. An underflow would mean that the frame
	// after it had lost the main data before it.
	tests := []struct {
		name string
		data []byte
		want mp3.Stats
	}{
		{"a second channel", slices.Concat(before, stereo.Frame(14), after), mp3.Stats{Frames: 5, Undecodable: 1}},
		{"a CRC", slices.Concat(before, protected.Frame(14), after), mp3.Stats{Frames: 5, CRCMismatches: 1, Undecodable: 1}},
		{"a Layer I CRC", headers(mp3test.Layer1, 3), mp3.Stats{Frames: 7, CRCMismatches: 1}},
		{"a Layer II CRC", headers(mp3test.Layer2, 3), mp3.Stats{Frames: 7, CRCMismatches: 1}},
		{"the first frame", slices.Concat(stereo.Frame(14), before, after), mp3.Stats{Frames: 5, Undecodable: 1}},
		{"a CRC in the first frame", headers(mp3test.Layer1, 0), mp3.Stats{Frames: 4, CRCMismatches: 1}},
		{
			"the first frame after junk", slices.Concat(before, []byte("junk!"), stereo.Frame(14), before),
			mp3.Stats{Frames: 7, Resyncs: 1, Undecodable: 1},
		},
		{"the last frame", slices.Concat(before, stereo.Frame(14)), mp3.Stats{Frames: 4, Undecodable: 1}},
		{"the last frame cut short", slices.Concat(before, stereo.Frame(13)), mp3.Stats{Frames: 3}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			decoder := openFile(t, tt.data)
			length, _ := decoder.Len()

			assert.Len(t, readAll(t, decoder, 1000), int(length))
			assert.Equal(t, tt.want, decoder.Stats())
		})
	}
}

// reachingBefore counts the frames from one on whose main data begins before the main data of
// that one, which the decoder lacks after junk or a join there.
//
// The bit reservoir holds up to 511 bytes of the main data from that frame on.
func reachingBefore(tb testing.TB, data []byte, starts []int, from int) int64 {
	tb.Helper()

	var (
		side  layer3.SideInfo
		count int64
	)

	held := 0

	for _, at := range starts[from:] {
		head, ok := frame.Parse(data[at:])
		require.True(tb, ok)
		require.NoError(tb, side.Parse(head, data[at:]))

		if side.MainDataBegin > held {
			count++
		}

		held = min(held+head.Size()-head.DataAt(), 511)
	}

	return count
}
