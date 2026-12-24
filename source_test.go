// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: Apache-2.0

package mp3

import (
	"bytes"
	"context"
	"io"
	"slices"
	"testing"
	"testing/iotest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/mp3-decoder/internal/mp3test"
)

// TestSourceEnsure checks that ensure keeps the unused bytes in order across reads of a byte at a
// time, and that it stops at the end of the stream.
func TestSourceEnsure(t *testing.T) {
	t.Parallel()

	data := make([]byte, 3*readSize)
	for at := range data {
		data[at] = byte(at % 251)
	}

	s := source{reader: iotest.OneByteReader(bytes.NewReader(data))}

	require.NoError(t, s.ensure(t.Context(), 100))
	assert.Equal(t, data[:100], s.bytes())

	s.consume(60)
	require.NoError(t, s.ensure(t.Context(), 2*readSize))
	assert.Equal(t, data[60:60+2*readSize], s.bytes())

	require.NoError(t, s.ensure(t.Context(), len(data)))
	assert.Equal(t, data[60:], s.bytes())
	assert.True(t, s.ended)
}

// TestSourceEnsureEmptyReads checks that ensure reads on after 99 empty reads in a row, to more bytes
// or to the end of the stream. It fails after 100, and carries on when called again.
func TestSourceEnsureEmptyReads(t *testing.T) {
	t.Parallel()

	data := make([]byte, 2*readSize)

	patient := source{reader: &pausingReader{Reader: bytes.NewReader(data), pauses: 99}}
	require.NoError(t, patient.ensure(t.Context(), len(data)))
	assert.Len(t, patient.bytes(), len(data))

	stalled := source{reader: &pausingReader{Reader: bytes.NewReader(data), pauses: 100}}
	require.ErrorIs(t, stalled.ensure(t.Context(), 1), io.ErrNoProgress)
	require.NoError(t, stalled.ensure(t.Context(), 1))
	assert.Len(t, stalled.bytes(), readSize)

	ending := source{reader: &pausingReader{Reader: bytes.NewReader(nil), pauses: 99}}
	require.NoError(t, ending.ensure(t.Context(), 1))
	assert.True(t, ending.ended)
}

// TestSourceEnsureCanceled checks that ensure fails when a read cancels the context, and when the
// bytes wanted are already buffered, and that it loses no bytes.
func TestSourceEnsureCanceled(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	file := &cancelingReader{Reader: bytes.NewReader(make([]byte, readSize)), cancel: cancel}
	s := source{reader: file}

	require.ErrorIs(t, s.ensure(ctx, 1), context.Canceled, "the bytes read")
	require.ErrorIs(t, s.ensure(ctx, 1), context.Canceled, "the bytes buffered")
	require.NoError(t, s.ensure(t.Context(), 1))
	assert.Len(t, s.bytes(), readSize)
	assert.Equal(t, 1, file.reads)
}

// TestSourceDiscard checks that discard moves past buffered bytes, and that reading then moves past
// the rest, even when the first read after it fails.
func TestSourceDiscard(t *testing.T) {
	t.Parallel()

	data := make([]byte, 4*readSize)
	for at := range data {
		data[at] = byte(at % 251)
	}

	s := source{reader: iotest.TimeoutReader(bytes.NewReader(data))}

	require.NoError(t, s.ensure(t.Context(), 10))
	s.discard(2*readSize + 5)
	require.ErrorIs(t, s.ensure(t.Context(), 10), iotest.ErrTimeout)
	require.NoError(t, s.ensure(t.Context(), 10))
	assert.Equal(t, int64(2*readSize+5), s.passed)
	assert.Equal(t, data[2*readSize+5:2*readSize+15], s.bytes()[:10])

	s.discard(len(data))
	require.NoError(t, s.ensure(t.Context(), 1))
	assert.True(t, s.ended)
	assert.Empty(t, s.bytes())
}

// TestSourceHolds checks that a file holds the bytes up to its end and no more, and that a stream
// without a known end may hold any count.
func TestSourceHolds(t *testing.T) {
	t.Parallel()

	file := source{file: bytes.NewReader(nil), passed: 150, end: 200}
	assert.True(t, file.holds(50))
	assert.False(t, file.holds(51))

	stream := source{passed: 150}
	assert.True(t, stream.holds(51))
}

// TestAudioEnd checks where the audio of a file ends, before whole tags and with damaged ones.
func TestAudioEnd(t *testing.T) {
	t.Parallel()

	audio := frames(stereoHead, 3)
	size := int64(len(audio))
	long := frames(stereoHead, 400)
	tagged := slices.Concat(mp3test.APE{Items: 40, Header: true}.Bytes(), audio)

	// tests holds files of 3 frames, and one of 400 frames, which is more than the bytes searched. A
	// damaged footer is a tag cut to its last 32 bytes. They stay in the audio. So do the tags after a
	// footer that claims more than the file.
	tests := []struct {
		name string
		file io.ReadSeeker
		want int64
	}{
		{"no tags", bytes.NewReader(audio), size},
		{"tags", bytes.NewReader(slices.Concat(audio, mp3test.APE{Items: 40, Header: true}.Bytes(), mp3test.ID3v1())), size},
		{
			"a tag larger than the bytes searched",
			bytes.NewReader(slices.Concat(audio, mp3test.APE{Items: 2 * tailSize}.Bytes(), mp3test.ID3v1())), size,
		},
		{
			"a footer that claims some of the audio",
			bytes.NewReader(slices.Concat(audio, mp3test.APE{Items: 500}.Bytes()[500:], mp3test.ID3v1())), size + 32,
		},
		{
			"a footer that claims audio beyond the bytes searched",
			bytes.NewReader(slices.Concat(long, mp3test.APE{Items: 2 * tailSize}.Bytes()[2*tailSize:], mp3test.ID3v1())),
			int64(len(long)) + 32,
		},
		{
			"a footer that claims the whole file",
			bytes.NewReader(slices.Concat(audio, mp3test.APE{Items: len(audio)}.Bytes()[len(audio):])), size + 32,
		},
		{
			"a footer that claims the whole file, which starts with another tag",
			bytes.NewReader(slices.Concat(tagged, mp3test.APE{Items: len(tagged)}.Bytes()[len(tagged):])),
			int64(len(tagged)) + 32,
		},
		{
			"a footer that claims more",
			bytes.NewReader(slices.Concat(audio, mp3test.APE{Items: 5000}.Bytes()[5000:], mp3test.ID3v1())), size + 32 + 128,
		},
		{
			"a tag that the file has gained",
			&grownFile{Reader: bytes.NewReader(slices.Concat(audio, mp3test.ID3v1())), size: size}, size,
		},
		{"a file of tags alone", bytes.NewReader(mp3test.ID3v1()), 0},
		{"an empty file", bytes.NewReader(nil), 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			end, err := audioEnd(t.Context(), tt.file)
			require.NoError(t, err)
			assert.Equal(t, tt.want, end)
		})
	}
}

// TestAudioEndReads checks that the search for the end of the audio reads the last 64 KiB, then at most
// once more, even when each read uncovers a footer that claims more bytes than were read.
func TestAudioEndReads(t *testing.T) {
	t.Parallel()

	long := frames(stereoHead, 400)
	large := mp3test.APE{Items: 2 * tailSize}.Bytes()

	// The last 32 bytes of this Lyrics3 tag of 46 are also an APE footer that claims 78 bytes. When it
	// repeats, each read starts 32 bytes before the end of a tag, so it holds the footer alone.
	lyrics := mp3test.APE{Items: 46}.Bytes()[32:]
	copy(lyrics, "LYRICSBEGIN")
	copy(lyrics[len(lyrics)-15:], "000031LYRICS200")
	growing := bytes.Repeat(lyrics, 4*tailSize/len(lyrics))

	// tests holds files, the most bytes the search may read of each, and where the audio ends.
	tests := []struct {
		name  string
		data  []byte
		reads int
		want  int
	}{
		{"no tag", long, tailSize, len(long)},
		{"a tag larger than the bytes searched", slices.Concat(long, large), tailSize + len(large), len(long)},
		{"claims that grow with each read", growing, 2*tailSize + len(lyrics), len(growing)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			file := &failingReader{Reader: bytes.NewReader(tt.data), reads: tt.reads}

			end, err := audioEnd(t.Context(), file)
			require.NoError(t, err)
			assert.Equal(t, int64(tt.want), end)
		})
	}
}

// TestAudioEndCanceled checks that the search for the end of the audio stops before its next read
// once the context is canceled.
func TestAudioEndCanceled(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	file := &cancelingReader{Reader: bytes.NewReader(make([]byte, 2*readSize)), cancel: cancel}

	_, err := audioEnd(ctx, file)
	require.ErrorIs(t, err, context.Canceled)
	assert.Equal(t, 1, file.reads)
}
