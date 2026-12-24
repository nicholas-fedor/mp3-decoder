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
func TestTrailerSize(t *testing.T) {
	t.Parallel()

	audio := bytes.Repeat([]byte{0xff, 0xfb, 0x90, 0x00, 1, 2, 3}, 20)
	falseFooter := mp3test.APE{Items: 40}.Bytes()[40:]
	falseHeaded := mp3test.APE{Items: 40, Header: true}.Bytes()[apeFooterSize+40:]
	tagged := slices.Concat(mp3test.APE{Items: 40, Header: true}.Bytes(), audio)

	// tests holds the end of a stream and the size of the tags there. A false footer is a tag cut to its
	// footer, so it claims bytes that are not its tag's.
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

	// lyrics builds a Lyrics3 tag of 43 bytes. Its last 32 bytes are the footer of an APE tag whose items
	// take the 11 bytes before them and a count of bytes before the tag.
	lyrics := func(before int) []byte {
		tag := mp3test.APE{Items: before + len(lyricsBegin)}.Bytes()[before:]
		copy(tag, lyricsBegin)
		copy(tag[len(tag)-lyricsDigits-len(lyricsEnd):], "000028"+lyricsEnd)

		return tag
	}

	// item holds 40 bytes of an item whose value reaches past them, to the footer of the last tag.
	item := func(tags int) []byte {
		return mp3test.APE{Items: 40 + 43*tags - apeFooterSize}.Bytes()[:40]
	}

	// tests holds tails that read as one whole APE tag, and the size of the Lyrics3 tags they end with.
	tests := []struct {
		name string
		tail []byte
		want int
	}{
		{"one tag", slices.Concat(item(1), lyrics(40)), 43},
		{"two tags that claim the same item", slices.Concat(item(2), lyrics(40), lyrics(40+43)), 2 * 43},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, len(tt.tail), apeTag(tt.tail))
			assert.Equal(t, tt.want, TrailerSize(tt.tail))
		})
	}
}

// TestAPEWhole covers a tag with a header, items that fill a tag up to its footer, and bytes that do
// neither.
func TestAPEWhole(t *testing.T) {
	t.Parallel()

	// item builds an item with a value of 5 bytes.
	item := func(key string) []byte {
		return slices.Concat([]byte{5, 0, 0, 0, 0, 0, 0, 0}, []byte(key), []byte("\x00value"))
	}

	// tests holds the bytes that the footer of a tag without items follows. The footer itself is whole.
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

	// tests holds the damage done to the footer of a whole tag.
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
