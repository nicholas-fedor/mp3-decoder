// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: Apache-2.0

package frame

// linkedHeader is a free-format header and its place in the window.
type linkedHeader struct {
	// head is the header.
	head Header
	// at is the header's offset.
	at int
}

// headerLinks links each free-format header in a window to the next one of its stream.
//
// A search that measures one false header after another meets the same headers again each time. With
// the links it looks for each header once, and then visits only those of the frame's own stream. Their
// size is fixed, so no input makes them grow.
type headerLinks struct {
	// window is the bytes that hold the headers.
	window []byte
	// newest holds the last header linked of each stream.
	newest [freeStreams]linkedHeader
	// end is the offset where the search for more headers carries on.
	end int
	// streams is the number of streams in newest.
	streams int
	// next holds the distance from a header to the next one of its stream, or 0 while none is linked.
	next [linkPlaces]uint16
}

// Sizes of the links.
const (
	// freeStreams is the number of free-format streams that [Header.SameStream] tells apart, one for
	// each of 3 versions, 3 layers and 3 sampling frequencies.
	freeStreams = 3 * 3 * 3
	// headerGap is the least distance between two free-format headers. The third byte of one starts with
	// four 0 bits, so no other header starts at its second or third byte.
	headerGap = 3
	// linkPlaces is the number of headers whose links are held. It covers the largest frame and the
	// header after it.
	linkPlaces = (MaxSize+HeaderSize)/headerGap + 2
	// linkReach is the least distance in bytes at which a later header can take a header's place.
	linkReach = (linkPlaces-1)*headerGap + 1
)

// add links the header before it in its stream to a header.
//
// Parameters:
//   - at: the header's offset, past every header added before.
//   - head: the header.
func (l *headerLinks) add(at int, head Header) {
	l.end = at + 1
	l.next[place(at)] = 0

	for i := range l.newest[:l.streams] {
		newest := &l.newest[i]
		if !newest.head.SameStream(head) {
			continue
		}

		// A header further back may have lost its place in next to a later one.
		if at-newest.at < linkReach {
			l.next[place(newest.at)] = uint16(at - newest.at) //nolint:gosec // The distance is below linkReach.
		}

		newest.at = at

		return
	}

	l.newest[l.streams] = linkedHeader{head: head, at: at}
	l.streams++
}

// after finds the next header of the same stream.
//
// Parameters:
//   - at: the offset of a header that start or after gave.
//   - limit: the offset where the header must end at the latest, at most linkReach past the offset
//     given to start.
//
// Returns:
//   - int: the header's offset.
//   - bool: whether there is one.
func (l *headerLinks) after(at, limit int) (int, bool) {
	for l.next[place(at)] == 0 {
		found, head, ok := nextHeader(l.window[:limit], l.end, isFree)
		if !ok {
			l.end = max(l.end, found)

			return 0, false
		}

		l.add(found, head)
	}

	at += int(l.next[place(at)])

	return at, at+HeaderSize <= limit
}

// start adds a free-format header, unless the search for later headers has passed it already.
//
// The links from the header can then be followed.
//
// Parameters:
//   - at: the header's offset, which must not be lower than in the call before.
//   - head: the header.
func (l *headerLinks) start(at int, head Header) {
	if at >= l.end {
		l.add(at, head)
	}
}

// isFree reports whether a header is a free-format one.
//
// Parameters:
//   - head: the header.
//
// Returns:
//   - bool: whether it is.
func isFree(head Header) bool {
	return head.Free
}

// place returns the place of a header's link.
//
// Parameters:
//   - at: the header's offset.
//
// Returns:
//   - int: the index of its link.
func place(at int) int {
	return at / headerGap % linkPlaces
}
