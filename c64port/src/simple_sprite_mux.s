; simple_sprite_mux.s - The sprite multiplexer for tiles that fit the 21 rows of a sprite
;
; The tiles of this multiplexer use the rows 1-21 (the marching cubes' squares 1-17), so a standard
; sprite that starts on the band's second line is enough: its 21 rows show the tile rows 1-21, and
; the three lines left in the 24 of the band are the gap in which one raster interrupt per band
; moves the 8 sprites to the next band and sets their pointers (see simple_sprite_mux.inc). There is
; no Y expansion, no partner sprite data and no switching of the screens: every band is shown from
; screen A, whose chars must be those of all bands, and the sprite pointer of each band is written
; into its pointer row. The sprite data of this multiplexer holds the tile row r in the sprite row
; r - 1, the gapless one's in the sprite row r. The marching cubes' sprites (SPRITE and SPRITE_REVERSE)
; are written in the gapless layout by show_images and in this one by animate.s, and the multiplexer
; follows the layout: show_images switches to the gapless one, and the cubes' return renders the squares again.
;
; The other scenes keep the gapless multiplexer of square_sprite_mux.s, which shows all 24 rows of a
; tile. mux_select switches between the two before each frame of the main loop.

.include "include/vic.inc"
.include "simple_sprite_mux.inc"

.segment "BSS"

SIMPLE_BAND: .res 1                 ; The band the sprites move to at the next interrupt
SIMPLE_POINTERS: .res BANDS * 8     ; The pointer of sprite k in band b: SIMPLE_POINTERS + 8 * k + b
MUX_SIMPLE: .res 1                  ; Nonzero while the simple multiplexer runs
MUX_DISSOLVE: .res 1                ; Nonzero from the frame before the flower's dissolve (flower_dissolve_tick sets it)

.segment "CODE"

.import sequencer_shows_cubes: absolute
.import sequencer_shows_cube3d: absolute
.import CUBE_SQUARE_POINTER: absolute
.import irq_use_simple: absolute
.import irq_use_gapless: absolute
.import copy_frame_to_charset: absolute

.export mux_select
.export SIMPLE_POINTERS
.export MUX_DISSOLVE
.export simple_mux_init
.export fill_marching_pointers
.export enter_gapless_mux
.export enter_simple_mux
.export render_marching_rest

; ─── Start with the gapless multiplexer, which the caller sets up ────────────
; Modifies: A

.proc simple_mux_init
    assert_reg A, #0
    sta MUX_DISSOLVE
    sta MUX_SIMPLE
    sta SIMPLE_BAND
    rts
.endproc

; ─── Run the simple multiplexer when the tiles of the frame to come need it ─
; The main loop calls this at the start of its step, in the vertical blank: the sprites wait
; at band 0 then, and no sprite is shown until its first line. The gapless multiplexer takes
; over from the first tile of a scene it shows (show_images), so the held picture of the
; simple one stays as it is until then.
; Modifies: A, X, Y
.proc mux_select
    jsr sequencer_shows_cubes
    bne @simple
    lda MUX_DISSOLVE
    beq @done
@simple:
    lda MUX_SIMPLE
    bne @done
    jmp enter_simple_mux
@done:
    rts
.endproc

; ─── Switch to the simple multiplexer ────────────────────────────────────────
; The marching cubes' bands alternate between the normal and the mirrored sprite.
.proc enter_simple_mux
    sei
    jsr irq_use_simple
    jsr fill_simple_pointers

    ldx #7
@pointer:
    txa
    asl
    asl
    asl
    tay
    lda SIMPLE_POINTERS,y
    sta POINTERS_A,x
    dex
    bpl @pointer

    lda #SIMPLE_FIRST_Y
    jsr sprite_set_y
    lda #0
    sta VIC_SPR_EXPAND_Y
    lda #FIRST_MEMPTR
    sta VIC_MEMPTR
    lda #1
    sta SIMPLE_BAND
    sta MUX_SIMPLE
    sta VIC_IRQ_STATUS
    lda #SIMPLE_FIRST_Y + SIMPLE_IRQ_OFFSET
    sta VIC_RASTER
    cli
    rts
.endproc

; ─── The Y of the sprites in each band: the interrupt of a band is SIMPLE_IRQ_OFFSET lines below ──
simple_band_y:
    .byte SIMPLE_FIRST_Y, SIMPLE_FIRST_Y + BAND_HEIGHT, SIMPLE_FIRST_Y + 2 * BAND_HEIGHT, SIMPLE_FIRST_Y + 3 * BAND_HEIGHT
    .byte SIMPLE_FIRST_Y + 4 * BAND_HEIGHT, SIMPLE_FIRST_Y + 5 * BAND_HEIGHT, SIMPLE_FIRST_Y + 6 * BAND_HEIGHT, SIMPLE_FIRST_Y + 7 * BAND_HEIGHT

; ─── The pointers of all bands and sprites: the rotating cubes' square, the marching cubes' alternating ──
; Modifies: A, X
.proc fill_simple_pointers
    lda MUX_DISSOLVE
    beq @cubes
    rts
@cubes:
    jsr sequencer_shows_cube3d
    bne @rings
    jmp fill_marching_pointers
@rings:
    ldx #BANDS * 8 - 1
    lda #CUBE_SQUARE_POINTER
@ring:
    sta SIMPLE_POINTERS,x
    dex
    bpl @ring
    rts
.endproc

; ─── The marching cubes' pointers: the bands alternate between the normal and the mirrored sprite ──
; Modifies: A, X
.proc fill_marching_pointers
    ldx #BANDS - 1
@band:
    txa
    and #1
    asl
    ora #SPRITE_POINTER_NORMAL
    sta SIMPLE_POINTERS+0,x
    sta SIMPLE_POINTERS+8,x
    sta SIMPLE_POINTERS+16,x
    sta SIMPLE_POINTERS+24,x
    sta SIMPLE_POINTERS+32,x
    sta SIMPLE_POINTERS+40,x
    sta SIMPLE_POINTERS+48,x
    sta SIMPLE_POINTERS+56,x
    dex
    bpl @band
    rts
.endproc

; ─── Render the squares the marching cubes rest in, over what the screen and the sprites hold ──
; The tile of the gapless layout before it has chars in the rows this one leaves empty (0 and 18-23) and sprite rows
; 17-20 that are not empty, so they are made black first; animate.s then writes the rows 1-17.
.proc render_marching_rest
    lda #$FF
    ldy #95
@chars:
    sta CHARSET,y
    sta CHARSET + 96,y
    dey
    bpl @chars
    ldx #11
@sprites:
    sta SPRITE + 51,x
    sta SPRITE_REVERSE + 51,x
    dex
    bpl @sprites
    lda #MARCHING_REST_FRAME
    sta FRAME
    jmp copy_frame_to_charset
.endproc

; ─── Switch back to the gapless multiplexer if the simple one runs ───────────
; Called by show_images, whose sprites are in the gapless layout
; Modifies: A, X
.proc enter_gapless_mux
    lda MUX_SIMPLE
    beq @done
    sei
    jsr irq_use_gapless
    jsr sprite_multiplex_init
    lda #0
    sta MUX_SIMPLE
    cli
@done:
    rts
.endproc
