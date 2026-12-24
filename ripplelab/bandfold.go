package main

import (
	"fmt"
	"strings"
)

const (
	foldBitmapSize   = 12 * 320
	foldCells        = bandCells * bandCells / 2
	foldIndexChunk   = foldCells / 2
	foldRowBytes     = bandCells * 8
	reverseBitsPage  = 0x07
	reversePairsPage = 0x40
	spriteSources    = 4
)

type unfoldJob struct {
	from, length, table, to int
}

func (study *bandStudy) folded() bool {
	return study.segment != 2
}

func (segment *demoSegment) storedIndices(bank int) ([]byte, []bool) {
	result := segment.indices(bank)
	skip := make([]bool, len(result))
	if segment.study.leftRightFolded() {
		for cell := range result {
			if cell%bandCells >= stripColumn {
				result[cell], skip[cell] = 0, true
			}
		}
	}
	return result, skip
}

func (segment *demoSegment) storedBitmap(area []byte) ([]byte, []bool) {
	study := segment.study
	result := append([]byte(nil), area...)
	if study.folded() {
		result = result[:foldBitmapSize]
	}
	skip := make([]bool, len(result))
	drop := func(from, to int) {
		for offset := from; offset < to; offset++ {
			result[offset], skip[offset] = 0, true
		}
	}
	for _, address := range segment.rebuiltSpriteRows() {
		if offset := address - bandBankA - bandBitmapOffset; offset+3 <= len(result) {
			drop(offset, offset+3)
		}
	}
	if study.leftRightFolded() {
		for row := 0; row < min(len(result)/320, bandCells); row++ {
			for column := study.keptColumns(row); column < bandCells; column++ {
				drop(row*320+64+column*8, row*320+72+column*8)
			}
		}
	}
	return result, skip
}

func (segment *demoSegment) rebuiltSpriteRows() []int {
	var rows []int
	if segment.study.leftRightFolded() {
		for _, job := range segment.rowJobs() {
			step := 3
			if job.table == 0 {
				step = -3
			}
			for row := 0; row < job.rows; row++ {
				rows = append(rows, job.to+step*row)
			}
		}
	}
	if segment.study.folded() {
		for _, job := range segment.underlay.unfoldJobs() {
			for offset := 0; offset < job.length; offset += 3 {
				rows = append(rows, job.to+offset)
			}
		}
	}
	return rows
}

func demoUnfoldSource(segments []*demoSegment) string {
	var source strings.Builder
	emit := func(format string, arguments ...any) {
		fmt.Fprintf(&source, format+"\n", arguments...)
	}
	emit("initreverse:\n ldx #0\n@entry:\n stx tmp\n ldy #8\n@bit:\n lsr tmp\n rol\n dey\n bne @bit\n sta REVBITS,x\n inx\n bne @entry\n rts")
	emit("unfold:\n stx segflags\n cpx #0\n bne @tables\n jsr clearlower\n@tables:\n ldx #0\n@entry:\n txa\n sta IDENTITY,x\n lda REVBITS,x\n and #$AA\n lsr\n sta tmp\n lda REVBITS,x\n and #$55\n asl\n ora tmp\n sta REVPAIRS,x\n inx\n bne @entry")
	emit(" ldx segflags\n lda foldflags,x\n sta segflags\n and #1\n bne @turned\n jmp leftright\n@turned:")
	emit(" ldx #0\n@move:\n lda indexa+%d,x\n sta indexb,x\n lda indexa+%d,x\n sta indexb+%d,x\n inx\n cpx #%d\n bne @move", foldCells, foldCells+foldIndexChunk, foldIndexChunk, foldIndexChunk)
	emit(" lda segflags\n and #2\n beq halfturn\n jsr leftright")
	emit("halfturn:")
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
	emit(" lda #0\n sta value\n jsr spritejobs\n lda #$80\n sta value\n jmp spritejobs")
	emit("spritejobs:\n ldx seg\n inx\n lda jobend,x\n sta savex\n lda jobfirst,x\n sta rows\n@job:\n ldx rows\n cpx savex\n beq @done\n lda joblen,x\n sta len\n lda jobtolo,x\n sta cd\n lda jobtohi,x\n clc\n adc value\n sta cd+1\n lda jobtable,x\n beq @zero\n sta mirrortable+2\n lda jobfromlo,x\n sta cs\n lda jobfromhi,x\n clc\n adc value\n sta cs+1\n jsr mirror\n jmp @next\n@zero:\n ldy len\n dey\n@clear:\n sta (cd),y\n dey\n bpl @clear\n@next:\n inc rows\n jmp @job\n@done:\n rts")
	emit(leftRightSource())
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
	var jobs []unfoldJob
	var first, last []int
	for _, segment := range segments {
		first = append(first, len(jobs))
		if segment.study.folded() {
			jobs = append(jobs, segment.underlay.unfoldJobs()...)
		}
		last = append(last, len(jobs))
	}
	if len(jobs) > 255 {
		panic(fmt.Sprintf("%d unfold jobs", len(jobs)))
	}
	emit("jobfirst: .byte %s\njobend: .byte %s", joinNumbers(first), joinNumbers(last))
	emit(rowJobTables(segments))
	for _, column := range []struct {
		name  string
		value func(job unfoldJob) int
	}{
		{"jobfromhi", func(job unfoldJob) int { return job.from >> 8 }},
		{"jobfromlo", func(job unfoldJob) int { return job.from & 255 }},
		{"joblen", func(job unfoldJob) int { return job.length }},
		{"jobtable", func(job unfoldJob) int { return job.table }},
		{"jobtohi", func(job unfoldJob) int { return job.to >> 8 }},
		{"jobtolo", func(job unfoldJob) int { return job.to & 255 }},
	} {
		values := make([]int, len(jobs))
		for index, job := range jobs {
			values[index] = column.value(job)
		}
		emit("%s: .byte %s", column.name, joinNumbers(values))
	}
	return source.String()
}

func (underlay *spriteUnderlay) unfoldJobs() []unfoldJob {
	const rows = 21
	var jobs []unfoldJob
	block := func(sprite, stripe int) int { return bandBankA + 64*bandSpriteBlock(sprite, stripe) }
	for sprite := 0; sprite < spriteSources; sprite++ {
		partner := underlay.mirrorPartner(sprite)
		table := reversePairsPage
		if multi, _ := underlay.spriteModes(); multi>>sprite&1 == 0 {
			table = reverseBitsPage
		}
		mirrorRow := imageSize/2 - 1 + sprite + partner
		for stripe := 0; stripe < bandStripes; stripe++ {
			sourceStripe := func(row int) int {
				source := mirrorRow - rows*stripe - row
				if source < 0 || source >= rows*bandStripes {
					return -1
				}
				return source / rows
			}
			for row := 0; row < rows; {
				from, end := sourceStripe(row), row+1
				for end < rows && sourceStripe(end) == from {
					end++
				}
				job := unfoldJob{length: 3 * (end - row), to: block(partner, stripe) + 3*row}
				if from >= 0 {
					job.from = block(sprite, from) + 3*(mirrorRow-rows*stripe-(end-1)-rows*from)
					job.table = table
				}
				jobs = append(jobs, job)
				row = end
			}
		}
	}
	return jobs
}
