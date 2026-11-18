; render_private.inc - Private variables for render.s ONLY
; ABSOLUTE ADDRESSING ONLY - No zero page, No temps
.ifndef RENDER_PRIVATE_INC
RENDER_PRIVATE_INC = 1

; Character and sprite bytes of the output row being built
RND_EDGE_X0 = $0254              ; Column 0 char
RND_EDGE_X1 = $0255              ; Column 1 char
RND_EDGE_Y0 = $0256              ; Column 2 char
SPAN_BITMASK_COL0 = $0266        ; Column 0 sprite
SPAN_BITMASK_COL1 = $0267        ; Column 1 sprite
SPAN_BITMASK_COL2 = $0268        ; Column 2 sprite
SPAN_PIXEL_X = $0269             ; Current pixel X position

; The spans of the 2 supersample rows of the output row
SPAN_ROW0_X1 = $0297             ; Row 0 span start X (0-47)
SPAN_ROW0_X2 = $0298             ; Row 0 span end X (0-47)
SPAN_ROW1_X1 = $0299             ; Row 1 span start X (0-47)
SPAN_ROW1_X2 = $029A             ; Row 1 span end X (0-47)
SPAN_ROW0_VALID = $029B          ; Row 0 has a span (0/1)
SPAN_ROW1_VALID = $029C          ; Row 1 has a span (0/1)

; Downsampling state
DOWNSAMPLE_Y = $029D             ; Current output Y being processed
DOWNSAMPLE_X = $029E             ; Current output X being processed
SUBPIXEL_COUNT = $029F           ; Count of set subpixels (0-4)
SPAN_TEMP = $02A2                ; Temporary storage for inverted mask
DOWNSAMPLE_X_MAX = $02AD         ; Output X maximum bound (outXMax)
.endif
