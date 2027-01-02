// Copyright (c) Nicholas Fedor 2027 <nick@nickfedor.com>
// SPDX-License-Identifier: Apache-2.0

// Package layer3 decodes the audio data of MPEG audio Layer III frames.
//
// A [Decoder] takes each frame in turn. It reads the side information ([SideInfo]), then takes the
// frame's main data from the bit reservoir ([Reservoir]). Each granule's scalefactors and Huffman
// data then give its requantized spectral values. [Stereo] restores them to left and right, and
// [Reorder] puts the lines of short blocks in frequency order. The hybrid and synthesis
// filterbanks then turn them into PCM samples.
//
// A frame that fails to decode gives silence, and so does one whose main data begins before the
// bytes the reservoir holds. Such a frame still feeds the reservoir and the filterbanks, so the
// frames after it carry on from the right state.
package layer3
