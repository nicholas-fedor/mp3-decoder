// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: Apache-2.0

package frame

import (
	"bytes"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/mp3-decoder/internal/mp3test"
)

// BenchmarkFind measures searches for the first confirmed frame.
func BenchmarkFind(b *testing.B) {
	random := make([]byte, 64<<10)
	_, err := rand.NewChaCha8([32]byte{}).Read(random)
	require.NoError(b, err)

	two := slices.Repeat(mpeg1Head.Frame(417), 2)
	free := mp3test.Place(freeHead.Frame(1306), HeaderSize, random[:1302])

	junk := falseHeaders(64<<10, 3, freeHeads())

	// tests holds windows with a confirmed frame. The false header is a free-format one, and each of
	// the headers after it has to be ruled out as the next header of its stream.
	tests := []struct {
		name   string
		window []byte
	}{
		{"64 KiB of random bytes", slices.Concat(random, two)},
		{"64 KiB of 0xff bytes", slices.Concat(bytes.Repeat([]byte{0xff}, 64<<10), two)},
		{"free-format frame", slices.Repeat(free, 3)},
		{"false header before others", slices.Concat(freeHead.Bytes(), bytes.Repeat(mpeg2Head.Bytes(), 900), two)},
		{"64 KiB of false headers", slices.Concat(junk, two)},
	}

	for _, tt := range tests {
		b.Run(tt.name, func(b *testing.B) {
			b.SetBytes(int64(len(tt.window)))

			for b.Loop() {
				if _, _, confirmed := Find(tt.window, nil); !confirmed {
					b.Fatal("no frame found")
				}
			}
		})
	}
}
