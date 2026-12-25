// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: Apache-2.0

package mp3_test

import (
	"bytes"
	"io"
	"math/rand/v2"
	"os"
	"slices"
	"testing"
	"testing/iotest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/mp3-decoder"
	"github.com/nicholas-fedor/mp3-decoder/container"
	"github.com/nicholas-fedor/mp3-decoder/frame"
	"github.com/nicholas-fedor/mp3-decoder/internal/mp3test"
)

// TestTags checks that tags before, between and after the frames change no sample.
func TestTags(t *testing.T) {
	t.Parallel()

	data, starts := audioFrames(t, "mpeg1-joint.mp3")
	want := decodeBytes(t, data)
	tags := slices.Concat(
		mp3test.ID3v2{Body: 300, Footer: true}.Bytes(), mp3test.ID3v1(), mp3test.APE{Items: 40, Header: true}.Bytes(),
	)

	// tests holds the fixture with tags in each place.
	tests := []struct {
		name   string
		stream []byte
	}{
		{"before", slices.Concat(mp3test.ID3v2{Body: 100}.Bytes(), mp3test.ID3v2{Body: 50}.Bytes(), tags, data)},
		{"between frames", insert(insert(data, starts[9], tags), starts[5], tags)},
		{"after", slices.Concat(data, mp3test.APE{Items: 40}.Bytes(), mp3test.Lyrics3(20), mp3test.ID3v1())},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, want, decodeBytes(t, tt.stream))
		})
	}
}

// TestJunk checks that junk before the first frame changes no sample, and that junk between two
// frames loses none.
//
// The fixture's tenth frame reaches back to main data in the frames before it, so after junk
// before it, it gives silence and the samples after it change. From the fourth frame after it on,
// they match again.
func TestJunk(t *testing.T) {
	t.Parallel()

	data, starts := audioFrames(t, "mpeg1-joint.mp3")
	want := decodeBytes(t, data)

	junk := make([]byte, 777)
	for at := range junk {
		junk[at] = byte(rand.New(rand.NewPCG(1, uint64(at))).Uint32())
	}

	assert.Equal(t, want, decodeBytes(t, slices.Concat(junk, data)), "junk before the first frame")

	got := decodeBytes(t, insert(data, starts[9], junk))
	before, after := 9*frame.MaxSamples, 13*frame.MaxSamples

	require.Len(t, got, len(want))
	assert.Equal(t, want[:before], got[:before], "before the junk")
	assert.NotEqual(t, want[before:after], got[before:after], "the frames after the junk decode as without it")
	assert.Equal(t, want[after:], got[after:], "from the fourth frame after the tenth")
}

// TestDamagedHeader checks that a frame whose header is damaged is lost alone, and that decoding
// carries on with the frames after it.
//
// The frames after the lost one reach back to its main data, so their samples change. From the
// fourth frame after it on, they match again.
func TestDamagedHeader(t *testing.T) {
	t.Parallel()

	data, starts := audioFrames(t, "mpeg1-joint.mp3")
	want := decodeBytes(t, data)

	damaged := slices.Clone(data)
	clear(damaged[starts[9] : starts[9]+frame.HeaderSize])

	got := decodeBytes(t, damaged)
	before, after := 9*frame.MaxSamples, 13*frame.MaxSamples

	require.Len(t, got, len(want)-frame.MaxSamples)
	assert.Equal(t, want[:before], got[:before], "before the damage")
	assert.Equal(t, want[after:], got[after-frame.MaxSamples:], "from the fourth frame after the tenth")
}

// TestDamagedFreeFormatStart checks that one damaged header among the first frames of a free-format
// stream does not change the size of the frames after it.
//
// The frame before the damaged header is lost too when no other header confirms it. From the fourth
// frame after the lost one on, the samples match again.
func TestDamagedFreeFormatStart(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"free.mp3", "layer2-free.mp2", "layer2-free-128.mp2"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			data, starts := audioFrames(t, name)
			want := decodeBytes(t, data)

			for lost, start := range starts[:8] {
				damaged := slices.Clone(data)
				clear(damaged[start : start+frame.HeaderSize])

				got := decodeBytes(t, damaged)
				after := want[(lost+4)*frame.MaxSamples:]

				require.GreaterOrEqual(t, len(got), len(want)-2*frame.MaxSamples, "frame %d", lost)
				require.True(t, slices.Equal(after, got[len(got)-len(after):]), "samples after frame %d", lost)
			}
		})
	}
}

// TestOversizedTag checks that a tag header that claims more bytes than the file holds costs no frame,
// before the first frame or between two.
//
// Between two frames, the stream decodes as it does with junk of the header's size there.
func TestOversizedTag(t *testing.T) {
	t.Parallel()

	data, starts := audioFrames(t, "mpeg1-joint.mp3")
	want := decodeBytes(t, data)

	// tests holds the first bytes of tags that would hold 64 KiB.
	tests := []struct {
		name string
		head []byte
	}{
		{"ID3v2", mp3test.ID3v2{Body: 1 << 16}.Bytes()[:container.ID3v2HeaderSize]},
		{"APE", mp3test.APE{Items: 1 << 16, Header: true}.Bytes()[:container.TagHeadSize]},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			first := openFile(t, slices.Concat(tt.head, data))
			assert.Equal(t, want, readAll(t, first, 1000), "before the first frame")

			junk := insert(data, starts[9], make([]byte, len(tt.head)))
			between := openFile(t, insert(data, starts[9], tt.head))

			assert.Equal(t, decodeBytes(t, junk), readAll(t, between, 1000), "between two frames")
			assert.Equal(t, int64(1), between.Stats().Resyncs)

			length, known := between.Len()
			assert.True(t, known)
			assert.Equal(t, int64(len(want)), length)
		})
	}
}

// TestReadRetried checks that a Read after a read error carries on with the samples and the counts
// of a decode that nothing stops.
//
// The source fails once, at each byte from the start of the bytes before the fixture's sixth frame
// to the end of that frame's header. The frame reaches back to main data in the frames before it, so
// its samples show whether the decoder still knows what it moved past.
func TestReadRetried(t *testing.T) {
	t.Parallel()

	data, starts := audioFrames(t, "mpeg1-joint.mp3")
	junk := bytes.Repeat([]byte{0x55}, 40)
	header := data[starts[3] : starts[3]+frame.HeaderSize]

	// tests holds what lies before the sixth frame. The false header belongs to the stream, and no
	// header follows where its frame would end.
	tests := []struct {
		name   string
		before []byte
	}{
		{"junk with a false header", slices.Concat(junk, header, junk)},
		{"a tag", mp3test.ID3v2{Body: 100}.Bytes()},
		{"junk and a tag", slices.Concat(junk, mp3test.ID3v2{Body: 100}.Bytes())},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			stream := insert(data[:starts[7]], starts[5], tt.before)

			whole, err := mp3.OpenStream(t.Context(), bytes.NewReader(stream))
			require.NoError(t, err)

			want := readAll(t, whole, 1000)

			for at := starts[5]; at <= starts[5]+len(tt.before)+frame.HeaderSize; at++ {
				// The first read gives the bytes up to the failure, and the second one fails.
				source := io.MultiReader(bytes.NewReader(stream[:at]), bytes.NewReader(stream[at:]))

				decoder, err := mp3.OpenStream(t.Context(), iotest.TimeoutReader(source))
				require.NoError(t, err)

				got := make([][2]float64, len(want))

				read, err := decoder.Read(got)
				require.ErrorIs(t, err, iotest.ErrTimeout)

				got = append(got[:read], readAll(t, decoder, 1000)...)

				require.True(t, slices.Equal(want, got), "the samples differ after a failure at byte %d", at)
				require.Equal(t, whole.Stats(), decoder.Stats(), "the counts after a failure at byte %d", at)
			}
		})
	}
}

// TestLargestFrames checks that a padded frame the stream ends inside still gives its samples when
// the frames before it are the largest unpadded ones of a free-format stream.
func TestLargestFrames(t *testing.T) {
	t.Parallel()

	// tests holds each layer, the size of its largest unpadded frame, and the samples per channel of a frame.
	tests := []struct {
		name    string
		layer   uint32
		size    int
		samples int
	}{
		{"Layer I", mp3test.Layer1, 3456, 384},
		{"Layer II", mp3test.Layer2, 3459, frame.MaxSamples},
		{"Layer III", mp3test.Layer3, 3459, frame.MaxSamples},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			head := mp3test.Header{Version: mp3test.MPEG1, Layer: tt.layer}
			whole := head.Frame(tt.size)

			head.Padding = true
			cut := head.Frame(100)

			assert.Len(t, decodeBytes(t, slices.Concat(whole, whole, whole, cut)), 4*tt.samples)
		})
	}
}

// TestAnotherStream checks that the stream ends where the frames of another stream start, here
// those of an MPEG-2 stream after an MPEG-1 one.
func TestAnotherStream(t *testing.T) {
	t.Parallel()

	first, _ := audioFrames(t, "mpeg1-joint.mp3")
	second, _ := audioFrames(t, "mpeg2.mp3")

	assert.Equal(t, decodeBytes(t, first), decodeBytes(t, slices.Concat(first, second)))
}

// audioFrames reads a fixture without its tag frame and finds where each of its frames starts.
//
// Without the tag frame, decoding leaves out none of the samples the encoder added. The frames of a
// free-format fixture take the bitrate measured at its first frame.
func audioFrames(tb testing.TB, name string) ([]byte, []int) {
	tb.Helper()

	data, err := os.ReadFile("testdata/" + name)
	require.NoError(tb, err)

	at, first, ok := frame.Find(data, nil)
	require.True(tb, ok)

	if _, tagged := container.ParseInfo(first, data[at:]); tagged {
		at += first.Size()
	}

	data = data[at:]

	var starts []int

	for at = 0; at < len(data); {
		head, ok := frame.Parse(data[at:])
		require.True(tb, ok)

		if head.Free {
			head.Bitrate = first.Bitrate
		}

		starts = append(starts, at)
		at += head.Size()
	}

	return data, starts
}

// insert returns a copy of data with extra bytes at an offset.
func insert(data []byte, at int, extra []byte) []byte {
	return slices.Concat(data[:at], extra, data[at:])
}

// decodeBytes decodes a stream held in memory with reads of 1000 samples.
func decodeBytes(tb testing.TB, data []byte) [][2]float64 {
	tb.Helper()

	decoder, err := mp3.OpenStream(tb.Context(), bytes.NewReader(data))
	require.NoError(tb, err)

	return readAll(tb, decoder, 1000)
}
