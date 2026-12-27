package main

import (
	"fmt"
	"slices"
	"strings"
)

const (
	reuseColumnRows = spritesDown * spriteDataRows
	reusePairsTable = 0x3900
	reuseBitsTable  = 0x3800
)

type spriteReuse struct {
	flipped []bool
	sources []*reuseSource
	stored  int
	shown   int
	used    []*reuseSource
}

type reuseRow struct {
	codes [2][12]int8
	quads []int
}

type reuseSource struct {
	codes [2][12]int8
	row   int
}

type reuseRun struct {
	codes   [][2][12]int8
	flip    bool
	length  int
	sources []*reuseSource
}

func (scene *testScene) reuseSprites() *spriteReuse {
	rows := scene.reuseRows()
	reuse := &spriteReuse{flipped: make([]bool, len(rows)), used: make([]*reuseSource, len(rows))}
	byQuad := map[[2]int][]*reuseSource{}
	byRow := map[int]*reuseSource{}
	for at := 0; at < len(rows); at++ {
		row := rows[at]
		if len(row.quads) == 0 {
			continue
		}
		reuse.shown++
		column := at / reuseColumnRows
		class := min(column, scene.underlay.mirrorPartner(column))
		var best reuseRun
		for _, quad := range row.quads {
			for _, candidate := range byQuad[[2]int{class, quad}] {
				for _, flip := range []bool{false, true} {
					for _, step := range []int{1, -1} {
						if run := scene.longestRun(rows, byRow, at, candidate.row, step, flip); run.length > best.length {
							best = run
						}
					}
				}
			}
		}
		if best.length > 0 {
			for offset, source := range best.sources {
				source.codes = best.codes[offset]
				reuse.used[at+offset], reuse.flipped[at+offset] = source, best.flip
				if offset > 0 && len(rows[at+offset].quads) > 0 {
					reuse.shown++
				}
			}
			at += best.length - 1
			continue
		}
		added := &reuseSource{codes: row.codes, row: at}
		byRow[at] = added
		reuse.sources = append(reuse.sources, added)
		reuse.stored++
		for _, quad := range row.quads {
			byQuad[[2]int{class, quad}] = append(byQuad[[2]int{class, quad}], added)
		}
	}
	scene.keepSources(reuse)
	return reuse
}

func (scene *testScene) longestRun(rows []*reuseRow, byRow map[int]*reuseSource, at, from, step int, flip bool) reuseRun {
	run := reuseRun{flip: flip}
	changed := map[*reuseSource][2][12]int8{}
	column := at / reuseColumnRows
	for offset := 0; offset == 0 || (at+offset)%spriteDataRows != 0; offset++ {
		source := byRow[from+offset*step]
		if source == nil || source.row/spriteDataRows != from/spriteDataRows {
			break
		}
		codes, found := changed[source]
		if !found {
			codes = source.codes
		}
		if !scene.takeRow(&codes, rows[at+offset], column, flip) {
			break
		}
		changed[source] = codes
		run.codes = append(run.codes, codes)
		run.sources = append(run.sources, source)
		if len(rows[at+offset].quads) > 0 {
			run.length = offset + 1
		}
	}
	run.codes, run.sources = run.codes[:run.length], run.sources[:run.length]
	return run
}

func (scene *testScene) reuseRows() []*reuseRow {
	rows := make([]*reuseRow, 8*reuseColumnRows)
	for at := range rows {
		rows[at] = &reuseRow{}
		for bank := range rows[at].codes {
			for unit := range rows[at].codes[bank] {
				rows[at].codes[bank][unit] = -1
			}
		}
	}
	links := &spriteLinks{study: scene.stored}
	for bank := 0; bank < 2; bank++ {
		for _, use := range scene.spriteUses(bank) {
			frame := use.frames[0]
			heights := scene.layout.heights[frame]
			line := scene.plan.Layouts[frame].P
			for index := 0; index < use.sprite*spriteDataRows && index < len(heights); index++ {
				line += heights[index]
			}
			for row := 0; row < spriteDataRows; row++ {
				index := use.sprite*spriteDataRows + row
				if index >= len(heights) {
					break
				}
				target := rows[use.column*reuseColumnRows+index]
				shown := false
				for unit := 0; unit < 12; unit++ {
					if use.shown[row*12+unit] {
						target.codes[bank][unit] = use.codes[row*12+unit]
						shown = true
					}
				}
				if shown {
					quad := scene.quadRow(frame, scene.layout.quads[frame][index], line, heights[index])
					canonical, _ := links.canonical(quad/2, 0)
					target.quads = append(target.quads, canonical)
				}
				line += heights[index]
			}
		}
	}
	for _, row := range rows {
		slices.Sort(row.quads)
		row.quads = slices.Compact(row.quads)
	}
	return rows
}

func (scene *testScene) takeRow(codes *[2][12]int8, row *reuseRow, column int, flip bool) bool {
	for bank := range codes {
		for unit, code := range row.codes[bank] {
			if code < 0 {
				continue
			}
			from := unit
			if flip {
				from, code = 11-unit, scene.mirrorCode(bank, column, code)
			}
			if codes[bank][from] >= 0 && codes[bank][from] != code {
				return false
			}
			codes[bank][from] = code
		}
	}
	return true
}

func (scene *testScene) mirrorCode(bank, column int, code int8) int8 {
	if multi, _ := scene.underlay.spriteModes(bank); multi>>column&1 == 0 {
		return code&1<<1 | code>>1
	}
	return code
}

func (scene *testScene) keepSources(reuse *spriteReuse) {
	for bank := range scene.data {
		for index := range scene.data[bank] {
			scene.data[bank][index] = make([]byte, 64)
		}
		for _, source := range reuse.sources {
			value := 0
			for _, code := range source.codes[bank] {
				value = value<<2 | int(max(code, 0))
			}
			start := 3 * (source.row % spriteDataRows)
			copy(scene.data[bank][source.row/spriteDataRows][start:start+3], []byte{byte(value >> 16), byte(value >> 8), byte(value)})
		}
	}
}

func (reuse *spriteReuse) table() []byte {
	var table []byte
	for at := 0; at < len(reuse.used); {
		end, step := at+1, 0
		if reuse.used[at] == nil {
			for end < len(reuse.used) && reuse.used[end] == nil && end%spriteDataRows != 0 {
				end++
			}
			table = append(table, byte(end-at))
			at = end
			continue
		}
		source := reuse.used[at].row
		for end < len(reuse.used) && reuse.used[end] != nil && reuse.flipped[end] == reuse.flipped[at] && end%spriteDataRows != 0 {
			delta := reuse.used[end].row - reuse.used[end-1].row
			if (delta != 1 && delta != -1) || (step != 0 && delta != step) || reuse.used[end].row/spriteDataRows != source/spriteDataRows {
				break
			}
			step = delta
			end++
		}
		head := 0x40 | (end - at)
		if step < 0 {
			head |= 0x20
		}
		offset := 3 * (source % spriteDataRows)
		if reuse.flipped[at] {
			offset |= 0x80
		}
		table = append(table, byte(head), byte(source/spriteDataRows), byte(offset))
		at = end
	}
	return append(table, 0)
}

func (scene *testScene) reuseSource(emit func(string, ...any), reuse *spriteReuse) {
	emit("rebuild:\n ldx #0\n stx REVBITS\n inx\nrbinit:\n txa\n lsr\n tay\n lda REVBITS,y\n ror\n sta REVBITS,x\n inx\n bne rbinit")
	emit("rbpairs:\n lda REVBITS,x\n and #$AA\n lsr\n sta copytemp\n lda REVBITS,x\n and #$55\n asl\n ora copytemp\n sta REVPAIRS,x\n inx\n bne rbpairs")
	emit(" jsr rbbank\n ldx #1")
	emit("rbbank:\n lda bankhigh,x\n sta bankpage\n lda multiof,x\n sta multimask\n lda #<copytable\n sta table\n lda #>copytable\n sta table+1\n lda #0\n sta toblock\n sta tooffset\nrbnext:\n ldy #0\n lda (table),y\n beq rbdone\n cmp #$40\n bcs rbcopy\n sta copytemp\n asl\n adc copytemp\n adc tooffset\n ldx #1\n jmp rbmove\nrbdone:\n rts\nrbcopy:\n sta head\n and #$1F\n sta copytemp\n asl\n adc copytemp\n adc tooffset\n sta runend\n iny\n lda (table),y\n tax\n iny\n lda (table),y\n sta flags")
	emit(" and #$7F\n clc\n adc blocklow,x\n sec\n sbc tooffset\n sta from\n lda blockhigh,x\n sbc #0\n clc\n adc bankpage\n sta from+1\n ldx toblock\n lda blocklow,x\n sta to\n lda blockhigh,x\n clc\n adc bankpage\n sta to+1\n ldy tooffset\n lda flags\n bmi rbmirror\n lda head\n and #$20\n bne rbdown")
	emit("rbup:\n lda (from),y\n sta (to),y\n iny\n lda (from),y\n sta (to),y\n iny\n lda (from),y\n sta (to),y\n iny\n cpy runend\n bne rbup\n jmp rbran")
	emit("rbdown:\n lda (from),y\n sta (to),y\n iny\n lda (from),y\n sta (to),y\n iny\n lda (from),y\n sta (to),y\n iny\n lda from\n sec\n sbc #6\n sta from\n bcs :+\n dec from+1\n:\n cpy runend\n bne rbdown\n jmp rbran")
	emit("rbmirror:\n lda to\n clc\n adc #2\n sta toplus\n lda to+1\n sta toplus+1\n lda to\n sec\n sbc #2\n sta tominus\n lda to+1\n sbc #0\n sta tominus+1\n lda columnbit,x\n and multimask\n beq :+\n lda #>REVPAIRS\n bne :++\n:\n lda #>REVBITS\n:\n ldx head\n cpx #$60\n bcs rbmirrordown")
	emit(" sta upa0+2\n sta upa1+2\n sta upa2+2\nrbmirrorup:\n lda (from),y\n tax\nupa0:\n lda REVBITS,x\n sta (toplus),y\n iny\n lda (from),y\n tax\nupa1:\n lda REVBITS,x\n sta (to),y\n iny\n lda (from),y\n tax\nupa2:\n lda REVBITS,x\n sta (tominus),y\n iny\n cpy runend\n bne rbmirrorup\n jmp rbran")
	emit("rbmirrordown:\n sta downa0+2\n sta downa1+2\n sta downa2+2\nrbmirrordownrow:\n lda (from),y\n tax\ndowna0:\n lda REVBITS,x\n sta (toplus),y\n iny\n lda (from),y\n tax\ndowna1:\n lda REVBITS,x\n sta (to),y\n iny\n lda (from),y\n tax\ndowna2:\n lda REVBITS,x\n sta (tominus),y\n iny\n lda from\n sec\n sbc #6\n sta from\n bcs :+\n dec from+1\n:\n cpy runend\n bne rbmirrordownrow")
	emit("rbran:\n ldx #3\n tya\nrbmove:\n cmp #63\n bcc :+\n inc toblock\n lda #0\n:\n sta tooffset\n txa\n clc\n adc table\n sta table\n bcc :+\n inc table+1\n:\n jmp rbnext")
	var low, high, bits []string
	for block := 0; block < 8*spritesDown; block++ {
		offset := bandSpriteBlock(block/spritesDown, block%spritesDown) * 64
		low = append(low, fmt.Sprint(offset&255))
		high = append(high, fmt.Sprint(offset>>8))
		bits = append(bits, fmt.Sprint(1<<(block/spritesDown)))
	}
	first, _ := scene.underlay.spriteModes(0)
	second, _ := scene.underlay.spriteModes(1)
	emit("blocklow: .byte %s\nblockhigh: .byte %s\ncolumnbit: .byte %s", strings.Join(low, ", "), strings.Join(high, ", "), strings.Join(bits, ", "))
	emit("bankhigh: .byte $%02X, $%02X\nmultiof: .byte %d, %d\nrebuildend:", testBanks[0]>>8, testBanks[1]>>8, first, second)
	emit("copytable:")
	table := reuse.table()
	for start := 0; start < len(table); start += 32 {
		var values []int
		for _, value := range table[start:min(start+32, len(table))] {
			values = append(values, int(value))
		}
		emit(" .byte %s", joinNumbers(values))
	}
}
