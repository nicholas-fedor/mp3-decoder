// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: Apache-2.0

package huffman

import "github.com/nicholas-fedor/mp3-decoder/internal/bits"

// escape is the magnitude that linbits extend.
const escape = 15

// BigValues decodes the pairs of spectral values of one big_values region.
//
// Each pair is a code word of the region's table, then the linbits and the sign of x, then those
// of y. The unused tables 4 and 14 decode as table 0, whose pairs are zeros coded in no bits.
// Decoding stops when dst is full or at the end of the granule's Huffman data, and a pair that
// starts before the end is decoded whole. Pairs coded in no bits never reach the end, so table 0
// fills dst.
//
// Parameters:
//   - stream: the bitstream, at the region's first code word.
//   - table: the table number that table_select gives, from 0 to 31.
//   - dst: where the values go, two for each pair.
//   - end: the position of the bit after the granule's Huffman data.
//
// Returns:
//   - int: the number of values decoded, a multiple of 2.
func BigValues(stream *bits.Reader, table int, dst []int, end int) int {
	ref := bigValueLookups[table]

	if ref.root == 0 {
		decoded := len(dst) &^ 1
		clear(dst[:decoded])

		return decoded
	}

	decoded := 0

	for ; decoded+1 < len(dst) && stream.Pos() < end; decoded += 2 {
		// A pair takes 36 bits at most, so one window holds it whole.
		window := stream.Window()
		x, y, codeLen := readCode(&lookupEntries, ref, window)
		first, xLen := complete(window.After(codeLen), x, ref.linbits)
		second, yLen := complete(window.After(codeLen+xLen), y, ref.linbits)

		dst[decoded], dst[decoded+1] = first, second

		stream.Skip(codeLen + xLen + yLen)
	}

	return decoded
}

// complete gives a magnitude the linbits and the sign that follow its code word.
//
// A magnitude of 15 has linbits when its table does. A magnitude of 0 has no sign.
//
// Parameters:
//   - tail: the bits from the magnitude's linbits or sign on.
//   - magnitude: the magnitude the code word gives.
//   - linbits: the number of linbits the table has, 0 for a count1 table.
//
// Returns:
//   - value: the value.
//   - taken: the number of bits its linbits and sign take.
//
//nolint:nonamedreturns // Same-type returns need names.
func complete(tail bits.Window, magnitude int, linbits uint8) (value, taken int) {
	if magnitude == escape && linbits > 0 {
		taken = int(linbits)

		magnitude += tail.First(taken)
	}

	// A branch on the sign would often be mispredicted, since the signs of music are close to random.
	sign := tail.After(taken).First(1)

	return (magnitude ^ -sign) + sign, taken + min(magnitude, 1)
}
