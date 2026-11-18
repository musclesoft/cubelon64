; VIC-II initialization module
; Initializes VIC-II chip to known state for cubelon64

.include "include/vic.inc"

; C64 system addresses

.segment "CODE"

.export clear_vic
.proc clear_vic
    lda VIC_CTRL1
    bpl clear_vic
@wait:
    lda VIC_CTRL1
    bmi @wait
    lda #0
    sta VIC_BORDER
    sta VIC_CTRL1
@wait2:
    lda VIC_CTRL1
    bpl @wait2
    rts
.endproc

; ═══════════════════════════════════════════════════════════════════════════
; Initialize VIC-II chip to known state
; ═══════════════════════════════════════════════════════════════════════════
.export init_vic
.proc init_vic
    ; $D011 (VIC_CTRL1): Control register 1
    ; Bit 7: RST8 (9th bit of raster compare) = 0
    ; Bit 6: ECM (extended color mode) = 0
    ; Bit 5: BMM (bitmap mode) = 0
    ; Bit 4: DEN (display enable) = 0 until the end, where it is set at scanline $FF
    ; Bit 3: RSEL (25/24 row select) = 0 (24 rows, borders grow 4px inward)
    ; Bits 2-0: YSCROLL = 7 (shift display to show rows 0-23)
    ; Result: %00000111 = $07 (character mode, display off, 24 rows, scroll 7)
    lda #$07
    sta VIC_CTRL1

    ; $D016 (VIC_CTRL2): Control register 2
    ; Bits 7-6: unused
    ; Bit 5: RES (reset) = 0
    ; Bit 4: MCM (multicolor mode) = 0
    ; Bit 3: CSEL (40/38 column select) = 0 (38 columns)
    ; Bits 2-0: XSCROLL = 0
    ; Result: %00000000 = $00 (hires mode, 38 columns)
    lda #$00
    sta VIC_CTRL2

    ; $D018 (VIC_MEMPTR): Memory pointers
    ; Bits 7-4: Video matrix base (screen RAM): $4000 = bank + $0000 = offset 0
    ; Bits 3-1: Character pattern base: $6000 = bank + $2000 = offset 4
    ; Bit 0: unused
    ; Result: %00001000 = $08 (screen at +$0000, charset at +$2000)
    lda #$08
    sta VIC_MEMPTR

    ; $D020 (VIC_BORDER): Border color
    lda #COLOR_BLACK
    sta VIC_BORDER

    ; $D021 (VIC_BG0): Background color 0
    lda #COLOR_LIGHT_GREY
    sta VIC_BG0

    ; $D022-$D023: Background colors 1-2 (multicolor mode, not used)
    lda #COLOR_BLACK
    sta VIC_BG1
    sta VIC_BG2

    ; $D024: Background color 3 (extended color mode, not used)
    sta VIC_BG3

    ; $D012 (VIC_RASTER): Raster compare (for interrupts, not used)
    assert_reg A, #$00
    sta VIC_RASTER

    ; $D01A (VIC_IRQ_ENABLE): Interrupt enable - disable all VIC interrupts
    assert_reg A, #$00
    sta VIC_IRQ_ENABLE

    ; $D019 (VIC_IRQ_STATUS): Interrupt status - acknowledge any pending interrupts
    lda #$FF
    sta VIC_IRQ_STATUS

    ; $D01B (VIC_SPR_PRIORITY): Sprite-to-background priority
    ; 1 = sprite behind background, 0 = sprite in front
    ; Set all sprites (bits 0-7) behind background
    assert_reg A, #$FF
    sta VIC_SPR_PRIORITY

    ; $D01C (VIC_SPR_MULTICOLOR): Sprite multicolor mode
    ; 0 = hires, 1 = multicolor
    ; Set all sprites to hires mode
    lda #$00
    sta VIC_SPR_MULTICOLOR

    ; $D01D (VIC_SPR_EXPAND_X): Sprite X expansion (double width)
    ; 0 = normal, 1 = double width
    sta VIC_SPR_EXPAND_X

    ; $D01E (VIC_SPR_SPR_COLL): Sprite-to-sprite collision (read-only, clear by reading)
    lda VIC_SPR_SPR_COLL

    ; $D01F (VIC_SPR_BG_COLL): Sprite-to-background collision (read-only, clear by reading)
    lda VIC_SPR_BG_COLL

    ; $D017 (VIC_SPR_EXPAND_Y): Sprite Y expansion (double height)
    ; 0 = normal, 1 = double height
    assert_reg A, #$00
    sta VIC_SPR_EXPAND_Y

    ; $D010 (VIC_SPR_HI_X): Sprite X MSB (9th bit for X > 255)
    ; Will be set per-sprite during sprite positioning
    sta VIC_SPR_HI_X

    ; $D015 (VIC_SPR_ENABLE): Sprite enable register
    ; Will be set to $FF after sprite setup
    sta VIC_SPR_ENABLE

    ; $D027-$D02E: Sprite colors
    lda #COLOR_DARK_GREY
    ldx #8
@init_sprite_colors:
    dex
    sta VIC_SPR0_COLOR,x
    bne @init_sprite_colors

    ; $D800-$DBE7: Color RAM (1000 bytes for 40×25 screen)
    ; Set all screen colors to black
    assert_reg X, #0
    lda #COLOR_BLACK
@init_color_ram:
    sta COLOR,x
    sta COLOR+$100,x
    sta COLOR+$200,x
    sta COLOR+$2E8,x
    inx
    bne @init_color_ram

    ; Display on: from the next frame, so the screen stays black until everything is set
    lda #$FF
@wait_scanline:
    cmp VIC_RASTER
    bne @wait_scanline
    lda #$17
    sta VIC_CTRL1
    rts
.endproc
