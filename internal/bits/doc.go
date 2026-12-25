// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: Apache-2.0

// Package bits reads MPEG audio bitstreams bit by bit.
//
// A [Reader] reads up to 32 bits at a time, most significant bit first. A [Window] holds at least its
// next 57 bits, so a caller can take several fields from one load. Reads past the end of its bytes
// give zeros, so the decoders bound their reads by position rather than checking each one.
package bits
