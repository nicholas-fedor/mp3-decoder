// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: Apache-2.0

package bits

// Window holds the next bits of a [Reader], the first in the highest place.
//
// Taking several fields from one window saves loading the bytes again for each.
type Window uint64

// Window sizes.
const (
	// MinWindow is the fewest bits a reader's window holds, when the next bit is the last of its byte.
	MinWindow = windowBytes<<byteShift - bitMask
	// windowBytes is the number of bytes a window is loaded from.
	windowBytes = 8
	// shiftMask keeps a shift below 64, which spares the compiler a check for longer ones.
	shiftMask = 63
)

// After returns the window without its first bits.
//
// Parameters:
//   - n: the number of bits, from 0 to 63.
//
// Returns:
//   - Window: the bits after them, then zeros.
func (w Window) After(n int) Window {
	return w << (n & shiftMask)
}

// First returns the first bits.
//
// Where int has 32 bits, a read of 32 ones gives -1.
//
// Parameters:
//   - n: the number of bits, from 0 to [MaxRead].
//
// Returns:
//   - int: the bits, the first in the highest place.
func (w Window) First(n int) int {
	// Two shifts give 0 for no bits, where one of 64 would be masked to none.
	return int(w >> 1 >> ((shiftMask - n) & shiftMask)) //nolint:gosec // At most 32 bits.
}
