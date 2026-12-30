// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: Apache-2.0

package layer3

import (
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/mp3-decoder/frame"
	"github.com/nicholas-fedor/mp3-decoder/internal/hybrid"
	"github.com/nicholas-fedor/mp3-decoder/internal/mp3test"
	"github.com/nicholas-fedor/mp3-decoder/internal/synth"
)

// frameLayout is how a built two-channel frame codes its granules, the same in both channels.
type frameLayout struct {
	// granules holds the raw block fields of each granule.
	granules [2]mp3test.Granule
	// blocks holds the block the hybrid filterbank must take for each granule.
	blocks [2]hybrid.Block
	// head is the frame's header.
	head mp3test.Header
	// region1 is the line where the second Huffman table starts in a granule with window switching.
	region1 int
	// rightEnd is the line after the right channel's last value.
	rightEnd int
	// reuse marks every scfsi group.
	reuse bool
}

// sentGranule is what a built frame sends for one channel's granule.
type sentGranule struct {
	// spectrum holds the quantized values.
	spectrum Spectrum
	// info is the side information the decoder must read.
	info GranuleInfo
	// factors holds the scalefactors the decoder must use.
	factors Scalefactors
}

// Values of scalefac_compress that make every scalefactor 2 bits wide.
const (
	// compressMPEG1 is the MPEG-1 value.
	compressMPEG1 = 9
	// compressLSF is the lower-rate value.
	compressLSF = 202
	// compressIntensity is the value for the right channel of a lower-rate intensity stereo frame.
	compressIntensity = 172
)

// TestDecodeRareFrames checks whole frames that no conformance stream holds against the formulas,
// sample by sample.
//
// Each test decodes two frames of random values and scalefactors in turn. The formulas give each
// granule's lines, and the filterbanks turn them into samples.
func TestDecodeRareFrames(t *testing.T) {
	t.Parallel()

	short := mp3test.Granule{WindowSwitching: true, BlockType: 2, SubblockGain: [3]uint32{0, 1, 2}}
	mixed := short
	mixed.MixedBlock = true

	longBlock := hybrid.Block{Long: 32}

	// tests holds the layout of the frames. A lower-rate frame holds one granule.
	tests := []struct {
		name   string
		layout frameLayout
	}{
		{"mixed blocks at 8 kHz", frameLayout{
			head:     mp3test.Header{Version: mp3test.MPEG25, Layer: mp3test.Layer3, Bitrate: 8, Rate: 2},
			granules: [2]mp3test.Granule{mixed}, blocks: [2]hybrid.Block{{Long: 4, Mixed: 4}}, region1: 72, rightEnd: 576,
		}},
		{"mixed blocks at 8 kHz with intensity stereo from long band 4", frameLayout{
			head: mp3test.Header{
				Version: mp3test.MPEG25, Layer: mp3test.Layer3, Bitrate: 8, Rate: 2, Mode: mp3test.JointStereo, Extension: 1,
			},
			granules: [2]mp3test.Granule{mixed}, blocks: [2]hybrid.Block{{Long: 4, Mixed: 4}}, region1: 72, rightEnd: 48,
		}},
		{"mixed blocks at 11.025 kHz", frameLayout{
			head:     mp3test.Header{Version: mp3test.MPEG25, Layer: mp3test.Layer3, Bitrate: 8},
			granules: [2]mp3test.Granule{mixed}, blocks: [2]hybrid.Block{{Long: 2, Mixed: 2}}, region1: 36, rightEnd: 576,
		}},
		{"mixed blocks at 12 kHz", frameLayout{
			head:     mp3test.Header{Version: mp3test.MPEG25, Layer: mp3test.Layer3, Bitrate: 8, Rate: 1},
			granules: [2]mp3test.Granule{mixed}, blocks: [2]hybrid.Block{{Long: 2, Mixed: 2}}, region1: 36, rightEnd: 576,
		}},
		{"MPEG-1 intensity stereo in long band 21 alone", frameLayout{
			head: mp3test.Header{
				Version: mp3test.MPEG1, Layer: mp3test.Layer3, Bitrate: 9, Mode: mp3test.JointStereo, Extension: 3,
			},
			blocks: [2]hybrid.Block{longBlock, longBlock}, rightEnd: 418,
		}},
		{"MPEG-1 intensity stereo in short band 12 alone", frameLayout{
			head: mp3test.Header{
				Version: mp3test.MPEG1, Layer: mp3test.Layer3, Bitrate: 9, Mode: mp3test.JointStereo, Extension: 3,
			},
			granules: [2]mp3test.Granule{short, short}, region1: 36, rightEnd: 408,
		}},
		{"scfsi after short blocks", frameLayout{
			head:     mp3test.Header{Version: mp3test.MPEG1, Layer: mp3test.Layer3, Bitrate: 9},
			granules: [2]mp3test.Granule{short, {}}, blocks: [2]hybrid.Block{{}, longBlock},
			region1: 36, rightEnd: 576, reuse: true,
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var (
				decoder Decoder
				hybrids [2]hybrid.Filterbank
				synths  [2]synth.Filterbank
			)

			rng := rand.New(rand.NewPCG(19, 20))
			got := make([][2]float64, frame.MaxSamples)

			for at := range 2 {
				data, head, sent := tt.layout.build(t, rng)

				intact, whole, err := decoder.Decode(got, head, data)
				require.NoError(t, err)
				assert.True(t, intact, "CRC")
				assert.True(t, whole, "main data")

				for gr := range head.Samples() / granulePCM {
					lines := formulaLines(head, &sent[gr])

					for ch := range lines {
						Reorder(head, &lines[ch], &sent[gr][ch].info)

						want := granuleSamples(&hybrids[ch], &synths[ch], &lines[ch], tt.layout.blocks[gr])
						for sample, value := range want {
							require.InDelta(
								t, value, got[gr*granulePCM+sample][ch], 1e-12,
								"frame %d granule %d channel %d sample %d", at, gr, ch, sample,
							)
						}
					}
				}
			}
		})
	}
}

// TestHybridBlock checks the block the hybrid filterbank takes for each kind of granule.
//
// Mixed blocks hold 2 long subbands, and 4 at 8 kHz, where short band 3 starts at line 72. A start
// or stop block with the mixed flag gives as many subbands the normal window.
func TestHybridBlock(t *testing.T) {
	t.Parallel()

	block := func(long, mixed int, window hybrid.Window) hybrid.Block {
		return hybrid.Block{Long: long, Mixed: mixed, Window: window}
	}

	// tests holds a granule, its sampling frequency, and the block the filterbank takes.
	tests := []struct {
		name string
		info GranuleInfo
		rate int
		want hybrid.Block
	}{
		{"normal", GranuleInfo{}, 44100, block(32, 0, hybrid.Normal)},
		{"start", GranuleInfo{BlockType: StartBlock}, 44100, block(32, 0, hybrid.Start)},
		{"stop", GranuleInfo{BlockType: StopBlock}, 48000, block(32, 0, hybrid.Stop)},
		{"short", GranuleInfo{BlockType: ShortBlocks}, 32000, block(0, 0, hybrid.Normal)},
		{"mixed", GranuleInfo{BlockType: ShortBlocks, MixedBlock: true}, 44100, block(2, 2, hybrid.Normal)},
		{"mixed at 22.05 kHz", GranuleInfo{BlockType: ShortBlocks, MixedBlock: true}, 22050, block(2, 2, hybrid.Normal)},
		{"mixed at 8 kHz", GranuleInfo{BlockType: ShortBlocks, MixedBlock: true}, 8000, block(4, 4, hybrid.Normal)},
		{"mixed start", GranuleInfo{BlockType: StartBlock, MixedBlock: true}, 44100, block(32, 2, hybrid.Start)},
		{"mixed stop", GranuleInfo{BlockType: StopBlock, MixedBlock: true}, 8000, block(32, 4, hybrid.Stop)},
	}

	for _, tt := range tests {
		assert.Equal(t, tt.want, hybridBlock(&tt.info, bandsAt(tt.rate)), tt.name)
	}
}

// build returns a frame of random values and scalefactors, and what it sends.
func (l *frameLayout) build(t *testing.T, rng *rand.Rand) ([]byte, frame.Header, [2][2]sentGranule) {
	t.Helper()

	head, ok := frame.Parse(l.head.Bytes())
	require.True(t, ok)

	var (
		side mp3test.SideInfo
		sent [2][2]sentGranule
		main mp3test.BitWriter
	)

	for gr := range head.Samples() / granulePCM {
		for ch := range sent[gr] {
			var reused *Scalefactors

			if l.reuse && gr == 1 {
				side.SCFSI[ch] = [4]bool{true, true, true, true}
				reused = &sent[0][ch].factors
			}

			side.Granules[gr][ch], sent[gr][ch] = l.write(&main, rng, head, gr, ch, reused)
			require.Less(t, side.Granules[gr][ch].Part23Length, uint32(1<<12), "part2_3_length")
		}
	}

	return append(append(l.head.Bytes(), l.head.SideInfo(&side)...), main.Bytes()...), head, sent
}

// write writes the main data of one channel's granule, with random values from -3 to 3, and returns
// its raw side information and what it sends.
//
// A granule that reuses scalefactors sends none, and each long band takes the one in its place.
func (l *frameLayout) write(
	w *mp3test.BitWriter, rng *rand.Rand, head frame.Header, gr, ch int, reused *Scalefactors,
) (mp3test.Granule, sentGranule) {
	var sent sentGranule

	start := w.Len()
	raw := l.granules[gr]
	raw.BigValues, raw.GlobalGain, raw.TableSelect = granuleLines/pairValues, 180, [3]uint32{7, 7, 7}

	region1 := 0
	if raw.WindowSwitching {
		raw.TableSelect[0], region1 = 5, l.region1
	}

	if reused != nil {
		raw.ScalefacCompress = compressMPEG1
		sent.factors = *reused
		clear(sent.factors.values[longBands-1:])
	} else {
		sent.factors = writeScalefactors(w, rng, head, &raw, ch)
	}

	end := granuleLines
	if ch == 1 {
		end = l.rightEnd
	}

	values := sent.spectrum.Values[:]
	for line := range end {
		values[line] = rng.IntN(7) - 3
	}

	values[end-1] = 1

	w.BigValues(int(raw.TableSelect[0]), values[:region1])
	w.BigValues(int(raw.TableSelect[1]), values[region1:])

	raw.Part23Length = uint32(w.Len() - start)
	sent.info = GranuleInfo{
		GlobalGain: int(raw.GlobalGain), ScalefacCompress: int(raw.ScalefacCompress),
		BlockType: BlockType(raw.BlockType), MixedBlock: raw.MixedBlock,
	}

	for window, gain := range raw.SubblockGain {
		sent.info.SubblockGain[window] = int(gain)
	}

	return raw, sent
}

// writeScalefactors writes random scalefactors of 2 bits for one channel's granule and returns them
// in the order they are sent. It sets the granule's scalefac_compress.
func writeScalefactors(
	w *mp3test.BitWriter, rng *rand.Rand, head frame.Header, raw *mp3test.Granule, ch int,
) Scalefactors {
	factors := mp3test.RandomScalefactors(rng, [2]int{2, 2})
	mixedShift := lsfMixedShift

	switch {
	case head.Version == frame.MPEG1:
		mixedShift = mpeg1MixedShift
		raw.ScalefacCompress = compressMPEG1
		w.MPEG1Scalefactors(raw, [4]bool{}, &factors)
	case ch == 1 && usesIntensity(head):
		raw.ScalefacCompress = compressIntensity
		w.IntensityScalefactors(raw, &factors)
	default:
		raw.ScalefacCompress = compressLSF
		w.LSFScalefactors(raw, &factors)
	}

	var sent Scalefactors

	order, short := factors.Long[:], factors.Short[:0]

	switch {
	case raw.MixedBlock:
		sent.shift = mixedShift
		order, short = factors.Long[:windows*mixedShortBand-mixedShift], factors.Short[mixedShortBand:]
	case raw.WindowSwitching:
		order, short = nil, factors.Short[:]
	default:
	}

	for _, band := range short {
		order = slices.Concat(order, band[:])
	}

	for at, factor := range order {
		sent.values[at], sent.widest[at] = uint8(factor), 3
	}

	return sent
}

// formulaLines returns each channel's lines of a granule by the requantization and joint stereo
// formulas, in the order the bitstream sends them.
func formulaLines(head frame.Header, sent *[2]sentGranule) [2][granuleLines]float64 {
	var lines [2][granuleLines]float64

	for _, widths := range publishedWidths {
		if widths.rate != head.SampleRate {
			continue
		}

		for ch := range sent {
			lines[ch] = formula(&sent[ch].spectrum, &sent[ch].info, &sent[ch].factors, widths.long, widths.short)
		}

		if head.Mode == frame.JointStereo {
			places := linePlaces(&sent[1].info, widths.long, widths.short)
			lines[0], lines[1] = stereoOracle(head, &lines[0], &lines[1], &places, &sent[1].info, &sent[1].factors)
		}
	}

	return lines
}

// granuleSamples returns one channel's samples of a granule, given its lines in order of frequency.
func granuleSamples(
	bank *hybrid.Filterbank, synthesis *synth.Filterbank, lines *[granuleLines]float64, block hybrid.Block,
) [granulePCM]float64 {
	var (
		subbands [hybrid.Samples][hybrid.Subbands]float64
		samples  [granulePCM]float64
		pcm      [synth.Subbands]float64
	)

	bank.Transform(&subbands, lines, block)

	for set := range subbands {
		synthesis.Synthesize(&pcm, &subbands[set])
		copy(samples[set*synth.Subbands:], pcm[:])
	}

	return samples
}
