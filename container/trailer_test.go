// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: Apache-2.0

package container

import (
	"bytes"
	"encoding/binary"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/mp3-decoder/internal/mp3test"
)

// TestTrailerSize covers each tag alone, the tags in the orders taggers write them, and tails that
// end in no tag or in a broken one.
//
// A false footer is a tag cut to its footer, so it claims the 40 bytes before it.
func TestTrailerSize(t *testing.T) {
	t.Parallel()

	audio := bytes.Repeat([]byte{0xff, 0xfb, 0x90, 0x00, 1, 2, 3}, 20)
	falseFooter := mp3test.APE{Items: 40}.Bytes()[40:]
	falseHeaded := mp3test.APE{Items: 40, Header: true}.Bytes()[apeFooterSize+40:]
	tagged := slices.Concat(mp3test.APE{Items: 40, Header: true}.Bytes(), audio)

	tests := []struct {
		name string
		tail []byte
		want int
	}{
		{"none", audio, 0},
		{"ID3v1", slices.Concat(audio, mp3test.ID3v1()), id3v1Size},
		{"APE with a header", slices.Concat(audio, mp3test.APE{Items: 40, Header: true}.Bytes()), 40 + 2*apeFooterSize},
		{"APE without a header", slices.Concat(audio, mp3test.APE{Items: 40}.Bytes()), 40 + apeFooterSize},
		{"Lyrics3", slices.Concat(audio, mp3test.Lyrics3(20)), 20 + len(lyricsBegin) + lyricsDigits + len(lyricsEnd)},
		{
			"APE then ID3v1", slices.Concat(audio, mp3test.APE{Items: 40, Header: true}.Bytes(), mp3test.ID3v1()),
			40 + 2*apeFooterSize + id3v1Size,
		},
		{
			"Lyrics3, APE, then ID3v1",
			slices.Concat(audio, mp3test.Lyrics3(20), mp3test.APE{Items: 20}.Bytes(), mp3test.ID3v1()),
			20 + len(lyricsBegin) + lyricsDigits + len(lyricsEnd) + 20 + apeFooterSize + id3v1Size,
		},
		{"APE without items", slices.Concat(audio, mp3test.APE{}.Bytes()), apeFooterSize},
		{"APE larger than the tail", mp3test.APE{Items: 40, Header: true}.Bytes()[apeFooterSize+20:], 40 + 2*apeFooterSize},
		{"a false APE footer of a tag with a header", slices.Concat(audio, falseHeaded), 0},
		{
			"a false APE footer that claims up to the header of another tag",
			slices.Concat(tagged, mp3test.APE{Items: len(tagged)}.Bytes()[len(tagged):]), 0,
		},
		{"a false APE footer then ID3v1", slices.Concat(audio, falseFooter, mp3test.ID3v1()), id3v1Size},
		{"Lyrics3 without its begin marker", slices.Concat(audio, mp3test.Lyrics3(20)[1:]), 0},
		{"Lyrics3 larger than the tail", mp3test.Lyrics3(20)[5:], 0},
		{"Lyrics3 with a size that is not a number", slices.Concat(audio, []byte("LYRICSBEGIN00x0aaLYRICS200")), 0},
		{"short", []byte("TAG"), 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, TrailerSize(tt.tail))
		})
	}
}

// TestTrailerSizeOrder checks that a Lyrics3 tag whose end reads as an APE footer is removed as a
// Lyrics3 tag.
//
// Many such tags could each claim the same items. Trying the APE tag first would walk those items again
// for each of them.
func TestTrailerSizeOrder(t *testing.T) {
	t.Parallel()

	// The APE tag's 72 bytes are whole. Its last 43 bytes are a Lyrics3 tag too.
	tail := mp3test.APE{Items: 40}.Bytes()
	copy(tail[40-len(lyricsBegin):], lyricsBegin)
	copy(tail[len(tail)-lyricsDigits-len(lyricsEnd):], "000028"+lyricsEnd)

	assert.Equal(t, 72, apeTag(tail))
	assert.Equal(t, 43, TrailerSize(tail))
}

// TestAPEWhole covers a tag with a header, items that fill a tag up to its footer, and bytes that do
// neither.
func TestAPEWhole(t *testing.T) {
	t.Parallel()

	// item builds an item with a value of 5 bytes.
	item := func(key string) []byte {
		return slices.Concat([]byte{5, 0, 0, 0, 0, 0, 0, 0}, []byte(key), []byte("\x00value"))
	}

	tests := []struct {
		name string
		// claimed holds the bytes before the footer.
		claimed []byte
		want    bool
	}{
		{"a header of the footer's size", mp3test.APE{Header: true}.Bytes()[:apeFooterSize], true},
		{"a header of another size", mp3test.APE{Items: 40, Header: true}.Bytes()[:apeFooterSize+40], false},
		{"two items", slices.Concat(item("Title"), item("Artist")), true},
		{"an empty key", item(""), false},
		{"a key of one character", item("a"), true},
		{"a key longer than the format allows", item(strings.Repeat("k", 256)), true},
		{"the first and last characters allowed in a key", item(" ~"), true},
		{"a control character in the key", item("ab\x1f"), false},
		{"a character past the last allowed", item("ab\x7f"), false},
		{"an empty value", slices.Concat(make([]byte, apeKeyAt), []byte("Title\x00")), true},
		{"a key without an end", slices.Concat(make([]byte, apeKeyAt), []byte("Title")), false},
		{"a value that reaches into the footer", item("Title")[:apeKeyAt+6+4], false},
		{"bytes after the last item", append(item("Title"), 0), false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, apeWhole(slices.Concat(tt.claimed, mp3test.APE{}.Bytes())))
		})
	}
}

// TestAPETagRejects covers APE footers whose fields rule them out.
func TestAPETagRejects(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		damage func(footer []byte)
	}{
		{"newer version", func(f []byte) { binary.LittleEndian.PutUint32(f[apeVersionAt:], apeMaxVersion+1) }},
		{"size below the footer", func(f []byte) { binary.LittleEndian.PutUint32(f[apeSizeAt:], apeFooterSize-1) }},
		{"size too large", func(f []byte) { binary.LittleEndian.PutUint32(f[apeSizeAt:], apeMaxSize+1) }},
		{"a header, not a footer", func(f []byte) { binary.LittleEndian.PutUint32(f[apeFlagsAt:], apeIsHeader) }},
		{"no magic", func(f []byte) { f[0] = 'X' }},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			tag := mp3test.APE{Items: 20}.Bytes()
			tt.damage(tag[len(tag)-apeFooterSize:])

			assert.Zero(t, apeTag(tag))
		})
	}
}
