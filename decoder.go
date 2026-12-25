// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: Apache-2.0

package mp3

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/nicholas-fedor/mp3-decoder/frame"
	"github.com/nicholas-fedor/mp3-decoder/internal/layer12"
	"github.com/nicholas-fedor/mp3-decoder/internal/layer3"
)

// Decoder decodes an MPEG audio stream into PCM samples.
//
// A Decoder is not safe for concurrent use. Decoders with separate sources can be used at the same time.
type Decoder struct {
	// pending holds the samples of pcm that Read has not handed out.
	pending [][2]float64
	// scanner finds the stream's frames.
	scanner scanner
	// layer12 decodes the frames of a Layer I or Layer II stream.
	layer12 layer12.Decoder
	// layer3 decodes the frames of a Layer III stream.
	layer3 layer3.Decoder
	// pcm holds the samples of the frame decoded last.
	pcm [frame.MaxSamples][2]float64
	// stats counts what decoding has met.
	stats Stats
	// padding holds the samples the encoder added, which are left out.
	padding encoderPadding
	// length is the number of samples the stream decodes to, when known.
	length int64
	// cut holds a last frame that the stream ends inside, with zeros for the bytes it lacks.
	cut [frame.MaxSize]byte
	// known reports whether length is known.
	known bool
}

// Info describes a stream, as its first frame gives it.
type Info struct {
	// SampleRate is the sampling frequency in Hz.
	SampleRate int
	// Channels is the number of channels, 1 or 2. Read gives each sample of a mono stream to both
	// channels.
	Channels int
}

// Stats counts what decoding a stream has met.
//
// Damage never ends a stream. Each count says how often decoding carried on past one kind of it.
type Stats struct {
	// Frames is the number of frames decoded.
	Frames int64
	// Resyncs is the number of times bytes that are not a frame of the stream were passed over.
	Resyncs int64
	// CRCMismatches is the number of frames whose CRC does not match. They are decoded all the same.
	CRCMismatches int64
	// Underflows is the number of frames whose main data began before the bytes the decoder held,
	// which give silence.
	Underflows int64
	// Undecodable is the number of frames that hold a value no encoder writes or are too small for
	// their side information, which give silence.
	Undecodable int64
}

// ErrNoFrames is returned for a stream in which no frame is found.
var ErrNoFrames = errors.New("mp3: no frames found")

// Errors from seeking.
var (
	// ErrNotSeekable is returned for a seek on a stream that [OpenStream] opened.
	ErrNotSeekable = errors.New("mp3: only a file from Open can seek")
	// ErrOutOfRange is returned for a seek to a sample outside the stream.
	ErrOutOfRange = errors.New("mp3: sample outside the stream")
)

// Open opens a file for decoding from its start, and finds the number of samples it decodes to.
//
// It finds the audio as [OpenStream] does, and decodes only the bytes before the ID3v1, APEv2 and
// Lyrics3 tags at the end. The stream's tag frame gives the length, when its byte count matches the
// audio and the audio has room for the frames it counts. Otherwise a walk over the frame headers
// counts the frames, which reads the whole file. The decoder does not close src.
//
// A tag that claims more bytes than the file holds is passed over as damage. So is an APEv2 footer
// that claims bytes its tag does not hold. An APEv2 tag that starts before the last 64 KiB is read
// whole, which takes up to about 16 MiB of memory while the file opens.
//
// Parameters:
//   - ctx: cancels the opening.
//   - src: the file.
//
// Returns:
//   - *Decoder: the decoder, at the first frame.
//   - error: [ErrNoFrames], a read or seek error, or the context's error.
func Open(ctx context.Context, src io.ReadSeeker) (*Decoder, error) {
	decoder := new(Decoder)
	stream := &decoder.scanner

	err := stream.source.openFile(ctx, src)
	if err != nil {
		return nil, err
	}

	err = decoder.start(ctx)
	if err != nil {
		return nil, err
	}

	frames, err := stream.countFrames(ctx)
	if err != nil {
		return nil, err
	}

	decoder.length, decoder.known = decoder.padding.kept(frames*int64(stream.first.Samples())), true

	return decoder, nil
}

// OpenStream opens a stream for decoding from its start.
//
// It moves past the ID3v2, ID3v1 and APEv2 tags at the start, then searches for the first frame
// that the header after it confirms. A Xing or Info tag frame that opens the stream holds no audio
// and is skipped. When its LAME extension gives the encoder delay and padding, the samples the
// encoder added are left out, as Read describes. The decoder does not close src.
//
// A free-format header gives no frame size. Opening such a stream reads its first 10 frames or more to
// find it, up to about 35 KiB.
//
// A tag that claims more bytes than the stream holds ends the stream.
//
// The context is checked before and after each read of src, so it cannot stop a read that blocks.
// The read error wraps [io.ErrNoProgress] when 100 reads in a row give neither bytes nor an error.
//
// Parameters:
//   - ctx: cancels the opening.
//   - src: the stream.
//
// Returns:
//   - *Decoder: the decoder, at the first frame.
//   - error: [ErrNoFrames], a read error, or the context's error.
func OpenStream(ctx context.Context, src io.Reader) (*Decoder, error) {
	decoder := new(Decoder)

	decoder.scanner.source.reader = src

	err := decoder.start(ctx)
	if err != nil {
		return nil, err
	}

	return decoder, nil
}

// Info returns what the stream's first frame says of it.
//
// Returns:
//   - Info: the sampling frequency and the number of channels.
func (d *Decoder) Info() Info {
	return Info{SampleRate: d.scanner.first.SampleRate, Channels: d.scanner.first.Channels()}
}

// Len returns the number of samples the stream decodes to.
//
// Only [Open] finds it.
//
// Returns:
//   - int64: the number of samples, from the first kept.
//   - bool: whether the number is known.
func (d *Decoder) Len() (int64, bool) {
	return d.length, d.known
}

// Position returns the number of the sample that Read gives next, from 0 for the first kept.
//
// Returns:
//   - int64: the sample's number.
func (d *Decoder) Position() int64 {
	return d.padding.kept(d.scanner.frames*int64(d.scanner.first.Samples())) - int64(len(d.pending))
}

// Read decodes the next samples into dst.
//
// ID3v2, ID3v1 and APEv2 tags between frames are stepped over. Other bytes that are not a frame of
// the stream, such as damage or junk, are passed over to the next frame that the header after it
// confirms. A Layer III frame whose main data began before them gives silence. So does a frame
// that fails to decode, and every frame thus keeps its place. The stream ends where a frame of
// another stream starts, or where src ends. A last frame that src ends inside is decoded from the
// bytes it holds, with zeros for the rest, when it holds everything before its audio data. A mono
// stream gives each sample to both channels. The samples are not clipped.
//
// A free-format stream may hold tracks with frames of different sizes. To find where the size changes,
// Read first reads the two headers after each frame. After damage, or where the size may change, it
// reads up to about 35 KiB ahead. Whole frames that still wait for those bytes are not given when src
// fails for good.
//
// After a read error, the next Read carries on from where src does, with no sample lost. The error
// wraps [io.ErrNoProgress] when 100 reads of src in a row give neither bytes nor an error.
//
// When a Layer III stream's tag gives the encoder delay and padding, the samples the encoder added
// are left out. At the start these are the encoder delay and the 529 samples by which decoding
// delays the audio. At the end they are the padding, less those 529 samples, before the last frame the tag
// counts ends. The samples that remain are those the encoder took in.
//
// Parameters:
//   - dst: where the samples go, as left and right pairs.
//
// Returns:
//   - int: the number of samples decoded.
//   - error: [io.EOF] after the last sample, unwrapped, or a read error.
func (d *Decoder) Read(dst [][2]float64) (int, error) {
	decoded := 0

	for decoded < len(dst) {
		if len(d.pending) == 0 {
			err := d.decodeFrame(context.Background())

			switch {
			case errors.Is(err, io.EOF) && decoded > 0:
				return decoded, nil
			case err != nil:
				return decoded, err
			default:
			}
		}

		copied := copy(dst[decoded:], d.pending)

		d.pending = d.pending[copied:]

		decoded += copied
	}

	return decoded, nil
}

// Seek moves to a sample, so that Read gives it next.
//
// The samples Read gives from there are those a Read from the start gives, bit for bit. To restore
// the bit reservoir and the filterbanks, decoding starts some frames before the sample's frame. It
// starts 2 frames before in Layer I and 1 in Layer II. In Layer III it starts up to 10 frames
// before in MPEG-1 and up to 257 at the lowest bitrate of MPEG-2. An index of where the frames lie
// finds them. Reading the file fills it, and a seek past the frames indexed walks the frames in
// between. Seeking to the number of samples [Decoder.Len] gives moves to the end.
//
// The frames decoded first can restore too little when one of them fails to decode, or when
// free-format frames hold no main data. The samples Read gives can then differ from those of a
// decode from the start.
//
// An error from the file or the context can stop a seek partway. [Decoder.Position] then gives the
// sample it stopped at, and Read goes on from there. The first samples Read gives can differ from
// those of a decode from the start.
//
// Parameters:
//   - ctx: cancels the seek.
//   - sample: the sample's number, from 0 for the first kept.
//
// Returns:
//   - error: [ErrNotSeekable], [ErrOutOfRange], a read or seek error, or the context's error.
func (d *Decoder) Seek(ctx context.Context, sample int64) error {
	if d.scanner.source.file == nil {
		return ErrNotSeekable
	}

	if sample < 0 || sample > d.length {
		return fmt.Errorf("seek to sample %d of %d: %w", sample, d.length, ErrOutOfRange)
	}

	target := d.padding.locate(sample)
	samples := int64(d.scanner.first.Samples())
	stood, counted := d.scanner.frames, d.stats

	err := d.scanner.preroll(ctx, target/samples)
	if d.scanner.frames != stood {
		// The pending samples and the state belong to where the scanner stood, even if its seek failed.
		d.layer3.Reset()
		d.layer12.Reset()

		d.pending = nil
	}

	if err != nil {
		return err
	}

	for err = d.decodeFrame(ctx); err == nil && d.scanner.frames*samples <= target; err = d.decodeFrame(ctx) {
		// The frame decoded last does not hold the sample, so it is neither given nor counted.
		d.pending, d.stats = nil, counted
	}

	if errors.Is(err, io.EOF) {
		// A tag that counts more frames than the file holds can put the sample past the end.
		d.pending = nil

		return nil
	}

	if err != nil {
		return err
	}

	d.pending = d.pending[sample-d.Position():]

	return nil
}

// Stats returns the counts of what decoding has met since the stream was opened.
//
// The frames a seek decodes before its sample are not counted.
//
// Returns:
//   - Stats: the counts.
func (d *Decoder) Stats() Stats {
	return d.stats
}

// decodeFrame decodes the next frame into pcm and hands its samples to pending.
//
// Parameters:
//   - ctx: cancels the reading.
//
// Returns:
//   - error: [io.EOF] at the end of the stream, a read error, or the context's error.
func (d *Decoder) decodeFrame(ctx context.Context) error {
	head, data, resynced, err := d.scanner.frame(ctx)
	if err != nil {
		return err
	}

	d.stats.Frames++

	if resynced {
		d.stats.Resyncs++
		d.layer3.Resync()
	}

	if len(data) < head.Size() {
		// The stream ends inside the frame. Its audio data may still lie in the bytes it holds.
		cut := d.cut[:head.Size()]
		clear(cut[copy(cut, data):])

		data = cut
	}

	var intact bool

	whole := true

	if head.Layer == frame.Layer3 {
		intact, whole, err = d.layer3.Decode(d.pcm[:], head, data)
	} else {
		intact, err = d.layer12.Decode(d.pcm[:], head, data)
	}

	if !intact {
		d.stats.CRCMismatches++
	}

	switch {
	case err != nil:
		// The frame gives silence, so the frames after it keep their samples' numbers.
		clear(d.pcm[:head.Samples()])

		d.stats.Undecodable++
	case !whole:
		d.stats.Underflows++
	default:
	}

	from, to := d.padding.keep((d.scanner.frames-1)*int64(head.Samples()), head.Samples())

	d.pending = d.pcm[from:to]

	return nil
}

// start moves to the first frame of the source, and finds the samples the encoder added.
//
// Parameters:
//   - ctx: cancels the reading.
//
// Returns:
//   - error: [ErrNoFrames], a read error, or the context's error.
func (d *Decoder) start(ctx context.Context) error {
	err := d.scanner.open(ctx)
	if err != nil {
		return err
	}

	d.padding = paddingOf(d.scanner.tag, d.scanner.first)

	return nil
}
