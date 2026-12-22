# ripplelab

C64 port of the ripple scene (docs/ripple_scene.md): a hires bitmap with a multicolour sprite underlay, animated by rotating an
8-entry colour ring. The design, the measured results and the open items are in docs/ripple_bands.md.

```
go run -C ripplelab . banddemo      # all four segments with fades and gaps: build/ripple_bands.prg, verified on the C64 model
go run -C ripplelab . bandprg       # one segment looping: build/ripple_bands_segmentN.prg and a sheet of its 16 steps
go run -C ripplelab . ripplebands   # the study alone: build/bands_sprites_segmentN.png (ideal, actual, sprite layer, bitmap)
go run -C ripplelab . banddecoder   # model of storing folded smooth data and dithering on load (sizes, quality, cycle estimate)
```

`ca65` and `ld65` must be on the PATH. The programs run on the repo's cycle-exact model (`emulator/c64`, `emulator/m6502`); every
`banddemo` run compares emulated frames against the study pixel by pixel and reports the black gaps in frames.

Environment knobs (study): `RIPPLE_RS_SEGMENT` (1-4), `RIPPLE_RS_BANDS` (8), `RIPPLE_RS_COLOURS` (2), `RIPPLE_RS_SPRITEROWS` (2),
`RIPPLE_RS_PARITY` (1), `RIPPLE_RS_NOISE` (25), `RIPPLE_RS_STATS`.

## Files

- `reference.go`: the class maps of the four segments (docs/ripple_scene.md) at 192x192
- `bandstudy.go`: bands, Bayer dither, cell colour pairs, scoring, sprite-sheet PNG
- `bandsprites.go`: sprite underlay optimiser (codes, shared and own colours, parity rule)
- `bandprg.go`: memory layout of both banks, raster events, single-segment PRG and its verification
- `bandlz4.go`: LZ4 packer (optimal parse) and reference decoder
- `banddemo.go`: the full demo PRG (6502 source generator, placement of the packs, fades, verification harness)
- `banddecoder.go`: decoder model (folding by symmetry, dither regenerated on load)
- `assemble.go`, `machine.go`, `palette.go`: ca65 driver, C64 model wrapper, Pepto colours
