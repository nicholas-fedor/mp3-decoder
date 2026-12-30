// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: Apache-2.0

package frame

import "encoding/binary"

// Version is an MPEG audio version.
type Version uint8

// Layer is an MPEG audio layer.
type Layer uint8

// Mode is a channel mode.
type Mode uint8

// Header is a parsed frame header.
type Header struct {
	// SampleRate is the sampling frequency in Hz.
	SampleRate int
	// Bitrate is the bitrate in bit/s, or 0 for a free-format header that Find has not measured.
	Bitrate int
	// Version is the MPEG version.
	Version Version
	// Layer is the layer.
	Layer Layer
	// Mode is the channel mode.
	Mode Mode
	// Extension is the mode extension of a joint stereo frame.
	Extension uint8
	// Free reports whether the stream is free format, whose bitrate the header does not give.
	Free bool
	// Padding reports whether the frame holds one extra slot.
	Padding bool
	// Protected reports whether a CRC follows the header.
	Protected bool
}

// MPEG versions.
const (
	// MPEG1 is MPEG-1 audio.
	MPEG1 Version = iota + 1
	// MPEG2 is MPEG-2 audio at the lower sampling frequencies.
	MPEG2
	// MPEG25 is MPEG-2.5 audio, at half the sampling frequencies of MPEG-2.
	MPEG25
)

// Layers.
const (
	// Layer1 is Layer I.
	Layer1 Layer = iota + 1
	// Layer2 is Layer II.
	Layer2
	// Layer3 is Layer III.
	Layer3
)

// Channel modes.
const (
	// Stereo is two independent channels.
	Stereo Mode = iota + 1
	// JointStereo is two channels coded together.
	JointStereo
	// DualChannel is two separate programs.
	DualChannel
	// Mono is one channel.
	Mono
)

// Sizes of the parts that open a frame.
const (
	// HeaderSize is the size of a frame header in bytes.
	HeaderSize = 4
	// crcSize is the size of the CRC that follows a protected header in bytes.
	crcSize = 2
)

// MaxSize is the size in bytes of the largest frame.
//
// Only a free-format frame reaches it. The largest frame at a fixed bitrate holds 2881 bytes.
const MaxSize = 3460

// MaxMainDataBegin is the furthest back a Layer III frame's main data may begin, in bytes, which
// is the largest 9-bit main_data_begin of MPEG-1.
const MaxMainDataBegin = 1<<9 - 1

// MaxSamples is the most samples a frame holds for each channel, those of a Layer II frame or an
// MPEG-1 Layer III frame.
const MaxSamples = 1152

// Header fields, as shifts of the 32-bit header.
const (
	// syncShift is the shift of the 11-bit sync word.
	syncShift = 21
	// versionShift is the shift of the two version bits.
	versionShift = 19
	// layerShift is the shift of the layer.
	layerShift = 17
	// protectionShift is the shift of the protection bit.
	protectionShift = 16
	// bitrateShift is the shift of the bitrate index.
	bitrateShift = 12
	// rateShift is the shift of the sampling frequency index.
	rateShift = 10
	// paddingShift is the shift of the padding bit.
	paddingShift = 9
	// modeShift is the shift of the mode.
	modeShift = 6
	// extensionShift is the shift of the mode extension.
	extensionShift = 4
)

// Header field values.
const (
	// syncWord is the sync word.
	syncWord = 0x7ff
	// syncByte is the first byte of every header, which holds the first 8 of the sync word's 11 bits.
	syncByte = syncWord >> 3
	// twoBits masks a two-bit field.
	twoBits = 0x3
	// fourBits masks a four-bit field.
	fourBits = 0xf
	// rateReserved is the reserved sampling frequency index.
	rateReserved = 3
	// bitrateForbidden is the forbidden bitrate index.
	bitrateForbidden = 15
)

// Frame lengths.
const (
	// layer1Samples is the number of samples in a Layer I frame.
	layer1Samples = 384
	// shortSamples is the number of samples in an MPEG-2 or MPEG-2.5 Layer III frame.
	shortSamples = 576
	// layer1Slot is the size of a Layer I slot in bytes.
	layer1Slot = 4
	// bitsPerByte is the number of bits in a byte.
	bitsPerByte = 8
	// stereoChannels is the number of channels in every mode but mono.
	stereoChannels = 2
	// lsfMainDataBegin is the furthest back a Layer III frame's main data may begin at the lower
	// sampling frequencies, in bytes, which is the largest 8-bit main_data_begin.
	lsfMainDataBegin = 1<<8 - 1
	// carriedGranules is how many granules before a granule the filterbanks carry samples from.
	carriedGranules = 2
	// subbands is the number of polyphase subbands, and the number of samples in each set of
	// subband samples.
	subbands = 32
	// carriedSets is how many sets of subband samples before a set the synthesis filterbank carries
	// samples from.
	carriedSets = 15
)

// Layer III side information sizes in bytes.
const (
	// sideMPEG1Mono is the side information size of a mono MPEG-1 frame.
	sideMPEG1Mono = 17
	// sideMPEG1Stereo is the side information size of a two-channel MPEG-1 frame.
	sideMPEG1Stereo = 32
	// sideLSFMono is the side information size of a mono MPEG-2 or MPEG-2.5 frame.
	sideLSFMono = 9
	// sideLSFStereo is the side information size of a two-channel MPEG-2 or MPEG-2.5 frame.
	sideLSFStereo = 17
)

// Parse parses the frame header at the start of head.
//
// It rejects only reserved and forbidden field values. A header alone does not prove a frame, since
// audio data can hold a sync word by chance.
//
// Parameters:
//   - head: the bytes, of which the first four are read.
//
// Returns:
//   - Header: the header.
//   - bool: false when head does not start with a valid header.
func Parse(head []byte) (Header, bool) {
	var none Header

	if len(head) < HeaderSize {
		return none, false
	}

	word := binary.BigEndian.Uint32(head)
	version := versions[word>>versionShift&twoBits]
	layer := layers[word>>layerShift&twoBits]
	index := word >> bitrateShift & fourBits
	rate := word >> rateShift & twoBits

	if word>>syncShift != syncWord || version == 0 || layer == 0 {
		return none, false
	}

	if index == bitrateForbidden || rate == rateReserved {
		return none, false
	}

	return Header{
		SampleRate: sampleRates[version][rate],
		Bitrate:    bitrate(version, layer, index),
		Version:    version,
		Layer:      layer,
		Mode:       modes[word>>modeShift&twoBits],
		Extension:  uint8(word >> extensionShift & twoBits),
		Free:       index == 0,
		Padding:    word>>paddingShift&1 == 1,
		Protected:  word>>protectionShift&1 == 0,
	}, true
}

// Channels returns the number of channels.
//
// Returns:
//   - int: 1 for mono, 2 otherwise.
func (h Header) Channels() int {
	if h.Mode == Mono {
		return 1
	}

	return stereoChannels
}

// DataAt returns the offset from the frame's start of the data after the header, the CRC and the
// Layer III side information.
//
// A free-format frame can end before that offset.
//
// Returns:
//   - int: the offset.
func (h Header) DataAt() int {
	at := HeaderSize + h.SideInfoSize()
	if h.Protected {
		at += crcSize
	}

	return at
}

// MinSize returns the size of the smallest frame that the header's stream can hold.
//
// The frames of a stream may change their bitrate, so the smallest is a frame at the lowest bitrate
// of its version and layer, with no padding. A free-format header gives the size of its own
// track's frames.
//
// Returns:
//   - int: the size in bytes, header included, or 0 when the bitrate of a free-format stream is
//     unknown.
func (h Header) MinSize() int {
	smallest := h

	smallest.Padding = false

	if !h.Free {
		smallest.Bitrate = bitrate(h.Version, h.Layer, 1)
	}

	return smallest.Size()
}

// Preroll returns how many frames before a frame decoding must start for that frame to decode as
// it does in the whole stream.
//
// The synthesis filterbank carries each set of 32 subband samples into the output of the next 15,
// so in Layers I and II the frames decoded first must hold those 15 sets. That takes 2 frames in
// Layer I and 1 in Layer II.
//
// In Layer III a frame's main data may begin up to 511 bytes back in MPEG-1 and 255 bytes back
// otherwise, so the frames decoded first must fill the bit reservoir that far, even when they are
// the smallest frames the stream could hold. The filterbanks carry samples of each granule into
// the next two, so the two granules before the frame must also decode from their own main data.
//
// The count can fall short when one of the frames decoded first fails to decode, or when free-format
// frames hold no main data. In a stream of several free-format tracks, take the count from the track
// with the smallest frames. For a free-format header that [Find] has not measured, it assumes
// that each frame holds 1 byte of main data, so it can be far larger than needed.
//
// Returns:
//   - int: the number of frames.
func (h Header) Preroll() int {
	if h.Layer != Layer3 {
		sets := h.Samples() / subbands

		return (carriedSets + sets - 1) / sets
	}

	reach := lsfMainDataBegin
	if h.Version == MPEG1 {
		reach = MaxMainDataBegin
	}

	data := max(h.minDataSize(), 1)
	granules := h.Samples() / shortSamples

	return (reach+data-1)/data + (carriedGranules+granules-1)/granules
}

// SameStream reports whether two headers can belong to the same stream.
//
// A stream keeps its version, layer and sampling frequency, and a free-format stream stays free
// format. Its bitrate, padding and mode can change from frame to frame.
//
// Parameters:
//   - other: the other header.
//
// Returns:
//   - bool: whether the headers can belong to the same stream.
func (h Header) SameStream(other Header) bool {
	return h.Version == other.Version && h.Layer == other.Layer && h.SampleRate == other.SampleRate &&
		h.Free == other.Free
}

// Samples returns the number of samples per channel in the frame.
//
// Returns:
//   - int: 384 for Layer I, 576 for MPEG-2 and MPEG-2.5 Layer III, 1152 otherwise.
func (h Header) Samples() int {
	switch {
	case h.Layer == Layer1:
		return layer1Samples
	case h.Layer == Layer3 && h.Version != MPEG1:
		return shortSamples
	default:
		return MaxSamples
	}
}

// SideInfoSize returns the size of the Layer III side information.
//
// Returns:
//   - int: the size in bytes, or 0 for Layers I and II.
func (h Header) SideInfoSize() int {
	switch {
	case h.Layer != Layer3:
		return 0
	case h.Version == MPEG1 && h.Mode == Mono:
		return sideMPEG1Mono
	case h.Version == MPEG1:
		return sideMPEG1Stereo
	case h.Mode == Mono:
		return sideLSFMono
	default:
		return sideLSFStereo
	}
}

// Size returns the size of the frame, header included.
//
// A free-format header gives no size until Find measures its bitrate.
//
// Returns:
//   - int: the size in bytes, or 0 when the bitrate is unknown.
func (h Header) Size() int {
	if h.Bitrate == 0 {
		return 0
	}

	return h.Samples()*h.Bitrate/(bitsPerByte*h.slot()*h.SampleRate)*h.slot() + h.padding()
}

// minDataSize returns the fewest bytes after the side information that a frame of the header's
// stream holds.
//
// The frames of a stream may change their mode and whether a CRC follows the header, so the
// smallest frame is taken to hold a CRC and the side information of two channels.
//
// Returns:
//   - int: the size in bytes, or 0 when the smallest frame holds nothing after its side
//     information or the bitrate of a free-format stream is unknown.
func (h Header) minDataSize() int {
	widest := h

	widest.Mode, widest.Protected = Stereo, true

	return max(h.MinSize()-widest.DataAt(), 0)
}

// padding returns the size of the frame's padding.
//
// Returns:
//   - int: the size in bytes, which is one slot or 0.
func (h Header) padding() int {
	if h.Padding {
		return h.slot()
	}

	return 0
}

// slot returns the size of one slot.
//
// Returns:
//   - int: the size in bytes, 4 for Layer I and 1 otherwise.
func (h Header) slot() int {
	if h.Layer == Layer1 {
		return layer1Slot
	}

	return 1
}
