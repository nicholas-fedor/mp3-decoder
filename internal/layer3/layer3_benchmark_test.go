// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: Apache-2.0

package layer3_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/mp3-decoder/frame"
	"github.com/nicholas-fedor/mp3-decoder/internal/bits"
	"github.com/nicholas-fedor/mp3-decoder/internal/layer3"
)

// benchmarkGranule is one channel's granule of a file, decoded up to its quantized values.
type benchmarkGranule struct {
	spectrum layer3.Spectrum
	factors  layer3.Scalefactors
	info     layer3.GranuleInfo
	head     frame.Header
}

// benchmarkFiles holds the files the benchmarks decode, both in joint stereo from LAME at -V 2.
//
// The tone repeats a few values, and the noise holds random ones.
var benchmarkFiles = []struct {
	name string
	file string
}{
	{"tone", "mpeg1-joint.mp3"},
	{"noise", "mpeg1-noise.mp3"},
}

// BenchmarkMainData measures handing out the main data of each frame.
func BenchmarkMainData(b *testing.B) {
	for _, tt := range benchmarkFiles {
		b.Run(tt.name, func(b *testing.B) {
			frames := parsedFrames(b, tt.file)

			var reservoir layer3.Reservoir

			for b.Loop() {
				reservoir.Reset()

				for at := range frames {
					f := &frames[at]
					reservoir.MainData(f.side.MainDataBegin, f.own)
				}
			}

			b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N*len(frames)), "ns/frame")
		})
	}
}

// BenchmarkSpectrum measures reading the scalefactors and decoding the spectral values of each
// channel's granule.
func BenchmarkSpectrum(b *testing.B) {
	for _, tt := range benchmarkFiles {
		b.Run(tt.name, func(b *testing.B) {
			frames := parsedFrames(b, tt.file)

			var (
				stream   bits.Reader
				factors  [2]layer3.Scalefactors
				spectrum layer3.Spectrum
			)

			granules := 0

			for b.Loop() {
				for at := range frames {
					f := &frames[at]
					start := 0

					for gr := range 2 {
						for ch := range f.head.Channels() {
							info := &f.side.Granules[gr][ch]

							stream.Reset(f.main, start)
							factors[ch].Read(&stream, f.head, &f.side, gr, ch)
							spectrum.Read(&stream, f.head, info, start+info.Part23Length)

							start += info.Part23Length
							granules++
						}
					}
				}
			}

			b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(granules), "ns/granule")
		})
	}
}

// BenchmarkRequantize measures requantizing each channel's granule.
func BenchmarkRequantize(b *testing.B) {
	for _, tt := range benchmarkFiles {
		b.Run(tt.name, func(b *testing.B) {
			granules := benchmarkGranules(b, tt.file)

			var lines [576]float64

			for b.Loop() {
				for at := range granules {
					g := &granules[at]
					g.spectrum.Requantize(&lines, &g.info, &g.factors)
				}
			}

			b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N*len(granules)), "ns/granule")
		})
	}
}

// BenchmarkStereo measures restoring the left and right lines of each granule, all of which use
// mid/side stereo.
func BenchmarkStereo(b *testing.B) {
	for _, tt := range benchmarkFiles {
		b.Run(tt.name, func(b *testing.B) {
			channels := benchmarkGranules(b, tt.file)
			lines := make([][576]float64, len(channels))

			for at := range channels {
				g := &channels[at]
				g.spectrum.Requantize(&lines[at], &g.info, &g.factors)
			}

			for b.Loop() {
				for left := 0; left < len(channels); left += 2 {
					right := &channels[left+1]
					layer3.Stereo(right.head, &lines[left], &lines[left+1], &right.info, &right.factors)
				}
			}

			b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N*len(channels)/2), "ns/granule")
		})
	}
}

// BenchmarkReorder measures reordering one channel's granule of short blocks at 44.1 kHz.
func BenchmarkReorder(b *testing.B) {
	var lines [576]float64

	for line := range lines {
		lines[line] = float64(line)
	}

	head := frame.Header{SampleRate: 44100}
	info := layer3.GranuleInfo{BlockType: layer3.ShortBlocks}

	for b.Loop() {
		layer3.Reorder(head, &lines, &info)
	}
}

// BenchmarkDecode measures decoding each frame through every stage, from its bytes to its PCM
// samples.
func BenchmarkDecode(b *testing.B) {
	for _, tt := range benchmarkFiles {
		b.Run(tt.name, func(b *testing.B) {
			frames := parsedFrames(b, tt.file)
			pcm := make([][2]float64, frame.MaxSamples)

			var (
				decoder layer3.Decoder
				err     error
			)

			b.ReportAllocs()

			for b.Loop() {
				for at := range frames {
					_, _, err = decoder.Decode(pcm, frames[at].head, frames[at].data)
				}
			}

			require.NoError(b, err)
			b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N*len(frames)), "ns/frame")
		})
	}
}

// benchmarkGranules decodes the granules of a file in the decoder's testdata. The channels of each
// granule follow one another.
func benchmarkGranules(b *testing.B, file string) []benchmarkGranule {
	b.Helper()

	var (
		granules []benchmarkGranule
		stream   bits.Reader
		factors  [2]layer3.Scalefactors
	)

	for _, f := range parsedFrames(b, file) {
		start := 0

		for gr := range 2 {
			for ch := range f.head.Channels() {
				g := benchmarkGranule{info: f.side.Granules[gr][ch], head: f.head}

				stream.Reset(f.main, start)
				factors[ch].Read(&stream, f.head, &f.side, gr, ch)
				g.spectrum.Read(&stream, f.head, &g.info, start+g.info.Part23Length)
				g.factors = factors[ch]

				granules = append(granules, g)
				start += g.info.Part23Length
			}
		}
	}

	return granules
}
