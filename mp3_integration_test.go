// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: Apache-2.0

package mp3_test

import (
	"bytes"
	"encoding/binary"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/mp3-decoder"
	"github.com/nicholas-fedor/mp3-decoder/container"
	"github.com/nicholas-fedor/mp3-decoder/frame"
	"github.com/nicholas-fedor/mp3-decoder/internal/conformance"
	"github.com/nicholas-fedor/mp3-decoder/internal/mp3test"
)

// TestReferences decodes each fixture with references without its tag frame and checks it against
// the references mpg123 and ffmpeg decoded, channel by channel.
//
// Neither tool leaves samples out of the references, and without the tag frame the decoder leaves
// out none either. Every sample must be there, and the difference must stay within full accuracy.
// It must also stay within about twice the largest RMS difference measured from each tool, so a loss
// of precision shows long before it breaks the bound. The references are not clipped, and the tone
// peaks above full scale, so the samples are compared unclipped. ffmpeg refuses the free-format fixture and
// skips the first frame of the joint stereo Layer II fixture, so only mpg123's references check
// them. The noise has only mpg123's too, since one reference is enough to check two channels that
// differ.
func TestReferences(t *testing.T) {
	t.Parallel()

	// ceilings holds the largest RMS difference allowed from each tool.
	ceilings := map[string]float64{"mpg123": 1.5e-7, "ffmpeg": 2.2e-7}
	both := []string{"mpg123", "ffmpeg"}

	// fixtures holds the tools whose references check each file.
	fixtures := map[string][]string{
		"free.mp3":         {"mpg123"},
		"layer2-joint.mp2": {"mpg123"},
		"layer2-mono.mp2":  both,
		"layer2-mpeg2.mp2": both,
		"mpeg1-joint.mp3":  both,
		"mpeg1-mono.mp3":   both,
		"mpeg1-noise.mp3":  {"mpg123"},
		"mpeg2.mp3":        both,
		"mpeg25.mp3":       both,
		"protected.mp3":    both,
	}

	for file, tools := range fixtures {
		name := strings.TrimSuffix(file, filepath.Ext(file))
		audio, _ := audioFrames(t, file)
		got := decodeBytes(t, audio)

		for _, tool := range tools {
			ceiling := ceilings[tool]

			t.Run(name+" "+tool, func(t *testing.T) {
				t.Parallel()

				want := readReference(t, name+"."+tool+".f32", len(got))
				require.Len(t, want, len(got), "samples")

				for ch, difference := range unclipped(got, want) {
					assert.True(t, difference.Full(), "channel %d: %+v", ch, difference)
					assert.Less(t, difference.RMS, ceiling, "channel %d RMS", ch)
				}
			})
		}
	}
}

// TestFreeFormatLayer2 checks that free-format Layer II streams take the allocation table of their
// sampling frequency at a high and at a low bitrate, as their encoder does.
//
// The fixtures hold the same tone as one at a fixed 384 kbit/s, so they decode alike but for coding
// noise, which grows as the bitrate falls. Any other table decodes them to noise.
func TestFreeFormatLayer2(t *testing.T) {
	t.Parallel()

	fixed := decodeFile(t, "layer2-384.mp2")

	// Each ceiling is the largest RMS difference allowed from the fixed bitrate.
	for name, ceiling := range map[string]float64{"layer2-free.mp2": 2e-3, "layer2-free-128.mp2": 2e-2} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			free := decodeFile(t, name)
			require.Len(t, free, len(fixed))

			for ch, difference := range unclipped(free, fixed) {
				assert.Less(t, difference.RMS, ceiling, "channel %d RMS", ch)
			}
		})
	}
}

// TestGapless checks that each fixture with a LAME tag decodes to exactly the 0.5 s of samples
// its encoder took in, and the fixture without one to every sample.
//
// The samples are those of every frame from the encoder delay and the 529 samples of decoder delay
// on, up to the padding less those 529 samples before the end of the frames the tag counts. That
// is what mpg123 leaves out, and its gapless output of each fixture is exactly those samples.
func TestGapless(t *testing.T) {
	t.Parallel()

	// samples holds the samples per channel each fixture decodes to.
	samples := map[string]int{
		"mpeg1-joint.mp3": 22050, "mpeg1-mono.mp3": 22050, "mpeg1-noise.mp3": 22050, "protected.mp3": 22050,
		"free.mp3": 22050, "mpeg2.mp3": 11025, "mpeg25.mp3": 5184,
	}

	for name, want := range samples {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got := decodeFile(t, name)
			audio, _ := audioFrames(t, name)
			whole := decodeBytes(t, audio)

			data, err := os.ReadFile("testdata/" + name)
			require.NoError(t, err)

			at, head, ok := frame.Find(data, nil)
			require.True(t, ok)

			from, to := 0, len(whole)
			if info, tagged := container.ParseInfo(head, data[at:]); tagged {
				from = info.Delay + 529
				to = int(info.Frames)*head.Samples() - info.Padding + 529
			}

			require.Len(t, got, want)
			assert.True(t, slices.Equal(whole[from:to], got), "the samples kept")
		})
	}
}

// TestLen checks that each Layer III fixture opened as a file knows its length, and that the length
// is the number of samples it decodes to.
//
// Each fixture is opened alone, wrapped in tags at both ends, and joined to a copy of itself, whose
// tag frame's byte count then no longer matches, so a walk counts the frames.
func TestLen(t *testing.T) {
	t.Parallel()

	for _, name := range fixtureNames(t, "*.mp3") {
		data, err := os.ReadFile("testdata/" + name)
		require.NoError(t, err)

		// streams holds the fixture in each form it is opened in.
		streams := map[string][]byte{
			"alone": data,
			"wrapped in tags": slices.Concat(
				mp3test.ID3v2{Body: 300}.Bytes(), data, mp3test.APE{Items: 40, Header: true}.Bytes(), mp3test.Lyrics3(20),
				mp3test.ID3v1(),
			),
			"joined to a copy": slices.Concat(data, data),
		}

		for kind, stream := range streams {
			t.Run(name+" "+kind, func(t *testing.T) {
				t.Parallel()

				decoder, err := mp3.Open(t.Context(), bytes.NewReader(stream))
				require.NoError(t, err)

				length, known := decoder.Len()
				require.True(t, known)

				got := readAll(t, decoder, 1000)
				assert.Equal(t, int64(len(got)), length)

				if kind != "joined to a copy" {
					assert.True(t, slices.Equal(decodeBytes(t, data), got), "the samples differ from the stream's")
				}
			})
		}
	}
}

// TestLenForged checks that a file whose tag counts more frames than the file has room for still
// knows the number of samples it decodes to.
func TestLenForged(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"mpeg1-joint.mp3", "free.mp3", "mpeg2.mp3"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			data, err := os.ReadFile("testdata/" + name)
			require.NoError(t, err)

			// The frame count follows the tag's magic and flags.
			at := max(bytes.Index(data, []byte("Info")), bytes.Index(data, []byte("Xing")))
			require.Positive(t, at)
			binary.BigEndian.PutUint32(data[at+8:], math.MaxUint32)

			decoder := openFile(t, data)
			length, known := decoder.Len()
			assert.True(t, known)
			assert.Equal(t, int64(len(readAll(t, decoder, 1000))), length)
		})
	}
}

// TestReaders checks that the samples do not depend on how the source hands out its bytes or how
// many samples each Read asks for.
func TestReaders(t *testing.T) {
	t.Parallel()

	data, err := os.ReadFile("testdata/mpeg1-joint.mp3")
	require.NoError(t, err)

	want := decodeFile(t, "mpeg1-joint.mp3")

	// sources holds readers of the same bytes.
	sources := map[string]func() io.Reader{
		"one byte at a time": func() io.Reader { return iotest.OneByteReader(bytes.NewReader(data)) },
		"half reads":         func() io.Reader { return iotest.HalfReader(bytes.NewReader(data)) },
		"data with io.EOF":   func() io.Reader { return iotest.DataErrReader(bytes.NewReader(data)) },
	}

	for name, open := range sources {
		for _, size := range []int{1, 7, 1152, 5000} {
			decoder, err := mp3.OpenStream(t.Context(), open())
			require.NoError(t, err, name)

			got := readAll(t, decoder, size)
			assert.Equal(t, want, got, "%s, %d samples a read", name, size)
		}
	}
}

// TestReadEnd checks that a Read for no samples returns none, and that every Read after the last
// sample returns io.EOF itself.
func TestReadEnd(t *testing.T) {
	t.Parallel()

	file, err := os.Open("testdata/mpeg1-mono.mp3")
	require.NoError(t, err)

	defer file.Close()

	decoder, err := mp3.OpenStream(t.Context(), file)
	require.NoError(t, err)

	read, err := decoder.Read(nil)
	assert.Zero(t, read)
	require.NoError(t, err)

	readAll(t, decoder, 4096)

	for range 2 {
		read, err = decoder.Read(make([][2]float64, 10))
		assert.Zero(t, read)
		assert.Equal(t, io.EOF, err)
	}
}

// fixtureNames returns the name of every file in testdata that matches a pattern, in order.
func fixtureNames(tb testing.TB, pattern string) []string {
	tb.Helper()

	names, err := filepath.Glob("testdata/" + pattern)
	require.NoError(tb, err)
	require.NotEmpty(tb, names)

	for at, name := range names {
		names[at] = filepath.Base(name)
	}

	return names
}

// decodeFile decodes a fixture with reads of 1000 samples.
func decodeFile(t *testing.T, name string) [][2]float64 {
	t.Helper()

	file, err := os.Open("testdata/" + name)
	require.NoError(t, err)

	defer file.Close()

	decoder, err := mp3.OpenStream(t.Context(), file)
	require.NoError(t, err)

	return readAll(t, decoder, 1000)
}

// readAll reads a decoder to its end, asking for a count of samples each time.
func readAll(tb testing.TB, decoder *mp3.Decoder, size int) [][2]float64 {
	tb.Helper()

	var out [][2]float64

	buffer := make([][2]float64, size)

	for {
		read, err := decoder.Read(buffer)
		out = append(out, buffer[:read]...)

		if err == io.EOF { //nolint:errorlint // Read returns io.EOF itself.
			return out
		}

		require.NoError(tb, err)
		require.Positive(tb, read)
	}
}

// unclipped measures each channel of the decoded samples against those wanted, without clipping
// either.
func unclipped(decoded, want [][2]float64) [2]conformance.Difference {
	var differences [2]conformance.Difference

	for ch := range differences {
		var squares, largest float64

		for at := range want {
			difference := decoded[at][ch] - want[at][ch]

			squares += float64(difference * difference)
			largest = max(largest, math.Abs(difference))
		}

		differences[ch] = conformance.Difference{RMS: math.Sqrt(squares / float64(len(want))), Max: largest}
	}

	return differences
}

// readReference reads a reference of interleaved 32-bit little-endian floats, with the one or two
// channels that fit a stream of a number of samples. A mono reference fills both channels.
func readReference(t *testing.T, name string, samples int) [][2]float64 {
	t.Helper()

	data, err := os.ReadFile("testdata/" + name)
	require.NoError(t, err)

	values := len(data) / 4
	channels := max(values/max(samples, 1), 1)
	require.LessOrEqual(t, channels, 2, "channels of %s", name)

	want := make([][2]float64, values/channels)

	for at := range want {
		for ch := range want[at] {
			bits := binary.LittleEndian.Uint32(data[4*(at*channels+ch%channels):])
			want[at][ch] = float64(math.Float32frombits(bits))
		}
	}

	return want
}

// TestAllocations checks that reading and seeking allocate nothing once the decoder has started, on a
// stream at a fixed bitrate and on free-format tracks with frames of two sizes.
//
// It runs alone, since allocations are counted across the whole program.
func TestAllocations(t *testing.T) {
	data, err := os.ReadFile("testdata/mpeg1-joint.mp3")
	require.NoError(t, err)

	small, _ := audioFrames(t, "layer2-free-128.mp2")
	large, _ := audioFrames(t, "layer2-free.mp2")

	// tests holds streams of at least 80 frames.
	tests := []struct {
		name   string
		stream []byte
	}{
		{"fixed bitrate", slices.Repeat(data, 4)},
		{"free-format tracks", slices.Repeat(slices.Concat(small, large), 2)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			decoder, err := mp3.Open(t.Context(), bytes.NewReader(tt.stream))
			require.NoError(t, err)

			buffer := make([][2]float64, frame.MaxSamples)

			_, err = decoder.Read(buffer)
			require.NoError(t, err)

			// The average is rounded down, so each run makes many calls and one allocation among them counts.
			reads := testing.AllocsPerRun(1, func() {
				for range 39 {
					_, err = decoder.Read(buffer)
				}
			})
			require.NoError(t, err)
			assert.Zero(t, reads, "allocations per Read")

			sample := int64(0)
			seeks := testing.AllocsPerRun(1, func() {
				for range 20 {
					sample = (sample + 30011) % 80000
					err = decoder.Seek(t.Context(), sample)
				}
			})
			require.NoError(t, err)
			assert.Zero(t, seeks, "allocations per Seek")
		})
	}
}
