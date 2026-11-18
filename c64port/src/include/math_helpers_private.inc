; math_helpers_private.inc - Memory locations for math helper functions
; Shared between math_helpers.s and cube_render.s
.ifndef MATH_HELPERS_PRIVATE_INC
MATH_HELPERS_PRIVATE_INC = 1

; Memory locations for math operations (using absolute addressing)
; Located after render private vars to avoid conflicts
MATH_MUL_A_LO = $02CB       ; Multiplicand lo
MATH_MUL_A_HI = $02CC       ; Multiplicand hi
MATH_MUL_B = $02CD          ; Multiplier (8-bit)
MATH_PROD_B0 = $02CE        ; Product byte 0
MATH_PROD_B1 = $02CF        ; Product byte 1
MATH_PROD_B2 = $02D0        ; Product byte 2
MATH_SHIFT_LO = $02D1       ; Shifted value lo
MATH_SHIFT_HI = $02D2       ; Shifted value hi
MATH_SHIFT_TOP = $02D3      ; Shifted value top byte
.endif
