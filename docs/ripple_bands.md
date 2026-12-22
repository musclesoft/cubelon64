# Ripple scene on the C64: bitmap with sprite underlay

The ZX ripple scene (docs/ripple_scene.md) is a static 256-class map per pixel plus a sliding palette, so animating it is a pure
shift of the class index. The C64 version keeps that structure: the picture is drawn once per bank and the animation rotates an
8-entry colour ring. Code: `ripplelab/` (`go run -C ripplelab . banddemo` builds `build/ripple_bands.prg`).

## Idea

- Hires bitmap (2 colours per 8x8 cell, any of 16 for foreground and background) with Bayer-dithered bits.
- Multicolour sprites behind the bitmap foreground (`$D01B=$FF`) add a third and fourth colour per quad of 2x2 hires pixels:
  2 shared colours (`$D025`, `$D026`) plus 1 own colour per sprite column (`$D027+n`). Sprite pixels are Y-expanded 2x2, 8 columns of
  3x8 cells, 5 stripes of 42 lines per column, staggered by -2 lines per column, driven by a raster IRQ chain.
- The pixel value is `v = 8 * class / 256 + bank / 2` with 8 bands. Two banks differ by half a band, so 16 steps (bank = s & 1,
  rotation = s >> 1) make a 48-frame loop at 3 frames per step. A step rewrites only colour RAM (cell fore/back through a 64-entry
  table) and the sprite colour registers; bitmaps and sprite data never change.
- The ring entry i has tone `tri(i / 8)`. Ring colours `{0,11,12,15,1,3,14,2}`: grey ramp up, luma twins 3, 14, 2 on the way down.

## Study (bandstudy.go, bandsprites.go)

- Quality is measured against the idealised continuous grey 0-1-0 (blurred 3x3 tone error, 0-100). With the sprite underlay at
  2x2 sprite pixels: segment 1 2.30, segment 2 2.95, segment 3 2.40, segment 4 2.81.
- Pair cost is the rotation-averaged expected tone error plus a dither-variance term (`RIPPLE_RS_NOISE`, default 25/100); without
  the variance term, dithering between far-apart tones makes isolated bright or dark speckles.
- Parity rule: every colour that can appear next to the foreground (background, shared, own) must differ from it by an odd number
  of ring levels. With 8 bands that means no luma twins ever meet at any rotation. Odd band counts would make every pair a twin once
  per period.
- 2x2 sprite pixels cost about 0.05 blurred error over 2x1 and halve the sprite data.
- Symmetry: segments 1 and 4 fold by D4 (78 stored cells), segment 3 by C4 (144), segment 2 only left-right (288) because of its
  54 degree offset. Own sprite colours must then be one value per symmetric group.

## Hardware layout (bandprg.go)

- Bank A at `$4000` (screen `$4000`, pointers `$43F8`, bitmap `$6000`, `$DD00=$96`), bank B at `$C000` (screen `$C000`, bitmap
  `$E000`, `$DD00=$94`), `$D018=$08`, `$D011=$3B`.
- The bitmap is 24x24 cells in the centre; the margin bytes of each 320-byte bitmap row hold the sprite data (two 64-byte blocks
  per row, pointer `$80 + row*5 + k*4`), so no extra memory is needed. Margin screen RAM must stay 0.
- Raster events at lines 78-92, 120-134, 162-176, 204-218 change sprite pointers and Y; the frame IRQ is at line 266 (`$D012=10`).
- Per-step remap (main loop): `tab[f*8+b] = pal[f+r] << 4 | pal[b+r]`, screen byte = `tab[index[cell]]`. About 28.5k cycles, 1.45
  frames including IRQ interference; the main loop is idle only about 19% during playback.

## Full demo (banddemo.go)

- Each segment is 320 calls (frames): 288 visible, the fade-out from call 261, black from call 289 for 32 frames. The next
  segment starts on a frame boundary.
- All four segments are stored as LZ4 packs (6-14 streams each: the cell index tables and the bitmaps, split so they fit the free
  regions), about 52.7 KB in total, code about 3.9 KB. Free regions: `$1xxx-$3FFF`, `$4400-$5FFF`, `$8000-$BFFF`, `$C400-$DFFF`
  (including the I/O hole). Streams are placed by a randomised best-fit.
- Segment 1 is decoded at start-up, with its packs hosted in the bitmap areas that later streams overwrite and in the two screens;
  both screens are zeroed after the decode.
- Black period: raster IRQ, sprites and display off; CIA1 timers A and B count frames (timer B counts timer A underflows); the
  decode runs with `$01=$30` (all RAM, the packs may sit under I/O); at the end the code waits for the frame count and a raster
  position, then re-enables the IRQ so the next segment starts on a frame boundary. Decode and screen setup take 26-28 of the 32
  frames.
- LZ4 was chosen over deflate: deflate decoding costs 100-225 cycles per byte, too slow for the gap.

## Fades

- Fade state L (0-8) selects a row of `fadepal[L][ring entry]`; screens and sprite colours are built from it.
- A state keeps `7 - L` lit ring entries (one band fewer per step), centred on entry 4 for an odd count and between entries 4 and 5
  for an even count. Tones follow a tent with the full ring's slope; each entry's luma is scaled by `1 - L/10` and snapped to the
  nearest of the nine luma steps of the C64 (0, 53, 68, 84, 108, 116, 149, 185, 255), up colour on entries 0-4 and luma twin on
  5-7 (`demoLumaLadder`).
- The apparent centre must move 0.5 band per 3 frames. A bank shows centres at a fixed phase depending on bank xor band-count
  parity, so a fade step that flips the parity needs the same bank twice. The sequencer (`@boundary`) then shows the other bank
  for frame 3 with the new palette at the old centre, rebuilds the first bank meanwhile, and continues with the new palette
  half a band further. All planning is `(step + 1 + parity of the next level) mod 16`, bank = low bit.
- Showing the next position one frame early, or holding a position for a fade step, breaks the constant speed and was dropped.

## Verification

The harness in `banddemo.go` runs the PRG on the C64 model: every frame of the fades (and every third frame otherwise) is compared
with the study for the displayed bank and level (0 differing pixels in all four segments), the decoded memory of every segment is
compared with the originals, the black gaps are measured (32.00 frames each), and the margin screen bytes are checked to be zero.

## Decoder model (banddecoder.go)

Storing folded smooth data (class map deltas, cell colours, quad codes, sprite colours) and regenerating the dither on load with
an absolute-position Bayer matrix and a 128x8 table gives quality 2.33 / 2.96 / 2.52 / 2.92 and 2.3 / 8.7 / 4.3 / 2.4 KB (17.7 KB
instead of 37.5 KB deflated), but about 4.5 M cycles per segment, too slow for the gaps. It is the way to free memory if the packs
need to shrink.

## Open items

- Animation speed is 16.7 Hz, 48 frames per loop, in all segments, not the ZX speed or phase; no fade-in at a segment start.
- Memory is tight (a few hundred bytes of pack space spare); folding with a 6502 decoder or prebuilt rotated screens would trade
  CPU for it, and the CPU has about 19% headroom during playback.
- Only verified on the emulator model.
