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
- The ring entry i has tone `tri(i / 8)`. Ring colours `{0,2,12,15,1,3,14,11}`: the red/warm ladder on the way up, its luma twins from the
  blue/cool ladder on the way down (`lumaLadder` in `bandstudy.go`, 9 luma steps, each a pair of colours with the same luma).

## Study (bandstudy.go, ysplittall.go, bandorder.go)

One fitter serves the PRG and the split studies; a picture without splits is the case with no seams. The quality figures in this
section were measured with the earlier per-segment fitters.

- Mirrored cells share one colour pair, chosen against both halves. In segment 4's paired layout the two sprite pairs that mirror
  each other share their colours.
- Choosing cell colours, the fitter and the bank-order pass add a cost for every 4x4 area that comes out in one colour although its
  target is mixed.
- In seam lines the bank-order pass also changes sprite pixels, so that both banks stay in rotation order.

- Quality is measured against the idealised continuous grey 0-1-0 (blurred 3x3 tone error, 0-100). With the sprite underlay at
  2x2 sprite pixels: segment 1 2.24, segment 2 2.95, segment 3 2.32, segment 4 2.87.
- Pixel rule: a dither first picks the ring entry next to the ideal value (floor, or floor plus one by the Bayer threshold), then the
  pixel shows the nearest colour its cell offers (foreground, or the background or sprite colour). The pair cost in the fit is the
  expectation of that rule over the dither phase: `(1 - f) * gap(floor, nearest colour) + f * gap(floor + 1, nearest colour)` with
  `f` the fractional part of the ideal value and `gap` the distance in ring entries. It does not depend on the dither pattern, so
  the pattern can change without refitting.
- Stray pixels (`ringIndexScore`, printed by `ripplebands`): the share of pixels two or more ring entries from their ideal position is
  0.00 / 0.01 / 0.07 / 0.05 % for segments 1-4. The older fit, which mixed the two cell colours at the chance that matches the tone,
  gave 0.15 / 0.41 / 0.34 / 0.38 %.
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
- Per-step remap (main loop): `tab[f*8+b] = pal[f+r] << 4 | pal[b+r]`, screen byte = `tab[index[cell]]`, with the row loop patching
  its own operands (18 cycles per cell, X as the only index). It takes at most 1.4 frames including IRQ interference; a rebuilt screen must be done
  before the raster reaches its bottom rows in the next frame (limit about 1.8 frames), so the raster events are table driven
  (`events`, 32 entries) and write only the pointers of the screens that can be on show.

## Full demo (banddemo.go)

- Each segment is 320 calls (frames): 288 visible, the fade-out from call 262, black from call 289 for 32 frames. The next
  segment starts on a frame boundary.
- All four segments are stored as LZ4 packs (3-5 streams each: the cell index tables and the bitmaps, split so they fit the free
  regions), 23.1 KB in total, code 5.0 KB. Free regions: `$1xxx-$3FFF`, `$4C00-$5FFF`, `$8000-$BFFF`. Streams are placed by a
  randomised best-fit, and the PRG ends below `$C000`.
- Runtime buffers live in `$0200-$07FF` (cell index tables `$0200` and `$0440`, remap tables `$0680`, constants `$06D0`) and are not part
  of the PRG; the two index tables are packed as one stream.
- The demo loops: segment 1 follows segment 4 through the same black gap. No pack is ever overwritten. At start-up segment 1
  is decoded the same way, without the gap limit.
- Black period: raster IRQ, sprites and display off; CIA1 timers A and B count frames (timer B counts timer A underflows); the
  decode runs with `$01=$30` (all RAM, the packs may sit under I/O); at the end the code waits for the frame count and a raster
  position, then re-enables the IRQ so the next segment starts on a frame boundary. Decode and screen setup finish after 27.3-29.4 of
  the 32 frames.
- LZ4 was chosen over deflate: deflate decoding costs 100-225 cycles per byte, too slow for the gap.
- One extension to LZ4: a match with offset 0 only advances the destination. It covers the bytes `unfold` rebuilds (runs of 16
  or more), so no time goes into writing zeros that are overwritten. The encoder never matches against skipped bytes.

## Folds (bandfold.go, bandmirror.go, bandrows.go)

| Segment | Half-turn | Left-right | Stored picture |
|---|---|---|---|
| 1, 4 | yes | yes | top-left quarter and two strips |
| 2 | no | yes | left half and one strip |
| 3 | yes | no | top half |

- The 6502 builds the rest after decoding (`unfold`): first the left-right mirror (cell colours, bitmap, sprite rows), then
  the half turn.
- Half-turn: the fit copies each cell and its sprite codes from its half-turn partner and ties the own colours of columns c and
  7-c. With a sprite layout of its own (segments 3 and 4), sprites 4-7 are the half turns of sprites 0-3.
- Left-right: the right half of the fitted picture is replaced by the mirror of the left half.
- A mirror would leave a visible edge in the dither, so strips are stored as they are: pixel column 96-103 (all lines in
  segment 2, lines 0-87 in segments 1 and 4) and, for the half turn, the right half of cell row 11. The pixels of the vertical
  strip are then chosen to match the
  target while avoiding new vertical or horizontal runs of one colour, using only colours within one step of the true value.

## Dither patterns (banddither.go)

- Each segment has its own 8x8 pattern, found by swapping thresholds to lower the sum of the blurred 3x3 and 7x7 errors of
  that segment's picture. The fit does not read the pattern; it only picks which of two colours each pixel takes.
- Segments 1, 3 and 4 need equal thresholds for half-turn partners (32 levels); segment 2 uses all 64.
- Blurred 3x3 error: 1.97, 2.74, 1.97 and 2.43 for segments 1-4.

## Fade-in

Every segment starts with three frames on bank A at 25%, 50% and 75% of the luma (rows 9-11 of `fadepal`, snapped to the nine luma
steps), then bank B at full strength: the ZX ramps up over four frames (docs: bright pixel share 3%, 17%, 29%, 32% in frames
4002-4005). The three screens are prebuilt in the black period: `$4400` (25%), `$4800` (50%) and the normal bank A screen `$4000`
(75%, rebuilt for step 2 later), selected per frame with `$D018` (`$18`, `$28`, `$08`). Each of them has its own sprite pointers
(`PTRC`, `PTRD`), so the raster events of frames 1 and 2 use `eventsfade`. The two extra screens cost 2 KB of pack space.

## Fades

- Fade state L (0-8) selects a row of `fadepal[L][ring entry]`; screens and sprite colours are built from it.
- Fade-out is 27 frames (calls 262-288, as on the ZX): nine states in 3-frame slots (`demoFadeSteps` rows 1-9, ladder steps per ring
  entry, black on entry 0), then black. Rows 1-2 darken the highlights (peak 7, 5; slope 2, 1; the edges stay at step 2). From row 3
  the area shrinks from the end: each row is a unit slope triangle over a window that loses its right end one entry per update
  (rows 4-9: window 6, 5, ... 1, `v = min(e, R + 1 - e)`), the peak moves left by half an entry per update, the outermost lit entries
  are step 1, and no entry gets brighter or drops more than one step (except the peak, 7 to 5, in row 2). Row 3 is the row 4 triangle lifted by one
  step with entry 7 still lit. Fade-in is linear: the full ring scaled by 25%, 50% and 75% (ladder steps rounded).
- Colour side follows the peak: entries up to the first peak entry use the rising (red/warm) colour of the ladder step, entries after it
  the falling (blue/cool) twin, per state (`demoSide`). The fade-in rows use the ring's peak (entry 4).
- The colours are the nine luma steps of the C64 (0, 53, 68, 84, 108, 116, 149, 185, 255; `lumaLadder`): red/warm colour on the rising side
  and blue/cool luma twin on the falling side (brown/blue, red/dark grey, orange/purple, grey/light blue, light red/green, light grey/cyan,
  yellow/light green). The ring colours of the normal animation are the even steps of the same ladder.
- Fade levels follow the slots: the slot starting at call `262 + 3k` shows state k + 1, from call 262 to the black at 289 (`levelof`). `evenlit` tells the sequencer which states have an even band count.
- The apparent centre must move 0.5 band per 3 frames. A bank shows centres at a fixed phase depending on bank xor band-count
  parity, so a fade step that flips the parity needs the same bank twice. The sequencer (`@boundary`) then shows the other bank
  for frame 3 with the new palette at the old centre, rebuilds the first bank meanwhile, and continues with the new palette
  half a band further. All planning is `(step + 1 + parity of the next level) mod 16`, bank = low bit.
- Showing the next position one frame early, or holding a position for a fade step, breaks the constant speed and was dropped.

## Verification

The harness in `banddemo.go` runs the PRG on the C64 model: every frame of the fades (and every third frame otherwise) is compared
with the study for the displayed bank and level (0 differing pixels in all four segments), through one loop into segment 2 of the second pass, the decoded memory of every segment is
compared with the originals, the black gaps are measured (32.00 frames each), and the margin screen bytes are checked to be zero.

## Open items

- Animation speed is 16.7 Hz, 48 frames per loop, in all segments, not the ZX speed or phase; no fade-in at a segment start.
- The decode of segment 2 has 1.6 frames to spare in the black gap.
- Only verified on the emulator model.
