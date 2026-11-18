; Math helper for the edge walk: the multiplication primitive of proto/cpu8

.include "include/shared_imports.inc"
.include "include/math_helpers_private.inc"

.segment "CODE"

; mul16x8: unsigned 16×8 → 24-bit result
; Input: MATH_MUL_A_LO/HI = 16-bit multiplicand
;        MATH_MUL_B = 8-bit multiplier
; Output: MATH_PROD_B0/B1/B2 = 24-bit product
; Uses shift-and-add algorithm with early exit
; Mirrors mul16x8 from proto/cpu8.go lines 215-254
.export mul16x8
mul16x8:
    ; Clear result
    lda #0
    sta MATH_PROD_B0
    sta MATH_PROD_B1
    sta MATH_PROD_B2

    ; Initialize shifted multiplicand (24-bit): starts at (aLo, aHi, 0)
    lda MATH_MUL_A_LO
    sta MATH_SHIFT_LO
    lda MATH_MUL_A_HI
    sta MATH_SHIFT_HI
    lda #0
    sta MATH_SHIFT_TOP

    ; 8 iterations
    ldx #8
@loop:
    ; Test LSB of multiplier (already in A from previous iteration or init)
    lsr MATH_MUL_B          ; Shift right, LSB → carry
    bcc @skip_add           ; If bit was 0, skip addition

    ; Add shifted multiplicand (24-bit) to result
    lda MATH_PROD_B0
    clc
    adc MATH_SHIFT_LO
    sta MATH_PROD_B0
    lda MATH_PROD_B1
    adc MATH_SHIFT_HI
    sta MATH_PROD_B1
    lda MATH_PROD_B2
    adc MATH_SHIFT_TOP
    sta MATH_PROD_B2

@skip_add:
    ; Check for early exit: if multiplier is now 0, we're done
    lda MATH_MUL_B
    beq mul16_done

    ; Shift multiplicand left (24-bit)
    asl MATH_SHIFT_LO
    rol MATH_SHIFT_HI
    rol MATH_SHIFT_TOP

    dex
    bne @loop

mul16_done:
    rts
