// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: Apache-2.0

package bits

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestWindowMatchesModel checks every field of up to 32 bits in the first 57 bits of the window at
// every position, including windows that run past the end of the bytes.
func TestWindowMatchesModel(t *testing.T) {
	t.Parallel()

	data := noise(24)

	// tests splits the positions by how many bytes are left to load. Each range excludes its end.
	tests := []struct {
		name string
		from int
		to   int
	}{
		{"eight bytes or more left", 0, 17 * 8},
		{"one to seven bytes left", 17 * 8, 24 * 8},
		{"no bytes left", 24 * 8, 25 * 8},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var r Reader

			for pos := tt.from; pos < tt.to; pos++ {
				r.Reset(data, pos)

				window := r.Window()
				require.Equal(t, pos, r.Pos())

				for skipped := range MinWindow {
					for n := range min(MaxRead, MinWindow-skipped) + 1 {
						require.Equal(t, int(model(data, pos+skipped, n)), window.After(skipped).First(n),
							"%d bits after %d at %d", n, skipped, pos)
					}
				}
			}
		})
	}
}

// TestWindowLimits checks the fewest and the most bits First and After take.
func TestWindowLimits(t *testing.T) {
	t.Parallel()

	const ones = ^Window(0)

	// tests holds what each call gives on a window of ones.
	tests := []struct {
		name string
		got  Window
		want Window
	}{
		{"first 0 bits", Window(ones.First(0)), 0},
		{"first 32 bits", Window(uint32(ones.First(MaxRead))), math.MaxUint32},
		{"after 0 bits", ones.After(0), ones},
		{"after 63 bits", ones.After(63), 1 << 63},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, tt.got)
		})
	}
}
