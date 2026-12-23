// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: Apache-2.0

package mp3

import (
	"bytes"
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

	require.NoError(t, s.ensure(100))
	assert.Equal(t, data[:100], s.bytes())

	s.consume(60)
	require.NoError(t, s.ensure(2*readSize))
	assert.Equal(t, data[60:60+2*readSize], s.bytes())

	require.NoError(t, s.ensure(len(data)))
	assert.Equal(t, data[60:], s.bytes())
	assert.True(t, s.ended)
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

	require.NoError(t, s.ensure(10))
	s.discard(2*readSize + 5)
	require.ErrorIs(t, s.ensure(10), iotest.ErrTimeout)
	require.NoError(t, s.ensure(10))
	assert.Equal(t, int64(2*readSize+5), s.passed)
	assert.Equal(t, data[2*readSize+5:2*readSize+15], s.bytes()[:10])

	s.discard(len(data))
	require.NoError(t, s.ensure(1))
	assert.True(t, s.ended)
	assert.Empty(t, s.bytes())
}

// TestAudioEnd checks where the audio of a file ends, before whole tags and with damaged ones.
func TestAudioEnd(t *testing.T) {
	t.Parallel()

	audio := frames(stereoHead, 3)
	size := int64(len(audio))

	// tests holds files of the same audio. A damaged footer is a tag cut to its last 32 bytes. They stay
	// in the audio, as do the tags after them.
	tests := []struct {
		name string
		file io.ReadSeeker
		want int64
	}{
		{"no tags", bytes.NewReader(audio), size},
		{"tags", bytes.NewReader(slices.Concat(audio, mp3test.APE{Items: 40, Header: true}.Bytes(), mp3test.ID3v1())), size},
		{
			"a tag larger than the bytes searched",
			bytes.NewReader(slices.Concat(audio, mp3test.APE{Items: 2 * tailSize}.Bytes())), size,
		},
		{
			"a footer that claims the whole file",
			bytes.NewReader(slices.Concat(audio, mp3test.APE{Items: len(audio)}.Bytes()[len(audio):])), size + 32,
		},
		{
			"a footer that claims more",
			bytes.NewReader(slices.Concat(audio, mp3test.APE{Items: 5000}.Bytes()[5000:], mp3test.ID3v1())), size + 32 + 128,
		},
		{
			"a tag that the file has gained",
			&grownFile{Reader: bytes.NewReader(slices.Concat(audio, mp3test.ID3v1())), size: size}, size,
		},
		{"an empty file", bytes.NewReader(nil), 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			end, err := audioEnd(tt.file)
			require.NoError(t, err)
			assert.Equal(t, tt.want, end)
		})
	}
}
