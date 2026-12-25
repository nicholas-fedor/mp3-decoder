// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: Apache-2.0

package mp3

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/nicholas-fedor/mp3-decoder/container"
)

// source buffers the bytes of a stream that the decoder has read but not used.
type source struct {
	// reader is the stream.
	reader io.Reader
	// file is the file the stream is read from, or nil for a stream that cannot seek.
	file io.ReadSeeker
	// limit reads file up to where the stream ends, after a seek.
	limit io.LimitedReader
	// buffer holds the bytes read, of which those from at on are unused.
	buffer []byte
	// at is the first unused byte in buffer.
	at int
	// skip counts the bytes still to be read and moved past before any others are used.
	skip int
	// passed counts the bytes of the stream moved past.
	passed int64
	// end is where the stream ends in file.
	end int64
	// ended reports whether the reader has returned io.EOF.
	ended bool
}

// readSize is the fewest bytes one read asks for.
const readSize = 8192

// maxEmptyReads is the number of reads in a row that give neither bytes nor an error before reading
// fails.
const maxEmptyReads = 100

// tailSize is the most bytes at the end of a file searched for the tags after its audio.
const tailSize = 64 << 10

// bytes returns the unused bytes.
//
// Returns:
//   - []byte: the bytes, valid until the next call that reads or moves past bytes.
func (s *source) bytes() []byte {
	return s.buffer[s.at:]
}

// consume moves past a count of buffered bytes.
//
// Parameters:
//   - count: the bytes to move past, at most those buffered.
func (s *source) consume(count int) {
	s.at += count
	s.passed += int64(count)
}

// discard moves past a count of bytes, which may reach beyond the buffered ones.
//
// The next read moves past those not buffered yet, so a read error loses none of the count.
//
// Parameters:
//   - count: the bytes to move past.
func (s *source) discard(count int) {
	s.skip += count

	buffered := min(s.skip, len(s.buffer)-s.at)
	s.consume(buffered)

	s.skip -= buffered
}

// ensure reads until a count of unused bytes is buffered or the stream ends.
//
// Parameters:
//   - ctx: cancels the reading, checked on every call and after each read.
//   - count: the bytes wanted.
//
// Returns:
//   - error: a read error other than [io.EOF], the context's error, or [io.ErrNoProgress] after 100
//     reads in a row that give neither bytes nor an error.
func (s *source) ensure(ctx context.Context, count int) error {
	empty := 0

	for {
		// The check also runs when no read is needed, so a walk over frames already buffered stops too.
		err := ctx.Err()
		if err != nil {
			return fmt.Errorf("read stream: %w", err)
		}

		if len(s.bytes()) >= count || s.ended {
			return nil
		}

		read, err := s.fill(count)

		switch {
		case err != nil:
			return err
		case read > 0 || s.ended:
			empty = 0
		default:
			empty++
		}

		if empty == maxEmptyReads {
			return fmt.Errorf("read stream: %w", io.ErrNoProgress)
		}
	}
}

// fill drops the used bytes from the buffer, then makes one read into it.
//
// Parameters:
//   - count: the unused bytes wanted, more than those buffered. The read asks for the rest of them,
//     and for at least 8192 bytes.
//
// Returns:
//   - int: the number of bytes read.
//   - error: a read error other than [io.EOF].
func (s *source) fill(count int) (int, error) {
	unused := copy(s.buffer, s.bytes())

	s.buffer, s.at = s.buffer[:unused], 0

	asked := max(count-unused, readSize)
	if free := cap(s.buffer) - unused; free < asked {
		s.buffer = append(s.buffer[:cap(s.buffer)], make([]byte, asked-free)...)[:unused]
	}

	read, err := s.reader.Read(s.buffer[unused : unused+asked])

	s.buffer = s.buffer[:unused+read]

	// The bytes read may be ones still to be moved past.
	s.discard(0)

	switch {
	case errors.Is(err, io.EOF):
		s.ended = true
	case err != nil:
		return read, fmt.Errorf("read stream: %w", err)
	default:
	}

	return read, nil
}

// holds reports whether a file holds a count of bytes from the position on.
//
// It reports true for a stream that cannot seek, since its end is not known.
//
// Parameters:
//   - count: the bytes.
//
// Returns:
//   - bool: whether they end at or before the stream's end.
func (s *source) holds(count int) bool {
	return s.file == nil || int64(count) <= s.end-s.passed
}

// openFile makes a file the source and moves to its start.
//
// The stream then ends before the tags at the end of the file.
//
// Parameters:
//   - ctx: cancels the reading.
//   - file: the file.
//
// Returns:
//   - error: a read or seek error, or the context's error.
func (s *source) openFile(ctx context.Context, file io.ReadSeeker) error {
	end, err := audioEnd(ctx, file)
	if err != nil {
		return err
	}

	s.file, s.end = file, end

	return s.seek(0)
}

// seek moves to a position in the file, emptying the buffer.
//
// Parameters:
//   - offset: the position, at most where the stream ends.
//
// Returns:
//   - error: a seek error.
func (s *source) seek(offset int64) error {
	_, err := s.file.Seek(offset, io.SeekStart)
	if err != nil {
		return fmt.Errorf("seek stream: %w", err)
	}

	if s.limit.R == nil {
		// Go allocates now and then when it converts the file, so that happens only once.
		s.limit.R = s.file
	}

	s.limit.N = s.end - offset
	s.reader = &s.limit
	s.buffer, s.at, s.skip, s.passed, s.ended = s.buffer[:0], 0, 0, offset, false

	return nil
}

// audioEnd returns where the audio of a file ends, before the tags after it.
//
// A damaged APEv2 footer can claim bytes that are not its tag's. The audio is then taken to run to
// the footer's end or, when the footer claims more than the file, to the file's end. It also runs to
// the file's end when reading what a footer claims uncovers a claim to still more bytes.
//
// Parameters:
//   - ctx: cancels the reading.
//   - src: the file.
//
// Returns:
//   - int64: the size of the file, less that of the tags at its end.
//   - error: a read or seek error, or the context's error.
func audioEnd(ctx context.Context, src io.ReadSeeker) (int64, error) {
	size, err := src.Seek(0, io.SeekEnd)
	if err != nil {
		return 0, fmt.Errorf("seek stream: %w", err)
	}

	searched := min(size, tailSize)

	tail := new(source)

	// The source ends at the size taken, which keeps out what a growing file gains after that.
	tail.file, tail.end = src, size

	for {
		err = tail.seek(size - searched)
		if err != nil {
			return 0, err
		}

		err = tail.ensure(ctx, int(searched))
		if err != nil {
			return 0, err
		}

		tags := int64(container.TrailerSize(tail.bytes()))

		switch {
		case tags <= searched:
			return size - tags, nil
		case tags > size || searched > tailSize:
			// A tag that is read whole claims nothing more. A crafted file could claim a little more after
			// each read, so there is no third one.
			return size, nil
		default:
			// The size is only a footer's claim until all of the tag is read.
			searched = tags
		}
	}
}
