# The ripple scene (demo frames 4001-5280): ZX analysis

Concentric rings fill the 192x192 area: four bursts ("segments") of 320 frames, each fading in, running and fading out
(demo frames 4001-4320, 4321-4640, 4641-4960 and 4961-5280; the picture is black from the last fade step to the next segment, and the ZX screen stops changing at frame 5252).
Unlike the tile scenes, the ZX draws this one straight into the bitmap (24 columns of the screen, columns 4-27,
attributes `$07`). The scene is gone at frame 5281, where the cube grid starts.

`go run -C proto . ripple` runs the Go model against the ZX frames; the code is `proto/ripple.go`, `ripple_extract.go` and
`ripple_timing.go`.

## What the ZX runs

The interrupt handler (`$7D26`) plays the AY (13 register writes) and calls the scene through `($7E0C)`, which alternates
between `$90AA` and `$90C6` on every frame (each stores the other's address). Each of them:

1. selects the RAM bank of the generated code (`sub_90A0`: `$90A1`/`$90A3`),
2. calls a **generated routine** with `HL = $9600` (a table of 32 pointers),
3. `sub_90E6`: advances the pointer and the phase,
4. `sub_9125`: runs the script,
5. `$9181` / `$918A`: copies a 256 byte page from bank 6 to `$9300` / `$9400`.

`$90AA` draws with the routine at `$C000` (the **even** scanlines) and then copies page `2 * index + 1` to `$9400`;
`$90C6` draws the **odd** scanlines with the second routine and copies page `2 * index` to `$9300`. The scene starts with
`jp $90AA` (stubs at `$9049`, `$9064`, `$9078`, `$908C`), so call 1 is the first even-row call. Call n is demo frame
4000 + n, the interrupt at the start of that frame.

### The generated routines

Each routine is `ld (nn),sp`, `ld sp,hl` and then 16 groups of: `pop hl`, loads `ld a,(hl)` at offsets reached by
`inc l` and `ld a,l / add a,n / ld l,a`, each followed by `ld (screen),a` stores of the loaded byte (4-fold symmetric
addresses, hence about 2.4 stores per load), and ends with `ld sp,nn / ret` (the saved SP). A routine stores 2304 bytes:
the 24 columns of one parity of the 192 rows. The two routines never store the same byte.

All 32 pointers of `$9600` are the same (`sub_90E6` fills them with one value), so every group reads the same 256 byte page
at the same base, and a store's source depends only on its **class**, the offset in its group (0-15, 16 classes in all). The
code is a map `class(row, column)` from the screen to 16 classes (smooth contours, the rings) that the window
`page[base + class]` slides over.

### Phase, pages and fades

- `sub_90E6`: `base = ror3(acc >> 8) & $DF`; `acc += step` (16 bits, `$90E2`, step at `$90E4`). The rotation puts the
  low three bits of the high byte on top: base bits 6-7 select one of four sub-pixel shifted copies of the 16 byte ring
  profile in the page, bits 0-4 the coarse position (profile repeats every 16 bytes). Bit 5 is always 0.
  The pointer is `page_high : base`, the page alternating between `$93` and `$94` (`xor 7` of the operand at `$90FB`).
- The even-row routine reads page `$93` (the copy `2 * index` of two calls ago), the odd-row one `$94`.
  The pages are 256 byte tables in bank 6 (`$C000 + $100 * n`): index i uses the pages 2i (even rows) and 2i + 1 (odd rows).
  Index 0 is full strength, the indices 1-7 fade to a faint ring and index 8 (pages 16 and 17) is all zero, black. The
  pages 18-63 are not used by this scene. Bank 6 does not change during the scene.
- Between two calls the state is exactly: `acc`, `step`, `index`, the toggle and the two pages. The pointer is computed in
  one call and used in the next, and a page is copied in one call and used two calls later; the first call reads
  `$9400` as the previous scene left it (`ripple_initial_page.bin`).

### The script (`$91C5`, 138 bytes)

Entries of `count, flags [, index] [, step lo, step hi]`; flags bit 0 = index byte follows, bit 1 = step follows; the
count (0 means 256) is the number of calls before the entry takes effect (`sub_9125` decrements the byte in place).
One segment (the same four times, the steps differ):

| Call (in segment)          | Action                                                    |
| -------------------------- | --------------------------------------------------------- |
| 1 (calls 1, 321, 641, 961) | index 4 and the step (`$02C0`, `$0300`, `$0280`, `$0280`) |
| +1                         | index 0 (full strength)                                   |
| +256, +3                   | index 1                                                   |
| +4 each                    | index 2 ... 8 (black)                                     |
| +32                        | the next segment's first entry                            |

The phase `acc` is never reset (it starts at 0, the first step is added in call 1).

### Code per segment

The four segments have four different routines (four class maps). The next one is unpacked by the main thread (the
decompressor at `$81C5`) during the segment before it, into the bank the running one does not use: bank 0 for segments 1
and 3, bank 4 for 2 and 4 (`$90A3`, `or 0/4`), the second routine starting at `$DCC4`, `$DD05`, `$DD03` and `$DCE5`. The
stub of the next segment runs in its first call (calls 321, 641 and 961, frames 4321, 4641 and 4961).

Symmetries of the class maps (`proto/golden/ripple_map_N.bin`, 192 rows by 24 columns of classes):

| Segment | x mirror | y mirror (row r with 191 - r) | 180 degree turn |
| ------- | -------- | ----------------------------- | --------------- |
| 1, 4    | exact    | exact                         | exact           |
| 2       | exact    | no                            | no              |
| 3       | no       | no                            | exact           |

The maps have 268, 281, 516 and 284 distinct cells of 8 scanlines (of 576).

Folded by these symmetries a class map is a quarter (segments 1 and 4) or a half (segments 2 and 3) of its cells: 1152 or 2304
of 4608 at the ZX's 24 columns, 9216 or 18432 of 36864 at 192x192.

### The class maps as formulas

Every map is `(floor(N * T1) + floor(N * T2)) & (N - 1)`, N = 16 classes (N = 256 for 192x192 pixels), with the triangle wave
`T(u) = m <= 1 ? m : 2 - m`, `m = u mod 2`, and for a pixel (x, y) of the 192x192 area (cell column c of the ZX map: x = 8c + 3.5):

```
dx = x - 95.5      y = 0.974 * (row - 95.5)      r = hypot(dx, y)      theta = atan2(y, dx) in degrees
```

| Segment | T1                          | T2                     | Exact cells of the 4608 |
| ------- | --------------------------- | ---------------------- | ----------------------- |
| 1       | `T(r / 60.13)`              | `T(theta / 45)`        | 98.7%                   |
| 2       | `T(r / 34.45)`              | `T((theta + 54) / 36)` | 99.5%                   |
| 3       | `T(r / 68.89 + theta / 45)` | `T(theta / 45)`        | 99.6%                   |
| 4       | `T(w * dx / r)`             | `T(w * y / r)`         | 97.4% (99.9% within 1)  |

Segments 1 and 2 are rosettes (a ring term and an angle term of n = 4 and 5 petals), segment 3 is a 4-arm spiral (the angle
also twists the ring term) and segment 4 is a radial warp of the plane followed by a Cartesian triangle grating, with
`w = 1.1336 * asinh(r / 16.486) - 0.00095693 * r - 0.0000067074 * r^2` and `r` clamped to at least 0.3. The remaining cells are
within 1 class of the ZX map. The animation never changes a map: the phase shifts the class, `(class + phase) & (N - 1)`.

## The ZX frame is not the screen after the call

The emulator saves a row as the first instruction that ends at or after its line (`14592 + 228 * row` cycles after the
interrupt) has run, and the routine takes much longer than that to reach the top rows, since it stores in ring order. The
frame of call n therefore shows, for the rows the call draws, only the bytes that were stored before the beam passed; the
rest is still the call before's (that is the state two calls earlier for those rows). The bytes are the same in every frame
of a segment, give or take about 30 of 2300 (probably frame start jitter: the emulator's contention clock is the absolute
cycle count modulo 70908, while its frames are 70908 cycles plus the instruction that ends them).

`ripple_timing.go` times the routine (13 cycles a store plus the contention delay `6,5,4,3,2,1,0,0` on the screen
writes, the other instructions at their Z80 cycles) and fits the cycle at which the routine starts to the frames of the
segment's middle (2278 to 2290 of about 2290 labelled bytes agree for all eight routines; the start is only known
to a few hundred cycles, the same bytes are visible all over that range). Its result is the tear mask of the segment
(`ripple_tear_N.bin`).

## Model results

`go run -C proto . ripple`, 1232 frames (4001-5252):

- the **state** of the model equals the ZX's byte for byte (accumulator, index, pointer, both pages and the screen) at every
  dump checked (`ripple check`, frames 4003, 4100, 4290, 4310, 4330, 4450, 4640, 4650, 4960, 4970),
- the **frames** differ from the ZX frames by at most 44, 54, 102 and 45 pixels in the four segments (at most 16, 14, 28 and 18 in a
  block of 24x24); 54 of the 1232 frames have a block over 8 pixels.

## Commands

```bash
go run -C emulator run_cubelon.go assertions.go motion_analyzer.go --no-frames --no-audio \
    --dump-memory=3990,4003,4450,4640,4960 --stop-at=4961   # 64K and the eight RAM banks of each frame
go run -C proto . ripple extract ../emulator                # tables, class maps, script, tear masks -> proto/golden/ripple_*.bin
go run -C proto . ripple                                    # the model against the ZX frames
go run -C proto . ripple image 4001 4100 4150               # ZX / model / difference
go run -C proto . ripple check ../emulator/memory_frame4100.bin 98   # the model's state against a dump
go run -C proto . ripple worst 4001 5252 40                 # the frames that differ by more than 40 pixels
```

## For the C64

- The C64 version works at the highest resolution, 192x192 pixels of 1 bit with 256 classes, from the formulas above. The
  data of a segment are its constants (or a class map folded by the symmetries: 9216 bytes for segments 1 and 4, 18432 for 2
  and 3, 36864 unfolded), the ring profile, the script and the steps. Nothing needs the ZX's routines.
- Radius and angle depend only on `|dx|` and `|dy|`, so a quarter plane of 96x96 entries covers the picture; for 256 classes
  both need 16 bits (about 18 KB each). A class map costs about 100 cycles a pixel from these tables for segments 1-3 and about
  200 for segment 4 (the two products `w * dx / r`, `w * y / r`): 3.7M and 7.4M cycles for a full plane, about a quarter of that
  for the folded ones.
- A frame of the animation shifts every class by the phase, so converting the class map to a bitmap each frame costs about
  25-40 cycles a pixel, 0.9-1.4M cycles (45-70 PAL frames). The frames are therefore precomputed: a hires frame is 4608 bytes of
  bitmap and 576 of colour, about 2.5-3 PAL frames to copy, and the colour ring rotation costs a table remap of the colour data.
- The ZX writes 2304 bytes a frame; a bitmap on the C64 would need every one of them, so the cheaper representations are
  worth a look (a charset of the distinct cells needs 268-516 characters, more than 256 for segment 2, with the cell
  mirror symmetry giving mirrored characters).
- The ZX frames carry the tear; the C64 frames are compared with them (8 pixels a block), so the C64 either draws the same
  tear (a per-segment mask of which bytes of the half drawn this frame are still the old ones, or the cutoff by row) or the
  limit for the scene is raised like the rotating cubes' in-between limit.
