// Copyright (c) Nicholas Fedor 2027 <nick@nickfedor.com>
// SPDX-License-Identifier: Apache-2.0

package mp3_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"math/rand/v2"
	"os"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/mp3-decoder"
	"github.com/nicholas-fedor/mp3-decoder/frame"
	"github.com/nicholas-fedor/mp3-decoder/internal/mp3test"
)

// interruptedFile is a file whose reads are interrupted from a position on.
type interruptedFile struct {
	*bytes.Reader

	// interrupt runs before each of those reads, which return its error. It is nil in a file that
	// nothing interrupts.
	interrupt func() error
	// at is the position.
	at int64
}

// errRead is the error a failed read of an interruptedFile returns.
var errRead = errors.New("read failed")

// Read reads up to 500 bytes, so that a seek takes many reads, or returns the interrupt's error.
func (f *interruptedFile) Read(p []byte) (int, error) {
	if f.interrupt != nil && f.Size()-int64(f.Len()) >= f.at {
		err := f.interrupt()
		if err != nil {
			return 0, err
		}
	}

	return f.Reader.Read(p[:min(len(p), 500)])
}

// TestSeek checks that the samples after a seek are those of a decode from the start, bit for bit,
// on every fixture, on a Layer I stream and on free-format tracks with frames of two sizes.
//
// Each stream is opened alone and joined to a copy of itself. Open walks every joined stream, which
// indexes its frames. It walks a stream alone only when no tag frame gives its length. The seeks run
// far forward first, then back and forth, to the first and last samples, to frame edges, and to
// random samples.
func TestSeek(t *testing.T) {
	t.Parallel()

	large, _ := audioFrames(t, "free.mp3")
	small := freeFormat(t, "mpeg1-mono.mp3")

	// streams holds the streams built here, and every fixture under its file name.
	streams := map[string][]byte{
		"Layer I":                  layer1Stream(t, 30),
		"large, then small frames": slices.Concat(large, small),
		"small, then large frames": slices.Concat(small, large),
	}

	for _, name := range fixtureNames(t, "*.mp[23]") {
		data, err := os.ReadFile("testdata/" + name)
		require.NoError(t, err)

		streams[name] = data
	}

	for name, data := range streams {
		// Each row holds the stream in one form it is opened in.
		for kind, stream := range map[string][]byte{"alone": data, "joined to a copy": slices.Concat(data, data)} {
			t.Run(name+" "+kind, func(t *testing.T) {
				t.Parallel()

				whole := openFile(t, stream)
				want := readAll(t, whole, 1000)
				length := int64(len(want))

				decoder := openFile(t, stream)
				_, head, _ := frame.Find(stream, nil)
				samples := int64(head.Samples())

				targets := make([]int64, 0, 32)
				targets = append(targets, length*3/4, 0, length-1, 1, samples-1, samples, length/2, 2*samples+7)
				random := rand.New(rand.NewPCG(1, 2))

				for len(targets) < cap(targets) {
					targets = append(targets, random.Int64N(length))
				}

				buffer := make([][2]float64, 3000)

				for _, target := range targets {
					require.NoError(t, decoder.Seek(t.Context(), target))
					require.Equal(t, target, decoder.Position())

					read := readFull(t, decoder, buffer[:min(int64(len(buffer)), length-target)])

					if !slices.Equal(want[target:target+int64(read)], buffer[:read]) {
						require.Failf(t, "the samples differ", "after a seek to sample %d of %d", target, length)
					}

					assert.Equal(t, target+int64(read), decoder.Position())
				}

				require.NoError(t, decoder.Seek(t.Context(), length))
				assert.Equal(t, length, decoder.Position())

				read, err := decoder.Read(buffer)
				assert.Zero(t, read)
				require.ErrorIs(t, err, io.EOF)
			})
		}
	}
}

// TestSeekUndecodable checks that the samples after a seek are those of a decode from the start, bit
// for bit, when a frame decoded before the target fails to decode.
//
// The seeks go to the start of every frame, so the frame that fails lies at every distance before a
// target.
func TestSeekUndecodable(t *testing.T) {
	t.Parallel()

	joint, starts := audioFrames(t, "mpeg1-joint.mp3")

	head := mp3test.Header{Version: mp3test.MPEG1, Layer: mp3test.Layer3}
	undecodable := mp3test.UndecodableSideInfo()

	mp3test.Place(joint, starts[6]+frame.HeaderSize, head.SideInfo(&undecodable))

	layer1 := layer1Stream(t, 12)
	forbidAllocation(layer1, len(layer1)/2)

	// tests holds streams in which one frame fails to decode.
	tests := []struct {
		name string
		data []byte
	}{
		{"a block type in Layer III", joint},
		{"an allocation in Layer I", layer1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			whole := openFile(t, tt.data)
			want := readAll(t, whole, 1000)
			require.Equal(t, int64(1), whole.Stats().Undecodable)

			_, head, _ := frame.Find(tt.data, nil)
			decoder := openFile(t, tt.data)
			buffer := make([][2]float64, head.Samples())

			for target := 0; target < len(want); target += head.Samples() {
				require.NoError(t, decoder.Seek(t.Context(), int64(target)))
				require.Len(t, buffer, readFull(t, decoder, buffer))
				assert.True(t, slices.Equal(want[target:target+len(buffer)], buffer), "after a seek to sample %d", target)
			}
		})
	}
}

// TestSeekRange checks that a seek outside the stream fails and leaves the decoder where it was,
// and that a stream that cannot seek refuses.
func TestSeekRange(t *testing.T) {
	t.Parallel()

	data, err := os.ReadFile("testdata/mpeg1-joint.mp3")
	require.NoError(t, err)

	decoder := openFile(t, data)
	length, _ := decoder.Len()

	for _, sample := range []int64{-1, length + 1} {
		require.ErrorIs(t, decoder.Seek(t.Context(), sample), mp3.ErrOutOfRange)
		assert.Zero(t, decoder.Position())
	}

	stream, err := mp3.OpenStream(t.Context(), bytes.NewReader(data))
	require.NoError(t, err)
	require.ErrorIs(t, stream.Seek(t.Context(), 0), mp3.ErrNotSeekable)
}

// TestSeekInterrupted checks a decoder whose seek stops partway, at each read the seek takes.
//
// Nothing remains of the frames read before the seek, so two decoders that have read different
// samples go on the same way. Stats counts only the frames whose samples Read gives. After the
// frames that restore the decoder's state, the samples are those a decode from the start gives from
// Position on. The next seek is exact again.
func TestSeekInterrupted(t *testing.T) {
	t.Parallel()

	// tests holds seeks that a canceled context or a failed read stops. The tag of the Layer III
	// fixture gives its length, so a seek forward walks its frames. Open walks the Layer II fixture,
	// so a seek finds the frames it decodes first through the index.
	tests := []struct {
		read error
		want error
		name string
		file string
		// before holds the samples each decoder reads before the seek.
		before [2]int
		sample int
	}{
		{nil, context.Canceled, "canceled forward", "free.mp3", [2]int{0, 2000}, 17000},
		{nil, context.Canceled, "canceled back", "free.mp3", [2]int{12000, 17000}, 6000},
		{errRead, errRead, "a read forward", "free.mp3", [2]int{0, 2000}, 17000},
		{errRead, errRead, "a read back", "free.mp3", [2]int{12000, 17000}, 6000},
		{errRead, errRead, "a read of Layer II", "layer2-384.mp2", [2]int{0, 2000}, 17000},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			data, err := os.ReadFile("testdata/" + tt.file)
			require.NoError(t, err)

			want := readAll(t, openFile(t, data), 1000)
			_, head, _ := frame.Find(data, nil)
			restored := head.Preroll() * head.Samples()

			// interrupted seeks after reading some samples, interrupted at a position of the file. It
			// reports whether that stopped the seek.
			interrupted := func(before int, at int64) (*mp3.Decoder, bool) {
				file := &interruptedFile{Reader: bytes.NewReader(data), interrupt: nil, at: at}
				decoder, err := mp3.Open(t.Context(), file)
				require.NoError(t, err)

				readFull(t, decoder, make([][2]float64, before))

				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()

				file.interrupt = func() error {
					cancel()

					return tt.read
				}

				counted := decoder.Stats()

				err = decoder.Seek(ctx, int64(tt.sample))
				file.interrupt = nil

				if err != nil {
					require.ErrorIs(t, err, tt.want)
					require.Equal(t, counted, decoder.Stats())
				}

				return decoder, err != nil
			}

			stops := 0

			for at := int64(0); ; at += 500 {
				decoder, stopped := interrupted(tt.before[0], at)
				if !stopped {
					break
				}

				other, stopped := interrupted(tt.before[1], at)
				require.True(t, stopped)

				position, counted := int(decoder.Position()), decoder.Stats().Frames
				samples := readAll(t, decoder, 1000)

				require.Len(t, samples, len(want)-position)
				require.True(t, slices.Equal(want[position+restored:], samples[restored:]), "the samples differ from Position on")
				require.Equal(t, int64((len(samples)+head.Samples()-1)/head.Samples()), decoder.Stats().Frames-counted,
					"the frames that give the samples are not those counted")

				require.Equal(t, int64(position), other.Position())
				require.True(t, slices.Equal(samples, readAll(t, other, 1000)), "samples of the frames read before remain")

				require.NoError(t, decoder.Seek(t.Context(), 5000))
				require.True(t, slices.Equal(want[5000:], readAll(t, decoder, 1000)), "the samples differ after the next seek")

				stops++
			}

			assert.Positive(t, stops)
		})
	}
}

// TestSeekUnmoved checks that a seek that stops before it moves leaves the decoder as it was.
func TestSeekUnmoved(t *testing.T) {
	t.Parallel()

	// tests holds seeks whose context is canceled first, and one that a failed read stops. The seek to
	// sample 8500 has no walk, since it decodes first the frame that Read would decode next. Only part
	// of that frame is buffered.
	tests := []struct {
		read   error
		want   error
		name   string
		file   string
		sample int64
	}{
		{nil, context.Canceled, "canceled forward", "free.mp3", 17000},
		{nil, context.Canceled, "canceled back", "free.mp3", 1000},
		{errRead, errRead, "a read", "layer2-384.mp2", 8500},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			data, err := os.ReadFile("testdata/" + tt.file)
			require.NoError(t, err)

			want := readAll(t, openFile(t, data), 1000)

			file := &interruptedFile{Reader: bytes.NewReader(data), interrupt: nil, at: 0}
			decoder, err := mp3.Open(t.Context(), file)
			require.NoError(t, err)

			readFull(t, decoder, make([][2]float64, 6000))

			counted := decoder.Stats()

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			if tt.read == nil {
				cancel()
			}

			file.interrupt = func() error { return tt.read }

			require.ErrorIs(t, decoder.Seek(ctx, tt.sample), tt.want)

			file.interrupt = nil

			assert.Equal(t, int64(6000), decoder.Position())
			assert.Equal(t, counted, decoder.Stats())
			assert.True(t, slices.Equal(want[6000:], readAll(t, decoder, 1000)), "the samples differ")
		})
	}
}

// openFile opens a stream as a file.
func openFile(tb testing.TB, data []byte) *mp3.Decoder {
	tb.Helper()

	decoder, err := mp3.Open(tb.Context(), bytes.NewReader(data))
	require.NoError(tb, err)

	return decoder
}

// readFull reads samples from a decoder until the buffer is full or the stream ends.
func readFull(tb testing.TB, decoder *mp3.Decoder, buffer [][2]float64) int {
	tb.Helper()

	filled := 0

	for filled < len(buffer) {
		read, err := decoder.Read(buffer[filled:])
		filled += read

		if err == io.EOF { //nolint:errorlint // Read returns io.EOF itself.
			break
		}

		require.NoError(tb, err)
	}

	return filled
}
