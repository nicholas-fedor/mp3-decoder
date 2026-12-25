// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: Apache-2.0

package mp3

// searchStart is where the search for a frame starts, and what the search needs to know there.
type searchStart struct {
	// offset is the stream's position just after the frame before.
	offset int64
	// bitrate is the bitrate of the frame before in a free-format stream, which gives its size.
	bitrate int
}

// frameIndex holds where the search for every step-th frame of a stream starts.
//
// From each entry, the scanner finds the frame as it did the first time. When the index fills, it
// drops every other entry and doubles its step. It thus stays small for a stream of any length. Its
// zero value is empty, with a step of one frame.
type frameIndex struct {
	// starts holds where the search for frame i<<shift starts, at i.
	starts []searchStart
	// shift is the base-2 logarithm of the step.
	shift uint
}

// indexSize is the most entries the index holds.
const indexSize = 1024

// add records where the search for a frame started, when the frame is the next one the index
// takes.
//
// Parameters:
//   - frame: the frame's number, from 0 for the first audio frame.
//   - start: where the search for it started.
func (x *frameIndex) add(frame int64, start searchStart) {
	if frame != int64(len(x.starts))<<x.shift {
		return
	}

	if len(x.starts) == indexSize {
		for at := range indexSize / 2 {
			x.starts[at] = x.starts[2*at]
		}

		// The frame is the first of the doubled step after the entries kept.
		x.starts = x.starts[:indexSize/2]
		x.shift++
	}

	if x.starts == nil {
		x.starts = make([]searchStart, 0, indexSize)
	}

	x.starts = append(x.starts, start)
}

// before returns the last entry at or before a frame.
//
// Parameters:
//   - frame: the frame's number.
//
// Returns:
//   - int64: the number of the entry's frame.
//   - searchStart: where the search for that frame starts.
//   - bool: whether the index holds an entry at or before the frame.
func (x *frameIndex) before(frame int64) (int64, searchStart, bool) {
	if len(x.starts) == 0 || frame < 0 {
		return 0, searchStart{}, false
	}

	at := min(frame>>x.shift, int64(len(x.starts)-1))

	return at << x.shift, x.starts[at], true
}
