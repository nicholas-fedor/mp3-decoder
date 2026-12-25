// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: Apache-2.0

package huffman

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/mp3-decoder/internal/bits"
)

// TestBigValuesNoBits checks that table 0 and the unused tables 4 and 14 decode zeros and read no
// bits, even with the reader at the end of the Huffman data.
func TestBigValuesNoBits(t *testing.T) {
	t.Parallel()

	for _, table := range []int{0, 4, 14} {
		var r bits.Reader

		r.Reset([]byte{0xff, 0xff}, 0)

		got := []int{9, 9, 9, 9}

		assert.Equal(t, 4, BigValues(&r, table, got, 0), "table %d", table)
		assert.Equal(t, []int{0, 0, 0, 0}, got, "table %d", table)
		assert.Zero(t, r.Pos(), "table %d", table)
	}
}

// TestBigValuesEnd checks that decoding stops at the end of the Huffman data, and that a pair that
// starts before the end is decoded whole.
//
// Table 1 codes the pair (0, 0) as 1 and (1, 0) as 01. The bits 1 1 01 0 hold two pairs of zeros,
// then (1, 0) from bit 2 with its sign at bit 4. With the end at bit 3, that pair is the last.
func TestBigValuesEnd(t *testing.T) {
	t.Parallel()

	var r bits.Reader

	r.Reset([]byte{0b1101_0000}, 0)

	got := []int{9, 9, 9, 9, 9, 9, 9, 9}

	assert.Equal(t, 6, BigValues(&r, 1, got, 3))
	assert.Equal(t, []int{0, 0, 0, 0, 1, 0, 9, 9}, got)
	assert.Equal(t, 5, r.Pos())
}

// TestComplete covers magnitudes with and without linbits, with each sign.
func TestComplete(t *testing.T) {
	t.Parallel()

	// tests holds a magnitude and the bits after its code word. The bit after each sign is its opposite,
	// so reading the wrong one shows.
	tests := []struct {
		name      string
		tail      bits.Window
		magnitude int
		linbits   uint8
		value     int
		taken     int
	}{
		{"zero", 0b1 << 63, 0, 4, 0, 0},
		{"positive", 0b01 << 62, 14, 4, 14, 1},
		{"negative", 0b1 << 63, 14, 4, -14, 1},
		{"15 without linbits", 0b1 << 63, 15, 0, -15, 1},
		{"15 with linbits of 0", 0b0000_01 << 58, 15, 4, 15, 5},
		{"15 with linbits", 0b1011_1 << 59, 15, 4, -26, 5},
		{"the largest value", 0b1_1111_1111_1111_01 << 49, 15, 13, 8206, 14},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			value, taken := complete(tt.tail, tt.magnitude, tt.linbits)

			assert.Equal(t, tt.value, value)
			assert.Equal(t, tt.taken, taken)
		})
	}
}
