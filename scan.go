// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: Apache-2.0

package mp3

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"

	"github.com/nicholas-fedor/mp3-decoder/container"
	"github.com/nicholas-fedor/mp3-decoder/frame"
)

// scanner finds the frames of a stream in its bytes.
//
// It steps over the tags a stream may carry, and passes over damage and junk to the next frame
// that the header after it confirms. Its first frame fixes what the stream's frames must keep. It
// numbers the audio frames it finds from 0, and indexes where it found them.
type scanner struct {
	// index holds where the search for the frames started.
	index frameIndex
	// source buffers the stream.
	source source
	// tag is the stream's Xing, Info or VBRI tag, or the zero value when its first frame holds none.
	tag container.Info
	// first is the header of the stream's first frame.
	first frame.Header
	// track is the first header with the bitrate of the last frame found, which sizes the next one.
	track frame.Header
	// smallest is the first header with the lowest bitrate of the free-format frames found.
	smallest frame.Header
	// frames is the number of the next frame.
	frames int64
	// found is the number of frames found so far, which a seek back does not lower.
	found int64
	// resyncing reports whether bytes before the next frame were passed over as damage or junk. It
	// stays set when a read error stops the search for that frame, so the search can carry on.
	resyncing bool
}

// countFrames returns the number of audio frames that a file holds.
//
// The frame count of the file's tag gives it, when the tag's byte count is the size of the audio
// from the tag frame on and the audio has room for the frames. Otherwise a walk over the frames
// counts them, which reads the whole file. The scanner must stand at the first audio frame, and
// ends there.
//
// Parameters:
//   - ctx: cancels the walk.
//
// Returns:
//   - int64: the number of frames.
//   - error: a read or seek error, or the context's error.
func (s *scanner) countFrames(ctx context.Context) (int64, error) {
	tagged, audio := s.tag.Frames, s.source.end-s.source.passed

	sized := s.tag.Bytes == int64(s.first.Size())+audio
	if tagged > 0 && sized && tagged*int64(s.first.MinSize()) <= audio {
		return tagged, nil
	}

	err := s.seek(ctx, math.MaxInt64)
	if err != nil {
		return 0, err
	}

	walked := s.frames

	err = s.seek(ctx, 0)
	if err != nil {
		return 0, err
	}

	return walked, nil
}

// frame moves past the next frame of the stream and returns it.
//
// A last frame that the stream ends inside is returned with the bytes it holds, when it holds
// everything before its audio data. A whole frame is returned even when it is too small for that.
//
// Parameters:
//   - ctx: cancels the reading.
//
// Returns:
//   - frame.Header: the frame's header, with the bitrate of a free-format stream.
//   - []byte: the frame's bytes from its header on, valid until the next call.
//   - bool: whether bytes before the frame were passed over as damage or junk.
//   - error: [io.EOF] at the end of the stream, a read error, or the context's error. After either of
//     the last two, the next call carries on from where this one stopped.
func (s *scanner) frame(ctx context.Context) (frame.Header, []byte, bool, error) {
	s.index.add(s.frames, searchStart{offset: s.source.passed, bitrate: s.track.Bitrate})

	head, err := s.nextFrame(ctx)
	if err != nil {
		return frame.Header{}, nil, false, err
	}

	if head.Free {
		head.Bitrate, err = s.measure(ctx)
		if err != nil {
			return frame.Header{}, nil, false, err
		}

		s.track.Bitrate = head.Bitrate
		s.smallest.Bitrate = min(s.smallest.Bitrate, head.Bitrate)
	}

	size := head.Size()

	err = s.source.ensure(ctx, size)
	if err != nil {
		return frame.Header{}, nil, false, err
	}

	data := s.source.bytes()

	data = data[:min(len(data), size)]

	// Only a frame cut short ends the stream. A whole free-format frame can be too small to reach its
	// audio data too.
	if len(data) < size && len(data) < head.DataAt() {
		return frame.Header{}, nil, false, io.EOF
	}

	s.source.consume(len(data))

	s.frames++

	s.found = max(s.found, s.frames)

	resynced := s.resyncing

	s.resyncing = false

	return head, data, resynced, nil
}

// measure finds the stream's bitrate at its position, and reads until it is final or the stream ends.
//
// Parameters:
//   - ctx: cancels the reading.
//
// Returns:
//   - int: the bitrate in bit/s.
//   - error: a read error, or the context's error.
func (s *scanner) measure(ctx context.Context) (int, error) {
	// Two frames and a header are enough unless the size changes. The room for more headers covers padding.
	wanted := 2 * (s.track.Size() + 2*frame.HeaderSize) //nolint:mnd // The frame and the one after it.

	for {
		err := s.source.ensure(ctx, wanted)
		if err != nil {
			return 0, err
		}

		bitrate, final := s.track.StreamBitrate(s.source.bytes())
		if final || s.source.ended {
			return bitrate, nil
		}

		wanted = min(len(s.source.bytes())+readSize, frame.StreamHeadSize)
	}
}

// nextFrame moves to the next frame of the stream and returns its header.
//
// It steps over the tags a stream may carry between its frames. Any other bytes that are not a
// frame of the stream are damage or junk, and a resync passes over them.
//
// Parameters:
//   - ctx: cancels the reading.
//
// Returns:
//   - frame.Header: the frame's header.
//   - error: [io.EOF] at the end of the stream, a read error, or the context's error.
func (s *scanner) nextFrame(ctx context.Context) (frame.Header, error) {
	for !s.resyncing {
		err := s.source.ensure(ctx, frame.HeaderSize)
		if err != nil {
			return frame.Header{}, err
		}

		head, ok := frame.Parse(s.source.bytes())
		if ok && s.first.SameStream(head) {
			return head, nil
		}

		stepped, err := s.skipTag(ctx)
		if err != nil {
			return frame.Header{}, err
		}

		s.resyncing = !stepped
	}

	return s.resync(ctx)
}

// open moves past the tags at the start of the stream to its first confirmed frame, and past that
// frame too when it holds a Xing, Info or VBRI tag, which it keeps.
//
// Parameters:
//   - ctx: cancels the reading.
//
// Returns:
//   - error: [ErrNoFrames], a read error, or the context's error.
func (s *scanner) open(ctx context.Context) error {
	for stepped := true; stepped; {
		var err error

		stepped, err = s.skipTag(ctx)
		if err != nil {
			return err
		}
	}

	head, err := s.scan(ctx)

	switch {
	case errors.Is(err, io.EOF):
		return ErrNoFrames
	case err != nil:
		return err
	default:
	}

	head.Bitrate, err = s.measure(ctx)
	if err != nil {
		return err
	}

	s.first, s.track, s.smallest = head, head, head

	// A header was found one frame size after another, so the first frame's bytes are all buffered.
	info, ok := container.ParseInfo(s.first, s.source.bytes()[:s.first.Size()])
	if ok {
		s.tag = info
		s.source.consume(s.first.Size())
	}

	return nil
}

// preroll moves to where decoding must start for a file's frame to decode as in the whole stream.
//
// Parameters:
//   - ctx: cancels the seek.
//   - target: the frame's number.
//
// Returns:
//   - error: a read or seek error, or the context's error.
func (s *scanner) preroll(ctx context.Context, target int64) error {
	if s.first.Free && target > s.found {
		// A track not found yet may hold smaller frames, and then more of them must be decoded.
		err := s.seek(ctx, target)
		if err != nil {
			return err
		}
	}

	return s.seek(ctx, max(target-int64(s.smallest.Preroll()), 0))
}

// resync passes over bytes that are not a frame of the stream, to the next frame a header confirms.
//
// The stream ends where a confirmed frame of another stream starts.
//
// Parameters:
//   - ctx: cancels the reading.
//
// Returns:
//   - frame.Header: the frame's header.
//   - error: [io.EOF] at the end of the stream, a read error, or the context's error.
func (s *scanner) resync(ctx context.Context) (frame.Header, error) {
	head, err := s.scan(ctx)

	switch {
	case err != nil:
		return frame.Header{}, err
	case !s.first.SameStream(head):
		return frame.Header{}, io.EOF
	default:
		return head, nil
	}
}

// scan searches for the next frame that the header after it confirms and stops at it.
//
// After the first frame, a free-format frame is expected to have the size of the one before it.
//
// When the bytes buffered end before confirming a frame, the search reads more. When the stream has
// ended, the frame is measured as the first one is. The search moves past its header when that does
// not confirm it either.
//
// Parameters:
//   - ctx: cancels the reading.
//
// Returns:
//   - frame.Header: the frame's header, which holds a bitrate even in free format.
//   - error: [io.EOF] when the stream ends before a frame is found, a read error, or the context's
//     error.
func (s *scanner) scan(ctx context.Context) (frame.Header, error) {
	for {
		at, head, ok := s.track.FindNext(s.source.bytes(), nil)
		s.source.consume(at)

		switch {
		case ok:
			return head, nil
		case !s.source.ended:
			err := s.source.ensure(ctx, len(s.source.bytes())+readSize)
			if err != nil {
				return frame.Header{}, err
			}
		case len(s.source.bytes()) >= frame.HeaderSize:
			// Damage in the first frames can give the stream too large a size, which reaches past the last frames.
			at, head, ok = frame.Find(s.source.bytes(), nil)
			if ok && at == 0 {
				return head, nil
			}

			s.source.consume(1)
		default:
			return frame.Header{}, io.EOF
		}
	}
}

// seek moves to a frame of a file, or to the end of the stream when it holds fewer frames.
//
// It starts from the last indexed frame at or before the one wanted, unless the stream already
// stands between them. It then moves past the frames up to the one wanted. A context canceled before
// the seek leaves the scanner where it stands.
//
// Parameters:
//   - ctx: cancels the seek.
//   - target: the frame's number.
//
// Returns:
//   - error: a read or seek error, or the context's error.
func (s *scanner) seek(ctx context.Context, target int64) error {
	err := ctx.Err()
	if err != nil {
		return fmt.Errorf("seek frame: %w", err)
	}

	from, start, ok := s.index.before(target)
	if ok && (target < s.frames || from > s.frames) {
		err = s.source.seek(start.offset)
		if err != nil {
			return err
		}

		s.frames, s.track.Bitrate, s.resyncing = from, start.bitrate, false
	}

	for s.frames < target {
		_, _, _, err = s.frame(ctx)

		switch {
		case errors.Is(err, io.EOF):
			return nil
		case err != nil:
			return err
		default:
		}
	}

	return nil
}

// skipTag moves past a tag that starts at the stream's position.
//
// A damaged tag that claims more bytes than the file holds is left in place.
//
// Parameters:
//   - ctx: cancels the reading.
//
// Returns:
//   - bool: whether it moved past a tag.
//   - error: a read error, or the context's error.
func (s *scanner) skipTag(ctx context.Context) (bool, error) {
	err := s.source.ensure(ctx, container.TagHeadSize)
	if err != nil {
		return false, err
	}

	size := container.TagSize(s.source.bytes())
	if size == 0 || !s.source.holds(size) {
		return false, nil
	}

	s.source.discard(size)

	return true, nil
}
