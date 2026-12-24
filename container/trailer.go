// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: Apache-2.0

package container

import (
	"bytes"
	"encoding/binary"
	"slices"
	"strconv"
)

// ID3v1 tags.
const (
	// id3v1Magic starts an ID3v1 tag.
	id3v1Magic = "TAG"
	// id3v1Size is the size of an ID3v1 tag.
	id3v1Size = 128
)

// APEv2 tags.
const (
	// apeMagic starts an APE tag's footer and header.
	apeMagic = "APETAGEX"
	// apeFooterSize is the size of an APE tag's footer and of its optional header.
	apeFooterSize = 32
	// apeVersionAt is the offset of the version in the footer.
	apeVersionAt = 8
	// apeSizeAt is the offset of the tag size in the footer, which counts the items and the footer.
	apeSizeAt = 12
	// apeFlagsAt is the offset of the flags in the footer.
	apeFlagsAt = 20
	// apeMaxVersion is the highest version a tag may have.
	apeMaxVersion = 2000
	// apeMaxSize is the largest tag size taken.
	apeMaxSize = 16<<20 + apeFooterSize
	// apeHasHeader flags a tag that has a header.
	apeHasHeader = 1 << 31
	// apeIsHeader flags a header rather than a footer.
	apeIsHeader = 1 << 29
	// apeKeyAt is the offset of the key in an item, after the size of its value and its flags.
	apeKeyAt = 8
)

// Lyrics3 v2.00 tags.
const (
	// lyricsBegin starts a tag.
	lyricsBegin = "LYRICSBEGIN"
	// lyricsEnd ends a tag.
	lyricsEnd = "LYRICS200"
	// lyricsDigits is the number of decimal digits in the size before the end marker.
	lyricsDigits = 6
)

// TrailerSize returns the size of the tags at the end of a stream.
//
// It removes ID3v1, APEv2 and Lyrics3 v2.00 tags in any order, and stops at a damaged one. A size
// that exceeds tail is only the claim of an APE footer, which may be damaged. The caller must call
// again with that many bytes, or ignore the size when the stream holds fewer. A size that exceeds
// tail again comes only from a crafted stream, and the caller must ignore it too.
//
// Parameters:
//   - tail: the last bytes of the stream.
//
// Returns:
//   - int: the size of the tags in bytes, or 0 when the stream ends with none.
func TrailerSize(tail []byte) int {
	total := 0

	for total < len(tail) {
		rest := tail[:len(tail)-total]

		size := id3v1Tag(rest)
		if size == 0 {
			size = lyricsTag(rest)
		}

		// The check of an APE tag can walk all of rest. It comes last, so that a tag it rejects ends the
		// search and no bytes are walked twice.
		if size == 0 {
			size = apeTag(rest)
		}

		if size == 0 {
			break
		}

		total += size
	}

	return total
}

// id3v1Tag returns the size of the ID3v1 tag that rest ends with.
//
// Parameters:
//   - rest: the bytes.
//
// Returns:
//   - int: the size in bytes, or 0 when rest ends with no tag.
func id3v1Tag(rest []byte) int {
	if len(rest) < id3v1Size || string(rest[len(rest)-id3v1Size:][:len(id3v1Magic)]) != id3v1Magic {
		return 0
	}

	return id3v1Size
}

// apeTag returns the size of the APEv2 tag whose footer rest ends with.
//
// Parameters:
//   - rest: the bytes.
//
// Returns:
//   - int: the size in bytes with the header, which may exceed rest, or 0 when rest ends with no
//     footer or holds no tag where the footer says.
func apeTag(rest []byte) int {
	if len(rest) < apeFooterSize {
		return 0
	}

	footer := rest[len(rest)-apeFooterSize:]
	if string(footer[:len(apeMagic)]) != apeMagic {
		return 0
	}

	version := binary.LittleEndian.Uint32(footer[apeVersionAt:])
	size := binary.LittleEndian.Uint32(footer[apeSizeAt:])
	flags := binary.LittleEndian.Uint32(footer[apeFlagsAt:])

	if version > apeMaxVersion || size < apeFooterSize || size > apeMaxSize || flags&apeIsHeader != 0 {
		return 0
	}

	if flags&apeHasHeader != 0 {
		size += apeFooterSize
	}

	start := len(rest) - int(size)
	if start >= 0 && !apeWhole(rest[start:]) {
		return 0
	}

	return int(size)
}

// apeWhole reports whether an APEv2 tag is whole.
//
// Parameters:
//   - tag: the bytes that the tag's footer claims, up to the end of the footer.
//
// Returns:
//   - bool: whether they start with a header of the footer's size, or with items that end where the
//     footer starts.
func apeWhole(tag []byte) bool {
	items, footer := tag[:len(tag)-apeFooterSize], tag[len(tag)-apeFooterSize:]

	// The size tells the tag's own header from the header of another tag. The flag that marks a header
	// goes unchecked, since some files hold a header without it.
	if string(tag[:len(apeMagic)]) == apeMagic {
		return binary.LittleEndian.Uint32(tag[apeSizeAt:]) == binary.LittleEndian.Uint32(footer[apeSizeAt:])
	}

	for len(items) > apeKeyAt {
		// A zero byte ends the key. The format allows keys of 2 to 255 characters, but other readers take
		// other lengths too. An empty key is refused, since runs of zeros in the audio would read as items.
		key, value, ended := bytes.Cut(items[apeKeyAt:], []byte{0})
		if !ended || len(key) == 0 {
			return false
		}

		if slices.ContainsFunc(key, func(char byte) bool { return char < ' ' || char > '~' }) {
			return false
		}

		size := binary.LittleEndian.Uint32(items)
		if uint64(size) > uint64(len(value)) {
			return false
		}

		items = value[size:]
	}

	return len(items) == 0
}

// lyricsTag returns the size of the Lyrics3 v2.00 tag that rest ends with.
//
// Parameters:
//   - rest: the bytes.
//
// Returns:
//   - int: the size in bytes, or 0 when rest ends with no whole tag.
func lyricsTag(rest []byte) int {
	trailer := lyricsDigits + len(lyricsEnd)
	if len(rest) < trailer || string(rest[len(rest)-len(lyricsEnd):]) != lyricsEnd {
		return 0
	}

	body, err := strconv.Atoi(string(rest[len(rest)-trailer : len(rest)-len(lyricsEnd)]))
	if err != nil || body < len(lyricsBegin) || body+trailer > len(rest) {
		return 0
	}

	start := len(rest) - trailer - body
	if string(rest[start:start+len(lyricsBegin)]) != lyricsBegin {
		return 0
	}

	return body + trailer
}
