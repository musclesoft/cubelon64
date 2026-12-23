package main

import (
	"fmt"
	"slices"
	"strings"
)

const (
	foldBitmapSize = 12 * 320
	foldCells      = bandCells * bandCells / 2
	foldIndexChunk = foldCells / 2
	foldRowBytes   = bandCells * 8
	foldSpriteRows = 19 * 3
)

func (study *bandStudy) folded() bool {
	return study.segment == 1 || study.segment == 3
}

func halfTurnThresholds(threshold []float64) []float64 {
	paired := make([]float64, len(threshold))
	for index := range threshold {
		paired[index] = threshold[index] + threshold[len(threshold)-1-index]
	}
	order := append([]float64(nil), paired...)
	slices.Sort(order)
	order = slices.Compact(order)
	result := make([]float64, len(threshold))
	for index, value := range paired {
		position, _ := slices.BinarySearch(order, value)
		result[index] = (float64(position) + 0.5) / float64(len(order))
	}
	return result
}

func foldedBitmap(area []byte) []byte {
	result := append([]byte(nil), area[:foldBitmapSize]...)
	for row := 10; row < 12; row++ {
		clear(result[row*320 : row*320+64])
		clear(result[row*320+256 : row*320+320])
	}
	return result
}

func demoUnfoldSource() string {
	var source strings.Builder
	emit := func(format string, arguments ...any) {
		fmt.Fprintf(&source, format+"\n", arguments...)
	}
	emit("initreverse:\n ldx #0\n@entry:\n stx tmp\n ldy #8\n@bit:\n lsr tmp\n rol\n dey\n bne @bit\n sta REVBITS,x\n inx\n bne @entry\n rts")
	emit("unfold:\n cpx #0\n bne @tables\n jsr clearlower\n@tables:\n ldx #0\n@entry:\n txa\n sta IDENTITY,x\n lda REVBITS,x\n and #$AA\n lsr\n sta tmp\n lda REVBITS,x\n and #$55\n asl\n ora tmp\n sta REVPAIRS,x\n inx\n bne @entry")
	emit(" ldx #0\n@move:\n lda indexa+%d,x\n sta indexb,x\n lda indexa+%d,x\n sta indexb+%d,x\n inx\n cpx #%d\n bne @move", foldCells, foldCells+foldIndexChunk, foldIndexChunk, foldIndexChunk)
	emit(" lda #>IDENTITY\n sta mirrortable+2\n lda #%d\n sta len", foldIndexChunk)
	for _, table := range []string{"indexb", "indexa"} {
		for chunk := 0; chunk < 2; chunk++ {
			from := fmt.Sprintf("%s+%d", table, chunk*foldIndexChunk)
			to := fmt.Sprintf("%s+%d", table, foldCells+(1-chunk)*foldIndexChunk)
			emit(" lda #<(%s)\n sta cs\n lda #>(%s)\n sta cs+1\n lda #<(%s)\n sta cd\n lda #>(%s)\n sta cd+1\n jsr mirror", from, from, to, to)
		}
	}
	emit(" lda #>REVBITS\n sta mirrortable+2\n lda #%d\n sta len", foldRowBytes)
	for _, base := range []int{bandBankA, bandBankB} {
		from := base + bandBitmapOffset + 64
		to := from + 23*320
		emit(" lda #<$%04X\n sta cs\n lda #>$%04X\n sta cs+1\n lda #<$%04X\n sta cd\n lda #>$%04X\n sta cd+1\n lda #12\n sta rows\n@picture%d:\n jsr mirror\n clc\n lda cs\n adc #<320\n sta cs\n lda cs+1\n adc #>320\n sta cs+1\n sec\n lda cd\n sbc #<320\n sta cd\n lda cd+1\n sbc #>320\n sta cd+1\n dec rows\n bne @picture%d", from, from, to, to, base>>8, base>>8)
	}
	emit(" lda #>REVPAIRS\n sta mirrortable+2\n lda #0\n sta value\n jsr spritebank\n lda #$80\n sta value\n jmp spritebank")
	emit("spritebank:\n ldx #%d\n@block:\n stx rows\n lda #%d\n sta len\n lda blockfromlo,x\n sta cs\n lda blockfromhi,x\n clc\n adc value\n sta cs+1\n lda blocktolo,x\n sta cd\n lda blocktohi,x\n clc\n adc value\n sta cd+1\n jsr mirror\n ldx rows\n clc\n lda cd\n adc #%d\n sta cd\n bcc @tail\n inc cd+1\n@tail:\n lda blocktailhi,x\n beq @empty\n clc\n adc value\n sta cs+1\n lda blocktaillo,x\n sta cs\n lda #6\n sta len\n jsr mirror\n jmp @next\n@empty:\n ldy #5\n lda #0\n@zero:\n sta (cd),y\n dey\n bpl @zero\n@next:\n ldx rows\n dex\n bpl @block\n rts", 4*bandStripes-1, foldSpriteRows, foldSpriteRows)
	emit("mirror:\n lda cs\n sta mirrorfrom+1\n lda cs+1\n sta mirrorfrom+2\n lda cd\n sta mirrorto+1\n lda cd+1\n sta mirrorto+2\n ldy len\n dey\n ldx #0\nmirrorbyte:\nmirrorfrom:\n lda $FFFF,x\n sta mirrortable+1\nmirrortable:\n lda $0700\nmirrorto:\n sta $FFFF,y\n dey\n inx\n cpx len\n bne mirrorbyte\n rts")
	emit("clearlower:")
	for _, base := range []int{bandBankA, bandBankB} {
		start := base + bandBitmapOffset + foldBitmapSize
		pages := (8000 - foldBitmapSize) / 256
		emit(" lda #0\n ldx #0\n@page%d:", base>>8)
		for page := 0; page < pages; page++ {
			emit(" sta $%04X,x", start+page*256)
		}
		emit(" sta $%04X,x\n inx\n bne @page%d", base+bandBitmapOffset+8000-256, base>>8)
	}
	emit(" rts")
	var fromLow, fromHigh, tailLow, tailHigh, toLow, toHigh []int
	block := func(column, stripe int) int { return bandBankA + 64*bandSpriteBlock(column, stripe) }
	for column := 0; column < 4; column++ {
		for stripe := 0; stripe < bandStripes; stripe++ {
			from, to := block(column, bandStripes-1-stripe), block(7-column, stripe)
			fromLow, fromHigh = append(fromLow, from&255), append(fromHigh, from>>8)
			toLow, toHigh = append(toLow, to&255), append(toHigh, to>>8)
			tail := 0
			if stripe < bandStripes-1 {
				tail = block(column, bandStripes-2-stripe) + foldSpriteRows
			}
			tailLow, tailHigh = append(tailLow, tail&255), append(tailHigh, tail>>8)
		}
	}
	emit("blockfromlo: .byte %s\nblockfromhi: .byte %s", joinNumbers(fromLow), joinNumbers(fromHigh))
	emit("blocktaillo: .byte %s\nblocktailhi: .byte %s", joinNumbers(tailLow), joinNumbers(tailHigh))
	emit("blocktolo: .byte %s\nblocktohi: .byte %s", joinNumbers(toLow), joinNumbers(toHigh))
	return source.String()
}
