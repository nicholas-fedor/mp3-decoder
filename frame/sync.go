// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: Apache-2.0

package frame

import (
	"bytes"
	"slices"
)

// verdict is what the bytes after a frame say about it.
type verdict uint8

// Verdicts.
const (
	// rejected means the bytes after the frame do not hold a header of its stream.
	rejected verdict = iota + 1
	// confirmed means a header of the frame's stream follows it.
	confirmed
	// undecided means the bytes end before they can confirm or reject the frame.
	undecided
)

// measuredFrames is the number of frames measured to find the bitrate of a free-format stream.
const measuredFrames = 8

// StreamHeadSize is the most bytes [Header.StreamBitrate] reads.
const StreamHeadSize = measuredFrames * MaxSize

// Find finds the first frame in window that the header after it confirms.
//
// A frame counts only when accept takes its header. A free-format frame needs two headers after it
// at one spacing, and its returned header carries the bitrate that spacing gives. No frame of that
// bitrate is larger than [MaxSize], padded or not. The search stops at the first frame that the
// window ends before confirming, since a longer window may confirm it.
//
// Parameters:
//   - window: the bytes to search.
//   - accept: reports whether a header may start the frame, or nil to take any header.
//
// Returns:
//   - int: the offset of the confirmed frame, or else the offset where a search of a longer window
//     starts again.
//   - Header: the header at that offset, or the zero Header when there is none.
//   - bool: whether the frame was confirmed.
func Find(window []byte, accept func(Header) bool) (int, Header, bool) {
	var unknown Header

	return unknown.FindNext(window, accept)
}

// FindNext finds the next confirmed frame in window after damage in the header's stream.
//
// It searches as [Find] does, but takes the size of a free-format frame from the header's bitrate.
// One header right after the frame then confirms it. When other bytes lie there, the frame is
// measured, so the returned header can carry another bitrate. On the zero Header, it gives what Find
// gives.
//
// When the window ends before the next header, the search stops without measuring the frame. Search a
// longer window then. When the stream holds no more bytes, call Find, which measures the frame.
//
// Parameters:
//   - window: the bytes to search.
//   - accept: reports whether a header may start the frame, or nil to take any header.
//
// Returns:
//   - int: the offset of the confirmed frame, or else the offset where a search of a longer window
//     starts again.
//   - Header: the header at that offset, or the zero Header when there is none.
//   - bool: whether the frame was confirmed.
func (h Header) FindNext(window []byte, accept func(Header) bool) (int, Header, bool) {
	var links headerLinks

	links.window = window

	at, head, ok := nextHeader(window, 0, accept)

	for ; ok; at, head, ok = nextHeader(window, at+1, accept) {
		if head.Free && h.SameStream(head) {
			head.Bitrate = h.Bitrate
		}

		found, judged := judge(&links, at, head)
		if judged != rejected {
			return at, found, judged == confirmed
		}
	}

	return at, head, false
}

// StreamBitrate returns the bitrate that a stream has from the frame at the start of window on.
//
// The header is that of the frame before, or the zero Header at the start of the stream.
//
// [Find] measures one free-format frame, so damage right after that frame can give it a wrong bitrate.
// At the start of a free-format stream, the first 8 frames that can be measured therefore vote on the
// bitrate. Later, a track with frames of another size may start. The stream then takes another bitrate
// only when the frame itself measures it and the 8 frames from there on vote for it. A track of fewer
// than 10 frames at the end of the stream is too short for that.
//
// Parameters:
//   - window: the bytes from the frame's header onward, of which at most [StreamHeadSize] are read.
//
// Returns:
//   - int: the bitrate in bit/s. It is the header's own while nothing shows another one, and 0 when that
//     is unknown too.
//   - bool: whether the bitrate is final. Otherwise a longer window may give another one.
func (h Header) StreamBitrate(window []byte) (int, bool) {
	head, ok := Parse(window)
	if !ok || !head.Free {
		return head.Bitrate, len(window) >= HeaderSize
	}

	window = window[:min(len(window), StreamHeadSize)]

	if h.Bitrate == 0 || !h.SameStream(head) {
		return head.vote(window)
	}

	var links headerLinks

	links.window = window

	measured, judged := measure(&links, 0, head)
	if judged != confirmed || measured.Bitrate == h.Bitrate {
		return h.Bitrate, judged != undecided
	}

	bitrate, final := head.vote(window)
	if final && bitrate == measured.Bitrate {
		return bitrate, true
	}

	return h.Bitrate, final
}

// measureFrames measures the first 8 frames of the header's free-format stream that window can
// measure, up to a confirmed frame of another stream.
//
// Parameters:
//   - window: the bytes to search.
//   - sizes: an empty slice with room for 8 sizes, which spares an allocation.
//
// Returns:
//   - []int: the sizes of the frames without padding, in bytes.
//   - bool: whether a longer window gives the same sizes.
func (h Header) measureFrames(window []byte, sizes []int) ([]int, bool) {
	var links headerLinks

	links.window = window

	decided := true

	at, head, ok := nextHeader(window, 0, nil)
	for ok && len(sizes) < measuredFrames {
		found, judged := judge(&links, at, head)
		step := 1

		switch {
		case judged == undecided:
			decided = false
		case judged == rejected:
		case !h.SameStream(found):
			return sizes, decided
		default:
			sizes = append(sizes, found.MinSize())

			// The next frame starts after this one, so bytes like headers inside it are not measured.
			step = found.Size()
		}

		at, head, ok = nextHeader(window, at+step, nil)
	}

	return sizes, decided && len(sizes) == measuredFrames
}

// nextHeader finds the next header in window that may start a frame.
//
// Parameters:
//   - window: the bytes to search.
//   - from: the offset where the search starts.
//   - accept: reports whether a header may start the frame, or nil to take any header.
//
// Returns:
//   - int: the header's offset, or else the offset where a search of a longer window starts again.
//   - Header: the header, or the zero Header when there is none.
//   - bool: whether there is one.
func nextHeader(window []byte, from int, accept func(Header) bool) (int, Header, bool) {
	var none Header

	// A header needs all its bytes, so a longer window looks at the last few offsets again.
	end := max(0, len(window)-HeaderSize+1)

	for at := from; at < end; at++ {
		skip := bytes.IndexByte(window[at:end], syncByte)
		if skip < 0 {
			break
		}

		at += skip

		head, ok := Parse(window[at:])
		if ok && (accept == nil || accept(head)) {
			return at, head, true
		}
	}

	return end, none, false
}

// judge judges a frame by the headers after it.
//
// A free-format frame is measured when its bitrate is unknown, and when other bytes lie where its
// bitrate puts the next header. It is not measured when the bytes end before that place.
//
// Parameters:
//   - links: the links of the window that holds the frame.
//   - at: the frame's offset, which must not be lower than in the call before with the same links.
//   - head: the frame's header.
//
// Returns:
//   - Header: the header, with a new bitrate when measuring confirms the frame.
//   - verdict: the verdict.
func judge(links *headerLinks, at int, head Header) (Header, verdict) {
	judged := rejected
	if head.Bitrate != 0 {
		judged = follows(links.window[at:], head, head.Size())
	}

	if judged == rejected && head.Free {
		return measure(links, at, head)
	}

	return head, judged
}

// measure measures a free-format frame by the two headers after it.
//
// The frame's size without padding is the spacing of every frame in the stream, so the header
// after the next one must lie at that spacing plus the next frame's padding. The spacing is a whole
// number of slots. It is at least the size of a header, since a frame can be too small for its CRC
// or side information. A padded frame of that spacing holds at most [MaxSize] bytes, so every later
// frame does too.
//
// Parameters:
//   - links: the links of the window that holds the frame.
//   - at: the frame's offset, which must not be lower than in the call before with the same links.
//   - head: the frame's header.
//
// Returns:
//   - Header: the header, with the bitrate the frame's size gives when it is confirmed.
//   - verdict: the verdict.
func measure(links *headerLinks, at int, head Header) (Header, verdict) {
	// The next header follows a frame of the largest spacing at the latest.
	end := at + MaxSize - head.slot() + head.padding() + HeaderSize
	limit := min(len(links.window), end)

	links.start(at, head)

	for later, ok := links.after(at, limit); ok; later, ok = links.after(later, limit) {
		spacing := later - at - head.padding()
		if spacing < HeaderSize || spacing%head.slot() != 0 {
			continue
		}

		next, _ := Parse(links.window[later:])

		switch follows(links.window[later:], head, spacing+next.padding()) {
		case confirmed:
			head.Bitrate = head.freeBitrate(spacing)

			return head, confirmed
		case undecided:
			return head, undecided
		default:
		}
	}

	if limit < end {
		return head, undecided
	}

	return head, rejected
}

// follows judges whether a header of head's stream starts at offset at of frame.
//
// Parameters:
//   - frame: the bytes from the frame's header onward.
//   - head: the frame's header.
//   - at: the offset of the next header.
//
// Returns:
//   - verdict: the verdict.
func follows(frame []byte, head Header, at int) verdict {
	if at+HeaderSize > len(frame) {
		return undecided
	}

	next, ok := Parse(frame[at:])
	if ok && head.SameStream(next) {
		return confirmed
	}

	return rejected
}

// freeBitrate returns the bitrate of a free-format stream whose unpadded frames hold spacing bytes.
//
// It rounds up, so Size gives spacing back.
//
// Parameters:
//   - spacing: the size of an unpadded frame in bytes.
//
// Returns:
//   - int: the bitrate in bit/s.
func (h Header) freeBitrate(spacing int) int {
	bits := spacing * bitsPerByte * h.SampleRate

	return (bits + h.Samples() - 1) / h.Samples()
}

// vote returns the bitrate that the first 8 frames measured in window give a free-format stream.
//
// A frame counts twice for the size it measures. A frame before a destroyed header measures a multiple
// of the stream's frame size, so it counts once for each size it is a multiple of. The smaller of two
// sizes that tie wins. The stream ends where a confirmed frame of another stream starts, so no frame
// after that counts.
//
// Parameters:
//   - window: the bytes from the header onward, at most [StreamHeadSize] of them.
//
// Returns:
//   - int: the bitrate in bit/s, or 0 when no frame can be measured.
//   - bool: whether the bitrate is final. Otherwise a longer window may give another one.
func (h Header) vote(window []byte) (int, bool) {
	var measured [measuredFrames]int

	sizes, final := h.measureFrames(window, measured[:0])

	slices.Sort(sizes)

	bitrate, most := 0, 0

	for _, size := range sizes {
		votes := 0

		for _, other := range sizes {
			if other == size {
				votes++
			}

			// A multiple also holds the padding of the frames it spans, up to one slot for each after the first.
			if other%size <= (other/size-1)*h.slot() {
				votes++
			}
		}

		if votes > most {
			bitrate, most = h.freeBitrate(size), votes
		}
	}

	return bitrate, final || len(window) == StreamHeadSize
}
