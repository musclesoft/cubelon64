package main

import (
	"fmt"
	"strings"
)

const spriteDataRows = 21

type rowJob struct {
	from, rows, table, to int
}

func leftRightSource() string {
	var source strings.Builder
	emit := func(format string, arguments ...any) {
		fmt.Fprintf(&source, format+"\n", arguments...)
	}
	emit("leftright:\n lda segflags\n and #1\n tax\n lda indexrows,x\n sta rows\n lda #<indexa\n sta cs\n lda #>indexa\n sta cs+1\n jsr mirrorcells\n lda #<indexb\n sta cs\n lda #>indexb\n sta cs+1\n lda segflags\n and #1\n tax\n lda indexrows,x\n sta rows\n jsr mirrorcells")
	for _, base := range []int{bandBankA, bandBankB} {
		start := base + bandBitmapOffset + 64
		emit(" lda #<$%04X\n sta cs\n lda #>$%04X\n sta cs+1\n jsr mirrorbank", start, start)
	}
	emit(" lda #0\n sta value\n jsr rowjobs\n lda #$80\n sta value\n jmp rowjobs")
	emit("mirrorcells:\n@row:\n lda #%d\n sta tmp\n ldy #0\n@cell:\n lda (cs),y\n pha\n iny\n dec tmp\n bne @cell\n ldy #%d\n@store:\n pla\n sta (cs),y\n iny\n cpy #%d\n bne @store\n clc\n lda cs\n adc #%d\n sta cs\n bcc @next\n inc cs+1\n@next:\n dec rows\n bne @row\n rts", stripColumn, stripColumn, bandCells, bandCells)
	emit("mirrorbank:\n lda segflags\n and #1\n tax\n lda pictureRows,x\n sta len\n ldx #0\n@row:\n stx rows\n jsr mirrorrow\n ldx rows\n inx\n cpx len\n bne @row\n rts")
	emit("mirrorrow:")
	for column := 0; column < stripColumn-1; column++ {
		emit(" lda cs\n clc\n adc #%d\n sta lrfrom%d+1\n lda cs+1\n adc #0\n sta lrfrom%d+2\n lda cs\n clc\n adc #%d\n sta lrto%d+1\n lda cs+1\n adc #0\n sta lrto%d+2", 8*column, column, column, 8*(bandCells-1-column), column, column)
	}
	emit(" ldy #7\nmrline:")
	for column := 0; column < stripColumn-1; column++ {
		emit("lrfrom%d:\n ldx $FFFF,y\n lda REVBITS,x\nlrto%d:\n sta $FFFF,y", column, column)
	}
	emit(" dey\n bmi mrnext\n jmp mrline\nmrnext:\n clc\n lda cs\n adc #<320\n sta cs\n lda cs+1\n adc #>320\n sta cs+1\n rts")
	emit("pictureRows: .byte %d, %d", bandCells, stripColumn-1)
	emit("rowjobs:\n ldx seg\n inx\n lda rowend,x\n sta savex\n lda rowfirst,x\n sta rows\nrjjob:\n ldx rows\n cpx savex\n bne rjrun\n rts\nrjrun:\n lda rowcount,x\n sta len\n lda rowfromlo,x\n sta cs\n lda rowfromhi,x\n clc\n adc value\n sta cs+1\n lda rowtolo,x\n sta cd\n lda rowtohi,x\n clc\n adc value\n sta cd+1\n lda rowtable,x\n beq rjflip\n sta lowtable+2\n sta midtable+2\n sta hightable+2\nrjmirrored:\n ldy #0\n lda (cs),y\n tax\nlowtable:\n lda $0700,x\n ldy #2\n sta (cd),y\n ldy #1\n lda (cs),y\n tax\nmidtable:\n lda $0700,x\n sta (cd),y\n iny\n lda (cs),y\n tax\nhightable:\n lda $0700,x\n ldy #0\n sta (cd),y\n jsr rownext\n clc\n lda cd\n adc #3\n sta cd\n bcc rjm1\n inc cd+1\nrjm1:\n dec len\n bne rjmirrored\n beq rjnext\nrjflip:\n ldy #2\n@byte:\n lda (cs),y\n sta (cd),y\n dey\n bpl @byte\n jsr rownext\n sec\n lda cd\n sbc #3\n sta cd\n bcs rjf1\n dec cd+1\nrjf1:\n dec len\n bne rjflip\nrjnext:\n inc rows\n jmp rjjob\nrjdone:\n rts\nrownext:\n clc\n lda cs\n adc #3\n sta cs\n bcc @done\n inc cs+1\n@done:\n rts")
	emit("indexrows: .byte %d, %d", bandCells, bandCells/2)
	return source.String()
}

func rowJobTables(segments []*demoSegment) string {
	var jobs []rowJob
	var first, last []int
	for _, segment := range segments {
		first = append(first, len(jobs))
		if segment.study.leftRightFolded() {
			jobs = append(jobs, segment.rowJobs()...)
		}
		last = append(last, len(jobs))
	}
	if len(jobs) > 255 {
		panic(fmt.Sprintf("%d row jobs", len(jobs)))
	}
	var source strings.Builder
	fmt.Fprintf(&source, "rowfirst: .byte %s\nrowend: .byte %s\n", joinNumbers(first), joinNumbers(last))
	for _, column := range []struct {
		name  string
		value func(job rowJob) int
	}{
		{"rowcount", func(job rowJob) int { return job.rows }},
		{"rowfromhi", func(job rowJob) int { return job.from >> 8 }},
		{"rowfromlo", func(job rowJob) int { return job.from & 255 }},
		{"rowtable", func(job rowJob) int { return job.table }},
		{"rowtohi", func(job rowJob) int { return job.to >> 8 }},
		{"rowtolo", func(job rowJob) int { return job.to & 255 }},
	} {
		values := make([]int, len(jobs))
		for index, job := range jobs {
			values[index] = column.value(job)
		}
		fmt.Fprintf(&source, "%s: .byte %s\n", column.name, joinNumbers(values))
	}
	return source.String()
}

func (segment *demoSegment) rowJobs() []rowJob {
	const total = spriteDataRows * bandStripes
	study, underlay := segment.study, segment.underlay
	address := func(sprite, row int) int {
		return bandBankA + 64*bandSpriteBlock(sprite, row/spriteDataRows) + 3*(row%spriteDataRows)
	}
	var jobs []rowJob
	add := func(sprite, partner, row, source, table int) {
		jobs = append(jobs, rowJob{from: address(sprite, source), rows: 1, table: table, to: address(partner, row)})
	}
	for sprite := 0; sprite < 8; sprite++ {
		if underlay.spriteShape(0, sprite).x >= imageSize/2 {
			continue
		}
		if study.folded() {
			mirrorRow := imageSize/2 - 1 + 2*sprite
			for source := max(0, mirrorRow-total+1); source < imageSize/4+sprite; source++ {
				if row := mirrorRow - source; row >= imageSize/4+sprite {
					add(sprite, sprite, row, source, 0)
				}
			}
			continue
		}
		partner := underlay.mirrorPartner(sprite)
		table := reversePairsPage
		if multi, _ := underlay.spriteModes(0); multi>>sprite&1 == 0 {
			table = reverseBitsPage
		}
		for row := 0; row < total; row++ {
			if source := row - (partner - sprite); source >= 0 && source < total {
				add(sprite, partner, row, source, table)
			}
		}
	}
	return mergeRowJobs(jobs)
}

func mergeRowJobs(jobs []rowJob) []rowJob {
	var result []rowJob
	for _, job := range jobs {
		if count := len(result); count > 0 {
			last := &result[count-1]
			direction := 3
			if job.table == 0 {
				direction = -3
			}
			if last.table == job.table && job.from == last.from+3*last.rows && job.to == last.to+direction*last.rows {
				last.rows++
				continue
			}
		}
		result = append(result, job)
	}
	return result
}
