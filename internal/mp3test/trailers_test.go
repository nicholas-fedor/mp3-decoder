// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: Apache-2.0

package mp3test

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestID3v2Bytes checks the syncsafe size and the footer of encoded tags.
func TestID3v2Bytes(t *testing.T) {
	t.Parallel()

	tag := ID3v2{Body: 257}.Bytes()

	assert.Len(t, tag, 10+257)
	assert.Equal(t, []byte{'I', 'D', '3', 4, 0, 0, 0, 0, 0x02, 0x01}, tag[:10])

	footed := ID3v2{Body: 257, Footer: true}.Bytes()

	assert.Len(t, footed, 20+257)
	assert.Equal(t, byte(0x10), footed[5])
	assert.Equal(t, []byte{'3', 'D', 'I', 4, 0, 0x10, 0, 0, 0x02, 0x01}, footed[len(footed)-10:])
}

// TestAPEBytes checks every byte of encoded tags, with and without a header and an item.
func TestAPEBytes(t *testing.T) {
	t.Parallel()

	// block builds a header or footer of version 2000 from the low bytes of its size and item count and
	// the high byte of its flags.
	block := func(size, count, flags byte) []byte {
		return slices.Concat(
			[]byte("APETAGEX"), []byte{0xd0, 7, 0, 0, size, 0, 0, 0, count, 0, 0, 0, 0, 0, 0, flags}, make([]byte, 8),
		)
	}

	item := []byte("\x06\x00\x00\x00\x00\x00\x00\x00Title\x00\x00\x00\x00\x00\x00\x00")

	// tests holds the shape of each tag and its bytes. An item of 20 bytes has a value of 6.
	tests := []struct {
		name string
		want []byte
		tag  APE
	}{
		{"an item", slices.Concat(item, block(52, 1, 0)), APE{Items: 20}},
		{"a header and an item", slices.Concat(block(52, 1, 0xa0), item, block(52, 1, 0x80)), APE{Items: 20, Header: true}},
		{"a header without an item", slices.Concat(block(32, 0, 0xa0), block(32, 0, 0x80)), APE{Header: true}},
		{"a footer alone", block(32, 0, 0), APE{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, tt.tag.Bytes())
		})
	}
}

// TestID3v1 checks the size and magic of an ID3v1 tag.
func TestID3v1(t *testing.T) {
	t.Parallel()

	tag := ID3v1()

	assert.Len(t, tag, 128)
	assert.Equal(t, "TAG", string(tag[:3]))
}

// TestLyrics3 checks that the size before the end marker counts the begin marker and the fields.
func TestLyrics3(t *testing.T) {
	t.Parallel()

	tag := Lyrics3(20)

	assert.Len(t, tag, 31+15)
	assert.Equal(t, "LYRICSBEGIN", string(tag[:11]))
	assert.Equal(t, "000031LYRICS200", string(tag[31:]))
}
