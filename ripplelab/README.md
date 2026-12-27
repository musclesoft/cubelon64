# ripplelab

C64 port of the ripple scene (docs/ripple_scene.md): a hires bitmap with a multicolour sprite underlay, animated by rotating an
8-entry colour ring. The design, the measured results and the open items are in docs/ripple_bands.md.

```
go run -C ripplelab . banddemo      # all four segments with fades and gaps: build/ripple_bands.prg, verified on the C64 model
go run -C ripplelab . bandprg       # one segment looping: build/ripple_bands_segmentN.prg and a sheet of its 16 steps
go run -C ripplelab . ripplebands   # the study alone: build/bands_sprites_segmentN.png (ideal, actual, bitmap)
go run -C ripplelab . ysplitstudy   # unsplit, 1-bitmap and 2-bitmap splits side by side: build/split_second_segmentN.gif
go run -C ripplelab . ysplittest    # a split segment as a PRG, checked on the C64 model
go run -C ripplelab . ysplitlayout # exact sprite layout search (RIPPLE_RS_SEGMENT); RIPPLE_YSPLIT_PICK=n scores a candidate; RIPPLE_YSPLIT_SAVE=1 keeps the best of all segments: build/split_layouts.html and build/ysplit_tuned.json
go run -C ripplelab . ysplitviewer  # unsplit, default and optimised splits with frame stepping: build/split_viewer.html
```

`ca65` and `ld65` must be on the PATH. The programs run on the repo's cycle-exact model (`emulator/c64`, `emulator/m6502`); every
`banddemo` run compares emulated frames against the study pixel by pixel and reports the black gaps in frames.

Environment knobs (study): `RIPPLE_RS_SEGMENT` (1-4), `RIPPLE_RS_BANDS` (8), `RIPPLE_RS_COLOURS` (2), `RIPPLE_RS_SPRITEROWS` (2),
`RIPPLE_RS_PARITY` (1), `RIPPLE_RS_NOISE` (25), `RIPPLE_RS_STATS`, `RIPPLE_RS_EDGE` (50: jump penalty percent in dense blocks at the edge of a dense area). `RIPPLE_YSPLIT_SCROLL` sets the percentage of lines the seam search wants to differ (give or take 5) from frame 1 to 2 and from frame 2 to 3, by default the share of the ideal image that moves at least half a pixel up or down per frame; 0 restores the old final refinement, which ignores scrolling. `RIPPLE_YSPLIT_SEARCH=1` makes `ysplitstudy` search the seam
positions again and overwrite `ysplit_layouts.json`.
`RIPPLE_YSPLIT_TUNED=1` makes `ysplittest` use the optimised splits.

## Files

- `reference.go`: the class maps of the four segments (docs/ripple_scene.md) at 192x192
- `bandstudy.go`: bands, Bayer dither, cell colour pairs, scoring, sprite-sheet PNG
- `ysplittall.go`: the fitter for seamless and seamed pictures (cell colours, sprite codes and colours, parity rule)
- `bandorder.go`: keeps the two banks in rotation order, penalises flat blocks and blurred error
- `bandmirror.go`: left/right and half-turn symmetry, smoothing of the centre strip
- `ysplit*.go`: splits (seam plans, position search, score, study GIFs, sprite stripes, VICE test); `ysplitorder.go` also orders the
  banks in seam lines
- `bandsprites.go`: the underlay data and the study run by `ripplebands`
- `bandprg.go`: memory layout of both banks, raster events, single-segment PRG and its verification
- `bandlz4.go`: LZ4 packer (optimal parse) and reference decoder
- `banddemo.go`: the full demo PRG (6502 source generator, placement of the packs, fades, verification harness)
- `assemble.go`, `machine.go`, `palette.go`: ca65 driver, C64 model wrapper, Pepto colours
