; Generic polygon rendering for C64
; Implements scanline algorithm for filled polygons

.include "include/shared_imports.inc"
.include "include/render_private.inc"

; Constants
DISPLAY_WIDTH = 24     ; 3 characters × 8 pixels (output resolution)
DISPLAY_HEIGHT = 24    ; 3 characters × 8 pixels (output resolution)
SUPERSAMPLE_WIDTH = 48 ; 2× supersampling
SUPERSAMPLE_HEIGHT = 48

; Charset location (from charset.s)
SQUARE_CHARS = CHARSET_RAM   ; Rotating square uses chars 0-23

; Sprite data (3 sprites for 24×24 coverage with medium brightness)
; Each sprite: 24 pixels wide × 21 rows = 3 bytes × 21 = 63 bytes
; Located at $6800-$683E (sprite 0), $6840-$687E (sprite 1), $6880-$68BE (sprite 2)
SPRITE_DATA = $6800          ; VIC bank 1 + $2800
SPRITE0_DATA = SPRITE_DATA           ; Covers characters 64-66, rows 0-20
SPRITE1_DATA = SPRITE_DATA + $40     ; Sprite 1 (if needed)
SPRITE2_DATA = SPRITE_DATA + $80     ; Sprite 2 (if needed)

.segment "ZEROPAGE"

RENDER_ROW_PTR: .res 2

.segment "CODE"

; Import the edge walk
.import quad_edges: absolute
.import CUBE_FOUND: absolute
.import CUBE_X1: absolute
.import CUBE_X2: absolute

; Import animation data
.import PRECOMPUTED_FRAMES: absolute

; Render a filled quad with the cube's edge walk and a bufferless 2x2 supersample
; Input: corner0-corner3 coordinates in Fixed88 format (calculated by calc_rotation)
; Output: Character data (full brightness) + Sprite data (medium brightness)
.export render_quad
.export SPRITE_DATA
.export SQUARE_CHARS
.export SPAN_BITMASK_COL0, SPAN_BITMASK_COL1, SPAN_BITMASK_COL2
.export RND_EDGE_X0, DOWNSAMPLE_Y
.export downsample_spans

; Render any convex quad. The cube's edge walk (cube_render.s) gives the span of every
; supersample row; this pass turns two spans into a row of pixels.
render_quad:
    jsr quad_edges

    ; Process output rows 1-17 (proto skips 0, 18-23)
    lda #1
    sta DOWNSAMPLE_Y
@output_row_loop:
    lda DOWNSAMPLE_Y
    asl
    tax
    ldy #0
    jsr fetch_span
    sta SPAN_ROW0_VALID
    inx
    ldy #2
    jsr fetch_span
    sta SPAN_ROW1_VALID

@downsample:
    ; Downsample using span intersection testing
    jsr downsample_spans
    ; Next output row
    inc DOWNSAMPLE_Y
    lda DOWNSAMPLE_Y
    cmp #18
    beq @done_rows
    jmp @output_row_loop
@done_rows:

    ; Clear rows 18-23 to foreground (proto lines 813-819)
    lda #$FF
    ldx #18
@clear_bottom_rows:
    sta SQUARE_CHARS,x
    sta SQUARE_CHARS+64,x
    sta SQUARE_CHARS+128,x
    inx
    cpx #24
    bne @clear_bottom_rows
    ; Write sprite rows 18-23 (6 rows × 3 bytes = 18 bytes)
    ldx #0
@clear_sprite_bottom:
    sta SPRITE0_DATA + 54,x  ; Start at row 18 * 3 = 54
    inx
    cpx #18
    bne @clear_sprite_bottom

    lda #0
    ldx #SUPERSAMPLE_HEIGHT - 1
@clear_found:
    sta CUBE_FOUND,x
    dex
    bpl @clear_found
    rts

; Fetch the span of supersample row X into SPAN_ROW0_X1,y and SPAN_ROW0_X2,y
; Input: X = supersample row, Y = 0 (row 0 of the pair) or 2 (row 1)
; Output: A = 1 when the row has a span, else 0
fetch_span:
    lda CUBE_FOUND,x
    cmp #2
    bne @none
    lda CUBE_X2,x
    cmp CUBE_X1,x
    bcc @swapped
    sta SPAN_ROW0_X2,y
    lda CUBE_X1,x
    sta SPAN_ROW0_X1,y
    lda #1
    rts
@swapped:
    sta SPAN_ROW0_X1,y
    lda CUBE_X1,x
    sta SPAN_ROW0_X2,y
    lda #1
    rts
@none:
    assert_reg A, #0
    rts

; ═══════════════════════════════════════════════════════════
; Supersampling Functions
; ═══════════════════════════════════════════════════════════

; Downsample using span intersection testing
; Input: DOWNSAMPLE_Y = output row (0-23)
;        SPAN_ROW0_X1/X2, SPAN_ROW0_VALID
;        SPAN_ROW1_X1/X2, SPAN_ROW1_VALID
::downsample_spans:
    ; Initialize to $FF (all pixels lit, we'll clear bits where square is)
    lda #$FF
    sta RND_EDGE_X0         ; Column 0 char (full brightness)
    sta RND_EDGE_X1         ; Column 1 char
    sta RND_EDGE_Y0         ; Column 2 char
    sta SPAN_BITMASK_COL0   ; Column 0 sprite (medium brightness)
    sta SPAN_BITMASK_COL1   ; Column 1 sprite
    sta SPAN_BITMASK_COL2   ; Column 2 sprite

@check_valid_spans:
    ; Early exit: if both supersample rows are empty, keep $FF (all lit) and skip to write
    ; No need to write sprite data - sprite mask irrelevant when all pixels are background
    lda SPAN_ROW0_VALID
    ora SPAN_ROW1_VALID
    bne @compute_bounds
    jmp @done_x_charset_only   ; Both invalid: skip pixel loop, write $FF to charset only

@compute_bounds:
    ; Compute output X bounds (proto lines 647-677)
    ; Find min/max supersample X across both rows
    ldx #48                    ; ssXMin = 48
    ldy #0                     ; ssXMax = 0

    ; if row0.valid: update ssXMin/ssXMax from row0
    lda SPAN_ROW0_VALID
    beq @check_row1_bounds
    ; ssXMin = row0.x1, ssXMax = row0.x2: they replace the initial bounds
    ldx SPAN_ROW0_X1
    ldy SPAN_ROW0_X2

@check_row1_bounds:
    ; if row1.valid: update ssXMin/ssXMax from row1
    lda SPAN_ROW1_VALID
    beq @convert_bounds
    ; if (row1.x1 < ssXMin) ssXMin = row1.x1
    cpx SPAN_ROW1_X1
    bcc @skip_row1_x1
    ldx SPAN_ROW1_X1
@skip_row1_x1:
    ; if (row1.x2 > ssXMax) ssXMax = row1.x2
    cpy SPAN_ROW1_X2
    bcs @convert_bounds
    ldy SPAN_ROW1_X2

@convert_bounds:
    ; outXMin = ssXMin >> 1
    txa
    lsr
    sta DOWNSAMPLE_X
    ; outXMax = (ssXMax + 1) >> 1
    tya
    clc
    adc #1
    lsr
    sta DOWNSAMPLE_X_MAX

@start_loop:
    ; Iterate in supersample space (2× coordinates) to avoid conversion overhead.
    ; Use ssX as loop variable (0, 2, 4, ..., 46), derive outX when needed.
    ; ssXStart = outXMin * 2 (already in DOWNSAMPLE_X from @convert_bounds)
    lda DOWNSAMPLE_X
    asl
    sta SPAN_PIXEL_X        ; ssXStart
    ; ssXEnd = outXMax * 2
    lda DOWNSAMPLE_X_MAX
    asl
    sta SUBPIXEL_COUNT      ; Reuse SUBPIXEL_COUNT to store ssXEnd

@x_loop:
    ; Check loop condition: ssX < ssXEnd
    lda SPAN_PIXEL_X
    cmp SUBPIXEL_COUNT
    bcc @continue_loop      ; Continue if ssX < ssXEnd
    jmp @done_x             ; Exit if ssX >= ssXEnd
@continue_loop:

    ; Count how many of the 4 subpixels are inside spans.
    ; Hoist validity checks: check row0.valid once (not twice) and row1.valid once (not twice).
    ; On 6502: LDA + BEQ is 4 cycles. Hoisting saves 4-8 cycles per pixel.
    ldy #0                  ; count = 0

    ; Check both subpixels in row0 if valid (one validity check instead of two)
    lda SPAN_ROW0_VALID
    beq @check_row1         ; Skip row0 if invalid

    ; Check ssX in row0 - [X1, X2) exclusive end
    lda SPAN_PIXEL_X
    cmp SPAN_ROW0_X1
    bcc @check_r0_ssX1      ; ssX < X1
    cmp SPAN_ROW0_X2
    bcs @check_r0_ssX1      ; ssX >= X2
    iny                     ; count++
@check_r0_ssX1:

    ; Check ssX+1 in row0 - [X1, X2) exclusive end
    lda SPAN_PIXEL_X
    clc
    adc #1
    cmp SPAN_ROW0_X1
    bcc @check_row1         ; ssX+1 < X1
    cmp SPAN_ROW0_X2
    bcs @check_row1         ; ssX+1 >= X2
    iny                     ; count++

@check_row1:
    ; Check subpixels in row1 if valid (one validity check, with early exit at count>=3)
    lda SPAN_ROW1_VALID
    beq @apply_threshold    ; Skip row1 if invalid

    ; Check ssX in row1 - [X1, X2) exclusive end
    lda SPAN_PIXEL_X
    cmp SPAN_ROW1_X1
    bcc @check_r1_ssX1      ; ssX < X1
    cmp SPAN_ROW1_X2
    bcs @check_r1_ssX1      ; ssX >= X2
    iny                     ; count++
@check_r1_ssX1:

    ; Early exit: if count >= 3, skip 4th subpixel check
    cpy #3
    bcs @apply_threshold

    ; Check ssX+1 in row1 - [X1, X2) exclusive end
    lda SPAN_PIXEL_X
    assert_flag C, 0
    adc #1
    cmp SPAN_ROW1_X1
    bcc @apply_threshold    ; ssX+1 < X1
    cmp SPAN_ROW1_X2
    bcs @apply_threshold    ; ssX+1 >= X2
    iny                     ; count++

@apply_threshold:
    ; Only clear bits if count > 0 (pixel inside square)
    cpy #0
    bne @apply_mask
    jmp @next_x
@apply_mask:

    lda SPAN_PIXEL_X
    and #$0F
    tax
    lda mask_by_ssx,x
    eor #$FF
    sta DOWNSAMPLE_X_MAX
    lda SPAN_PIXEL_X
    lsr
    lsr
    lsr
    lsr
    tax
    lda DOWNSAMPLE_X_MAX
    and RND_EDGE_X0,x
    sta RND_EDGE_X0,x
    cpy #3
    bcc @next_x
    lda DOWNSAMPLE_X_MAX
    and SPAN_BITMASK_COL0,x
    sta SPAN_BITMASK_COL0,x

@next_x:
    ; Increment by 2 in supersample space.
    ; 6502: INX, INX (4 cycles) vs previous ASL + ADC (6 cycles) = 2 cycles saved.
    lda SPAN_PIXEL_X
    clc
    adc #2
    sta SPAN_PIXEL_X
    jmp @x_loop

@done_x_charset_only:
@done_x:
    lda BUILD_SLOT
    lsr
    sta RENDER_ROW_PTR + 1
    lda #0
    ror
    sta RENDER_ROW_PTR
    lda DOWNSAMPLE_Y
    sec
    sbc #1
    sta SPAN_TEMP
    asl
    adc SPAN_TEMP
    asl
    ora RENDER_ROW_PTR
    assert_flag C, 0
    adc #<PRECOMPUTED_FRAMES
    sta RENDER_ROW_PTR
    lda RENDER_ROW_PTR + 1
    adc #>PRECOMPUTED_FRAMES
    sta RENDER_ROW_PTR + 1

    ldy #5
@sprite:
    lda SPAN_BITMASK_COL0 - 3,y
    sta (RENDER_ROW_PTR),y
    dey
    cpy #2
    bne @sprite
@charset:
    lda RND_EDGE_X0,y
    sta (RENDER_ROW_PTR),y
    dey
    bpl @charset
    rts

.segment "RODATA"

; Mask lookup indexed by supersample coordinate (ssX & 15).
; Since ssX is always even (0, 2, 4, ..., 46), this directly maps ssX to mask
; without needing to divide by 2 first. Odd entries duplicate even for completeness.
mask_by_ssx:
    .byte $80, $80  ; ssX=0,1 → mask for bit 0
    .byte $40, $40  ; ssX=2,3 → mask for bit 1
    .byte $20, $20  ; ssX=4,5 → mask for bit 2
    .byte $10, $10  ; ssX=6,7 → mask for bit 3
    .byte $08, $08  ; ssX=8,9 → mask for bit 4
    .byte $04, $04  ; ssX=10,11 → mask for bit 5
    .byte $02, $02  ; ssX=12,13 → mask for bit 6
    .byte $01, $01  ; ssX=14,15 → mask for bit 7
