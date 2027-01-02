<!-- markdownlint-disable MD024 -->
# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Chores

- Update peter-evans/create-pull-request action to v8.1.7 by @renovate[bot] in [#144](https://github.com/nicholas-fedor/mp3-decoder/pull/144)
- Update the copyright year to 2027 by @nicholas-fedor in [#142](https://github.com/nicholas-fedor/mp3-decoder/pull/142)
- Update peter-evans/create-pull-request action to v8.1.6 by @renovate[bot] in [#140](https://github.com/nicholas-fedor/mp3-decoder/pull/140)

## [0.3.1] - 2026-12-30

### Changed

- Look for each free-format header once by @nicholas-fedor in [#130](https://github.com/nicholas-fedor/mp3-decoder/pull/130)

### Chores

- Require arm64 tests in task test:fma by @nicholas-fedor in [#138](https://github.com/nicholas-fedor/mp3-decoder/pull/138)
- Remove an unused fuzz rule from .gitignore by @nicholas-fedor in [#136](https://github.com/nicholas-fedor/mp3-decoder/pull/136)
- Update zizmorcore/zizmor-action action to v0.10.0 by @renovate[bot] in [#122](https://github.com/nicholas-fedor/mp3-decoder/pull/122)
- Update peter-evans/create-pull-request action to v8.1.5 by @renovate[bot] in [#118](https://github.com/nicholas-fedor/mp3-decoder/pull/118)
- Update nicholas-fedor/actionlint-action action to v1.0.21 by @renovate[bot] in [#116](https://github.com/nicholas-fedor/mp3-decoder/pull/116)
- Update nicholas-fedor/govulncheck-action action to v1.1.4 by @renovate[bot] in [#114](https://github.com/nicholas-fedor/mp3-decoder/pull/114)

### Fixed

- Keep the main data of frames that fail to decode by @nicholas-fedor in [#126](https://github.com/nicholas-fedor/mp3-decoder/pull/126)

### Tests

- Make the fixtures and references reproducible by @nicholas-fedor in [#134](https://github.com/nicholas-fedor/mp3-decoder/pull/134)
- Name the cases of looping tests by @nicholas-fedor in [#132](https://github.com/nicholas-fedor/mp3-decoder/pull/132)
- Check the side information of undecodable frames by @nicholas-fedor in [#128](https://github.com/nicholas-fedor/mp3-decoder/pull/128)
- Decode frames that no conformance stream holds by @nicholas-fedor in [#124](https://github.com/nicholas-fedor/mp3-decoder/pull/124)
- Decode MPEG-2.5 frames in Layers I and II by @nicholas-fedor in [#120](https://github.com/nicholas-fedor/mp3-decoder/pull/120)

## [0.3.0] - 2026-12-26

### Changed

- Publish a GitHub release for each tag by @nicholas-fedor in [#112](https://github.com/nicholas-fedor/mp3-decoder/pull/112)
- Say that a Decoder is not safe for concurrent use by @nicholas-fedor in [#104](https://github.com/nicholas-fedor/mp3-decoder/pull/104)
- Decode each Huffman code from one load of the bitstream by @nicholas-fedor in [#100](https://github.com/nicholas-fedor/mp3-decoder/pull/100)
- Search only bytes that can start a header by @nicholas-fedor in [#96](https://github.com/nicholas-fedor/mp3-decoder/pull/96)
- Run the missing static checks on pull requests by @nicholas-fedor in [#84](https://github.com/nicholas-fedor/mp3-decoder/pull/84)
- Correct doc comments and design notes by @nicholas-fedor in [#82](https://github.com/nicholas-fedor/mp3-decoder/pull/82)
- Decode the signs of Layer III values without branches by @nicholas-fedor in [#76](https://github.com/nicholas-fedor/mp3-decoder/pull/76)
- Scan for gosec findings with the lint config by @nicholas-fedor in [#26](https://github.com/nicholas-fedor/mp3-decoder/pull/26)

### Chores

- Enforce the import and formatting rules in the lint config by @nicholas-fedor in [#80](https://github.com/nicholas-fedor/mp3-decoder/pull/80)
- Keep task fuzz from stalling while it shrinks inputs by @nicholas-fedor in [#78](https://github.com/nicholas-fedor/mp3-decoder/pull/78)
- Update codecov/codecov-action action to v7.2.0 by @renovate[bot] in [#72](https://github.com/nicholas-fedor/mp3-decoder/pull/72)
- Resolve golangci-lint findings by @nicholas-fedor in [#54](https://github.com/nicholas-fedor/mp3-decoder/pull/54)
- Update nicholas-fedor/go-proxy-pull-action action to v1.1.53 by @renovate[bot] in [#52](https://github.com/nicholas-fedor/mp3-decoder/pull/52)
- Update nicholas-fedor/actionlint-action action to v1.0.20 by @renovate[bot] in [#51](https://github.com/nicholas-fedor/mp3-decoder/pull/51)
- Update golangci/golangci-lint-action action to v10 by @renovate[bot] in [#49](https://github.com/nicholas-fedor/mp3-decoder/pull/49)
- Update step-security/harden-runner action to v2.24.1 by @renovate[bot] in [#47](https://github.com/nicholas-fedor/mp3-decoder/pull/47)
- Update nicholas-fedor/govulncheck-action action to v1.1.3 by @renovate[bot] in [#45](https://github.com/nicholas-fedor/mp3-decoder/pull/45)
- Update github/codeql-action action to v4.39.7 by @renovate[bot] in [#44](https://github.com/nicholas-fedor/mp3-decoder/pull/44)
- Update peter-evans/create-pull-request action to v8.1.4 by @renovate[bot] in [#42](https://github.com/nicholas-fedor/mp3-decoder/pull/42)
- Update github/codeql-action action to v4.39.6 by @renovate[bot] in [#40](https://github.com/nicholas-fedor/mp3-decoder/pull/40)
- Update go toolchain directive to v1.27.5 by @renovate[bot] in [#38](https://github.com/nicholas-fedor/mp3-decoder/pull/38)
- Update step-security/harden-runner action to v2.24.0 by @renovate[bot] in [#36](https://github.com/nicholas-fedor/mp3-decoder/pull/36)
- Update github/codeql-action action to v4.39.5 by @renovate[bot] in [#34](https://github.com/nicholas-fedor/mp3-decoder/pull/34)
- Update zizmorcore/zizmor-action action to v0.9.2 by @renovate[bot] in [#32](https://github.com/nicholas-fedor/mp3-decoder/pull/32)
- Update zizmorcore/zizmor-action action to v0.9.0 by @renovate[bot] in [#30](https://github.com/nicholas-fedor/mp3-decoder/pull/30)
- Update github/codeql-action action to v4.39.4 by @renovate[bot] in [#28](https://github.com/nicholas-fedor/mp3-decoder/pull/28)
- Update step-security/harden-runner action to v2.23.0 by @renovate[bot] in [#24](https://github.com/nicholas-fedor/mp3-decoder/pull/24)
- Update actions/setup-go action to v7.1.0 by @renovate[bot] in [#22](https://github.com/nicholas-fedor/mp3-decoder/pull/22)
- Add community code of conduct by @nicholas-fedor in [#20](https://github.com/nicholas-fedor/mp3-decoder/pull/20)
- Add a vulnerability disclosure policy by @nicholas-fedor in [#18](https://github.com/nicholas-fedor/mp3-decoder/pull/18)

### Fixed

- Decode a second free-format track with another frame size by @nicholas-fedor in [#102](https://github.com/nicholas-fedor/mp3-decoder/pull/102)
- Measure the free-format frame size from the first 8 frames by @nicholas-fedor in [#94](https://github.com/nicholas-fedor/mp3-decoder/pull/94)
- Keep the last frames of a free-format stream after junk by @nicholas-fedor in [#92](https://github.com/nicholas-fedor/mp3-decoder/pull/92)
- Measure free-format frames too small for their side information by @nicholas-fedor in [#90](https://github.com/nicholas-fedor/mp3-decoder/pull/90)
- Keep the audio that a false APEv2 footer claims by @nicholas-fedor in [#88](https://github.com/nicholas-fedor/mp3-decoder/pull/88)
- Pass over tags that claim more bytes than the file holds by @nicholas-fedor in [#86](https://github.com/nicholas-fedor/mp3-decoder/pull/86)
- Decode past free-format frames too small for their side information by @nicholas-fedor in [#74](https://github.com/nicholas-fedor/mp3-decoder/pull/74)
- Stop opening a source that never makes progress by @nicholas-fedor in [#70](https://github.com/nicholas-fedor/mp3-decoder/pull/70)
- Keep the place in the stream after a read error by @nicholas-fedor in [#68](https://github.com/nicholas-fedor/mp3-decoder/pull/68)
- Reject a tag frame count the file cannot hold by @nicholas-fedor in [#66](https://github.com/nicholas-fedor/mp3-decoder/pull/66)
- Ignore end tags that claim the whole file by @nicholas-fedor in [#64](https://github.com/nicholas-fedor/mp3-decoder/pull/64)
- Keep position and samples in step after a failed seek by @nicholas-fedor in [#62](https://github.com/nicholas-fedor/mp3-decoder/pull/62)
- Return no offset for a NaN fraction by @nicholas-fedor in [#60](https://github.com/nicholas-fedor/mp3-decoder/pull/60)
- Choose the free-format table by sampling frequency by @nicholas-fedor in [#58](https://github.com/nicholas-fedor/mp3-decoder/pull/58)
- Bound padded free-format frames by @nicholas-fedor in [#56](https://github.com/nicholas-fedor/mp3-decoder/pull/56)

### Tests

- Join Layer I and II streams partway through by @nicholas-fedor in [#110](https://github.com/nicholas-fedor/mp3-decoder/pull/110)
- Share the block kinds between tests by @nicholas-fedor in [#108](https://github.com/nicholas-fedor/mp3-decoder/pull/108)
- Describe every test table by @nicholas-fedor in [#106](https://github.com/nicholas-fedor/mp3-decoder/pull/106)
- Benchmark on noise as well as on a tone by @nicholas-fedor in [#98](https://github.com/nicholas-fedor/mp3-decoder/pull/98)

## [0.2.0] - 2026-11-16

### Changed

- Write the preamble of generated files in one place by @nicholas-fedor in [#14](https://github.com/nicholas-fedor/mp3-decoder/pull/14)
- Drop FFmpeg as the source of the decoder's tables by @nicholas-fedor in [#12](https://github.com/nicholas-fedor/mp3-decoder/pull/12)
- Require go 1.27 and set the toolchain separately by @nicholas-fedor in [#10](https://github.com/nicholas-fedor/mp3-decoder/pull/10)
- Rework the README for users of the module by @nicholas-fedor in [#7](https://github.com/nicholas-fedor/mp3-decoder/pull/7)

### Chores

- Relicense under the Apache License 2.0 by @nicholas-fedor in [#16](https://github.com/nicholas-fedor/mp3-decoder/pull/16)

## [0.1.0] - 2026-11-15

### Added

- Add the contributing guide and agent instructions by @nicholas-fedor
- Add the test, lint, security and release workflows by @nicholas-fedor
- Add the Taskfile and golangci-lint config by @nicholas-fedor
- Add the Layer II allocation tables and quantization classes by @nicholas-fedor
- Add the polyphase synthesis filterbank by @nicholas-fedor
- Add the Layer III hybrid filterbank by @nicholas-fedor
- Add the Layer III Huffman code tables by @nicholas-fedor

### Changed

- Describe each package in its package documentation by @nicholas-fedor
- Show how to add the module and import it by @nicholas-fedor
- Describe all three layers in the package and method docs by @nicholas-fedor
- Decode Layer II streams by @nicholas-fedor
- Decode Layer I streams by @nicholas-fedor
- Give the frames a seek decodes first from the frame header by @nicholas-fedor
- Report a stream's sample rate and channels through Info by @nicholas-fedor
- Generate unrolled transform kernels by @nicholas-fedor
- Compute the IMDCT through a split DCT by @nicholas-fedor
- Synthesize through a fast 32-point DCT by @nicholas-fedor
- Count damage and decode without allocating by @nicholas-fedor
- Seek to any sample exactly by @nicholas-fedor
- Open files and report their length by @nicholas-fedor
- Leave out the encoder padding for gapless playback by @nicholas-fedor
- Resync past damage and step over tags between frames by @nicholas-fedor
- Restore intensity stereo at the lower sampling frequencies by @nicholas-fedor
- Decode MPEG-2 and MPEG-2.5 Layer III frames by @nicholas-fedor
- Measure the decoder against the ISO conformance streams by @nicholas-fedor
- Decode MPEG-1 Layer III streams by @nicholas-fedor
- Restore Layer III joint stereo and reorder short blocks by @nicholas-fedor
- Requantize Layer III spectral values by @nicholas-fedor
- Organize the design document by stream structure and pipeline stage by @nicholas-fedor
- Decode Layer III spectral values by @nicholas-fedor
- Read Layer III MPEG-1 scalefactors by @nicholas-fedor
- Capitalize the design and reference headings by @nicholas-fedor
- Keep the Layer III bit reservoir by @nicholas-fedor
- Parse Layer III side information by @nicholas-fedor
- Decode Layer III Huffman-coded spectral values by @nicholas-fedor
- Read MPEG audio bitstreams bit by bit by @nicholas-fedor
- Export the size of an ID3v2 tag's header by @nicholas-fedor
- Parse ID3, Xing, Info, LAME and VBRI tags by @nicholas-fedor
- Find confirmed frames and check their CRC by @nicholas-fedor
- Parse MPEG audio frame headers by @nicholas-fedor

### Chores

- Update step-security/harden-runner action to v2.22.4 by @renovate[bot] in [#2](https://github.com/nicholas-fedor/mp3-decoder/pull/2)
- Update github/codeql-action action to v4.39.3 by @renovate[bot] in [#1](https://github.com/nicholas-fedor/mp3-decoder/pull/1)

### Fixed

- Fix the release's calls to the test and pkg.go.dev workflows by @nicholas-fedor
- Fix the golangci-lint config's schema errors by @nicholas-fedor
- Read Xing, Info and VBRI tags only in Layer III frames by @nicholas-fedor
- Skip stereo for a granule whose main data is missing by @nicholas-fedor
- Find the frames after an unconfirmable header at a stream's end by @nicholas-fedor
- Decode every MPEG-1 Layer III conformance stream at full accuracy by @nicholas-fedor

### Tests

- Skip the read-only cache test on Windows by @nicholas-fedor
- Name the root package's examples for the package by @nicholas-fedor
- Measure the Layer I and Layer II conformance streams by @nicholas-fedor
- Prove the decoder decodes the same bits on every machine by @nicholas-fedor
- Build test bitstreams with an internal mp3test package by @nicholas-fedor

### New Contributors

- @github-actions[bot] made their first contribution in [#6](https://github.com/nicholas-fedor/mp3-decoder/pull/6)
- @nicholas-fedor made their first contribution
- @renovate[bot] made their first contribution in [#2](https://github.com/nicholas-fedor/mp3-decoder/pull/2)

## Compare Releases

- [unreleased](https://github.com/nicholas-fedor/mp3-decoder/compare/v0.3.1...HEAD)
- [0.3.1](https://github.com/nicholas-fedor/mp3-decoder/compare/v0.3.0...v0.3.1)
- [0.3.0](https://github.com/nicholas-fedor/mp3-decoder/compare/v0.2.0...v0.3.0)
- [0.2.0](https://github.com/nicholas-fedor/mp3-decoder/compare/v0.1.0...v0.2.0)

<!-- generated by git-cliff -->
