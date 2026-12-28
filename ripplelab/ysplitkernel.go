package main

import (
	"fmt"
	"hash/crc32"
	"os"
	"sort"
	"strings"
)

const (
	kernelKinds   = 0x3A00
	kernelLines   = 0x3B00
	kernelD011    = 0x3C00
	kernelD017    = 0x3D00
	kernelD018    = 0x3DFF
	kernelSegment = 0x3F00
	kernelFrames  = 6
	recordEnd     = 0
	recordState   = 0x80
	recordStripe  = 2
	recordWrite   = 6

	kernelBankSize   = 21
	kernelColourCode = 0x0200
	kernelColourRows = 8
	kernelColours    = 0x3000
	kernelConstants  = kernelSegment + 32
	kernelCopy       = 0x2400
	kernelIndex      = 0x2800
	kernelPairs      = 0x3200
	kernelRing       = kernelSegment + 80
	kernelStartLine  = 16
)

type kernelRecord struct {
	kind, line, d011, d017, d018 int
}

func runYSplitKernel() {
	os.Setenv("RIPPLE_RS_SPRITEROWS", "2")
	segment := studySetting("RIPPLE_RS_SEGMENT", 1)
	scene := newTestScene(segment)
	scene.useBandBlocks()
	reuse := scene.reuseSprites()
	memory := make([]byte, 0x10000)
	scene.place(memory)
	if err := os.WriteFile("build/ysplit_kernel.s", []byte(scene.kernelSource()), 0o644); err != nil {
		panic(err)
	}
	program, err := assemble("build/ysplit_kernel.s", map[string]int{})
	if err != nil {
		panic(err)
	}
	if len(program.code) > kernelCopy-codeOrigin {
		panic("code overlaps the tables")
	}
	copy(memory[codeOrigin:], program.code)
	records := scene.placeTables(memory)
	scene.placeConstants(memory, reuse)
	path := fmt.Sprintf("build/ripple_split_segment%d_generic.prg", segment)
	if err := os.WriteFile(path, append([]byte{0x01, 0x08}, memory[0x0801:]...), 0o644); err != nil {
		panic(err)
	}
	fmt.Printf("segment %d: %d records, %d bytes of tables per segment, wrote %s\n", segment, records, records*5, path)
	table := reuse.table()
	fmt.Printf("code %d bytes, checksum %08X\n", len(program.code), crc32.ChecksumIEEE(program.code))
	fmt.Printf("sprite rows: %d of %d stored per bank; copy routine %d bytes, copy table %d bytes (%d packed), %d cycles (%.1f frames)\n", reuse.stored, reuse.shown, program.symbols["rebuildend"]-program.symbols["rebuild"], len(table), len(lz4Compress(table)), scene.rebuildCycles(memory, program.symbols), float64(scene.rebuildCycles(memory, program.symbols))/cyclesPerFrame)
	scene.verify(memory, program.symbols)
}

func (scene *testScene) rebuildCycles(memory []byte, symbols map[string]uint16) uint64 {
	machine := newMachine()
	machine.load(0x0801, memory[0x0801:])
	machine.cpu.PC = symbols["start"]
	machine.cpu.SP = 0xFF
	reach := func(address uint16) uint64 {
		for limit := 0; machine.cpu.PC != address && limit < stepLimit; limit++ {
			machine.step()
		}
		return machine.cpu.Cycles
	}
	before := reach(symbols["rebuild"])
	return reach(symbols["rebuilt"]) - before
}

func (scene *testScene) useBandBlocks() {
	indexOf := map[int]int{}
	for index := range scene.offsets {
		indexOf[scene.offsets[index]/64] = index
	}
	var data [2][][]byte
	for bank := range data {
		data[bank] = make([][]byte, 8*spritesDown)
		for column := 0; column < 8; column++ {
			for sprite := 0; sprite < spritesDown; sprite++ {
				number := scene.blocks[bank][0][sprite][column]
				for frame := range scene.blocks[bank] {
					if scene.blocks[bank][frame][sprite][column] != number {
						panic("the frames of a bank use different sprite blocks")
					}
				}
				data[bank][column*spritesDown+sprite] = scene.data[bank][indexOf[number]]
			}
		}
	}
	scene.data = data
	scene.offsets = make([]int, 8*spritesDown)
	for column := 0; column < 8; column++ {
		for sprite := 0; sprite < spritesDown; sprite++ {
			number := bandSpriteBlock(column, sprite)
			scene.offsets[column*spritesDown+sprite] = number * 64
			for bank := range scene.blocks {
				for frame := range scene.blocks[bank] {
					scene.blocks[bank][frame][sprite][column] = number
				}
			}
		}
	}
}

func (scene *testScene) records(frame int) ([]kernelRecord, int) {
	events, stripes := scene.events(frame)
	writes, synced := scene.memoryWrites(frame, stripes)
	busy := map[int]bool{}
	mark := func(line int) {
		for offset := -5; offset <= 2; offset++ {
			busy[line+offset] = true
		}
	}
	for _, event := range events {
		mark(event.line)
	}
	for line := range writes {
		mark(line)
	}
	changed := map[int]bool{}
	for _, event := range events {
		changed[event.line] = true
	}
	for line := range writes {
		changed[line] = true
	}
	for line := range synced {
		changed[line] = changed[line] || synced[line]
	}
	var lines []int
	for line, listed := range changed {
		if listed {
			lines = append(lines, line)
		}
	}
	sort.Ints(lines)
	var result []kernelRecord
	state := kernelRecord{kind: recordState, d011: scene.topControl(frame), d017: 0xFF, d018: scene.screens[0]<<4 | testMainBit}
	for _, line := range lines {
		var written []kernelRecord
		write := func(register, value int) {
			written = append(written, kernelRecord{kind: recordWrite, line: line - 1, d011: value, d017: register & 0xFF})
		}
		for _, event := range events {
			if event.line != line {
				continue
			}
			switch event.register {
			case 0xD011:
				state.d011 = event.value
				write(event.register, event.value)
			case 0xD017:
				state.d017 = event.value
				write(event.register, event.value)
			}
		}
		if value, found := writes[line]; found {
			state.d018 = value
			write(0xD018, value)
		}
		if !synced[line] {
			result = append(result, written...)
			continue
		}
		state.line = line - 1
		result = append(result, state)
	}
	for sprite := 1; sprite < spritesDown; sprite++ {
		line := stripes[sprite-1] + 3
		for busy[line] && line < stripes[sprite]-6 {
			line++
		}
		mark(line)
		result = append(result, kernelRecord{kind: recordStripe + sprite - 1, line: line - 1, d011: stripes[sprite] & 255})
	}
	sort.SliceStable(result, func(first, second int) bool { return result[first].line < result[second].line })
	return append(result, kernelRecord{kind: recordEnd}), stripes[0]
}

func (scene *testScene) placeTables(memory []byte) int {
	total := 0
	for frame := 0; frame < 3; frame++ {
		records, first := scene.records(frame)
		memory[kernelSegment+frame] = byte(total)
		memory[kernelSegment+3+frame] = byte(scene.topControl(frame))
		memory[kernelSegment+6+frame] = byte(first)
		for _, record := range records {
			memory[kernelKinds+total] = byte(record.kind)
			memory[kernelLines+total] = byte(record.line)
			memory[kernelD011+total] = byte(record.d011)
			memory[kernelD017+total] = byte(record.d017)
			memory[kernelD018+total] = byte(record.d018)
			total++
		}
	}
	if total > 256 {
		panic(fmt.Sprintf("%d records", total))
	}
	memory[kernelSegment+9] = byte(scene.screens[0]<<4 | testMainBit)
	for bank := 0; bank < 2; bank++ {
		for stripe := 0; stripe < spritesDown; stripe++ {
			memory[kernelSegment+10+bank*spritesDown+stripe] = byte(scene.screen(bank, stripe) >> 8)
		}
	}
	return total
}

func (scene *testScene) placeConstants(memory []byte, reuse *spriteReuse) {
	for bank := 0; bank < 2; bank++ {
		_, levels := scene.spriteColourRegisters(bank)
		positions, high := scene.underlay.spritePositions(bank)
		multi, expand := scene.underlay.spriteModes(bank)
		values := append(append(append([]int(nil), levels...), positions[:]...), high, multi, expand)
		for index, value := range values {
			memory[kernelConstants+bank*kernelBankSize+index] = byte(value)
		}
		for cell := 0; cell < cellCount; cell++ {
			memory[kernelPairs+bank*cellCount+cell] = byte(scene.stored.fore[bank][cell]*8 + scene.stored.back[bank][cell])
		}
	}
	for index := 0; index < 16; index++ {
		memory[kernelRing+index] = byte(bandPalette[index&7])
	}
	table := reuse.table()
	if len(table) > kernelIndex-kernelCopy {
		panic("copy table too large")
	}
	copy(memory[kernelCopy:], table)
}

func (scene *testScene) kernelSource() string {
	var source strings.Builder
	emit := func(format string, arguments ...any) {
		fmt.Fprintf(&source, format+"\n", arguments...)
	}
	emit(".zeropage\nrotation: .res 1\nframenumber: .res 1\nbank: .res 1\nfrom: .res 2\nto: .res 2\ntoplus: .res 2\ntominus: .res 2\ntable: .res 2\ntoblock: .res 1\ntooffset: .res 1\nhead: .res 1\nflags: .res 1\nrunend: .res 1\nbankpage: .res 1\nmultimask: .res 1\ncopytemp: .res 1\ncolourjump: .res 2\ntablow: .res 1\ntabhigh: .res 1\nlinepos: .res 2")
	exports := []string{"rebuild", "rebuildend", "rebuilt", "start", "frameloop"}
	for bank := 0; bank < 2; bank++ {
		for frame := 0; frame < 3; frame++ {
			exports = append(exports, fmt.Sprintf("top%d%d", bank, frame))
		}
	}
	emit(".export %s", strings.Join(exports, ", "))
	emit("KINDS = $%04X\nLINES = $%04X\nVALUE11 = $%04X\nVALUE17 = $%04X\nVALUE18 = $%04X\nSEGMENT = $%04X\nREVBITS = $%04X\nREVPAIRS = $%04X\nCOLOURS = $%04X\nCONSTANTS = $%04X\ncopytable = $%04X\nINDEX = $%04X\nPAIRS = $%04X\nRING = $%04X", kernelKinds, kernelLines, kernelD011, kernelD017, kernelD018, kernelSegment, reuseBitsTable, reusePairsTable, kernelColours, kernelConstants, kernelCopy, kernelIndex, kernelPairs, kernelRing)
	emit(".code\n.byte 0\n.word $080D\n.word 10\n.byte $9E, \"2064\", 0\n.word 0\n.res 3")
	emit("start:\n sei\n cld\n ldx #$FF\n txs\n lda #$35\n sta $01\n lda #0\n sta $D011\n jsr rebuild\nrebuilt:\n lda #$7F\n sta $DC0D\n sta $DD0D\n lda $DC0D\n lda $DD0D")
	emit(" lda #0\n sta $D020\n sta $D021\n sta $D015\n sta $D01D\n sta rotation\n sta framenumber\n lda #$96\n sta $DD00\n lda #$08\n sta $D016\n lda SEGMENT+9\n sta $D018\n lda #$%02X\n sta $D011", testControl|3)
	emit(" ldy #0\n jsr bankshapes\n lda #$FF\n sta $D017\n sta $D01B\n jsr patchstripes\n jsr generatecolours\n jsr expandpairs\n jsr buildcolours")
	for routine := 0; routine < 6; routine++ {
		emit(" lda #0\n ldy #%d\n jsr colour", routine)
	}
	emit("frameloop:\n:\n lda $D012\n cmp #%d\n bne :-\n bit $D011\n bmi :-", kernelStartLine)
	for _, label := range exports[5:] {
		emit("%s:", label)
	}
	emit(" ldx framenumber\n lda frameof,x\n tay\n lda bankof,x\n sta bank")
	emit(" lda SEGMENT+3,y\n sta $D011\n lda SEGMENT+9\n sta $D018\n lda #$FF\n sta $D017\n sta $D015")
	emit(" cpy #0\n beq :+\n jmp @stripe\n:\n ldx bank\n lda ddvalue,x\n sta $DD00\n ldy bankoffset,x")
	for index := 0; index < 10; index++ {
		register := 0xD025 + index
		emit(" lda CONSTANTS+%d,y\n clc\n adc rotation\n tax\n lda RING,x\n sta $%04X", index, register)
	}
	emit(" jsr bankshapes")
	emit("@stripe:\n ldx framenumber\n ldy frameof,x\n lda SEGMENT+6,y\n ldx bank\n beq @first\n tay\n jsr stripe10\n jmp @records\n@first:\n tay\n jsr stripe00")
	emit("@records:\n ldx framenumber\n ldy frameof,x\n ldx SEGMENT,y")
	emit("record:\n lda KINDS,x\n bpl notstate\n lda LINES,x\nwaitstate:\n cmp $D012\n bcs waitstate\nwritestate:")
	emit(" lda VALUE11,x\n sta $D011\n lda VALUE17,x\n sta $D017\n ldy VALUE18,x\n inx\n lda KINDS,x\n bpl leavestate")
	emit(" lda LINES,x\n sty $D018\n cmp $D012\n bcs waitstate\n jmp writestate\nleavestate:\n sty $D018\n jmp notstate")
	emit("notstate:\n cmp #%d\n bne notwrite\n lda LINES,x\n:\n cmp $D012\n bcs :-\n lda VALUE11,x\n ldy VALUE17,x\n sta $D000,y\n inx\n jmp record", recordWrite)
	emit("notwrite:\n cmp #%d\n bne stripe\n jmp frameend", recordEnd)
	emit("stripe:\n sec\n sbc #%d\n ldy bank\n beq @table\n clc\n adc #%d\n@table:\n tay\n lda stripelow,y\n sta @call+1\n lda stripehigh,y\n sta @call+2\n lda LINES,x\n:\n cmp $D012\n bcs :-\n ldy VALUE11,x\n@call:\n jsr $FFFF\n inx\n jmp record", recordStripe, spritesDown-1)
	emit("frameend:\n ldx framenumber\n ldy colourof,x\n lda rotation\n clc\n adc bank\n and #7\n jsr colour")
	emit(" inc framenumber\n lda framenumber\n cmp #%d\n bne @next\n lda #0\n sta framenumber\n lda rotation\n clc\n adc #1\n and #7\n sta rotation\n@next:\n jmp frameloop", kernelFrames)
	emit("colourof: .byte 3, 4, 5, 0, 1, 2\nbankoffset: .byte 0, %d", kernelBankSize)
	emit("bankshapes:")
	for column := 0; column < 8; column++ {
		emit(" lda CONSTANTS+%d,y\n sta $%04X", 10+column, 0xD000+2*column)
	}
	emit(" lda CONSTANTS+18,y\n sta $D010\n lda CONSTANTS+19,y\n sta $D01C\n lda CONSTANTS+20,y\n sta $D01D\n rts")
	colourSource(emit)
	for bank := 0; bank < 2; bank++ {
		for stripe := 0; stripe < spritesDown; stripe++ {
			emit("stripe%d%d:", bank, stripe)
			if bank == 1 {
				emit(" dec $01")
			}
			for column := 0; column < 8; column++ {
				emit(" lda #%d\n sta a:$%04X", bandSpriteBlock(column, stripe), 0x3F8+column)
			}
			if bank == 1 {
				emit(" inc $01")
			}
			for column := 0; column < 8; column++ {
				emit(" sty $%04X", 0xD001+2*column)
			}
			emit(" rts")
		}
	}
	patchStripesSource(emit)
	var low, high []string
	for bank := 0; bank < 2; bank++ {
		for stripe := 1; stripe < spritesDown; stripe++ {
			low = append(low, fmt.Sprintf("<stripe%d%d", bank, stripe))
			high = append(high, fmt.Sprintf(">stripe%d%d", bank, stripe))
		}
	}
	emit("stripelow: .byte %s\nstripehigh: .byte %s", strings.Join(low, ", "), strings.Join(high, ", "))
	emit("frameof: .byte 0, 1, 2, 0, 1, 2\nbankof: .byte 0, 0, 0, 1, 1, 1\nddvalue: .byte $96, $94")
	scene.reuseSource(emit)
	return source.String()
}

func colourSource(emit func(string, ...any)) {
	const cell, prefix, operand = 12, 4, 4
	emit("colour:\n tax\n lda colourlow,y\n sta colourjump\n sta @call+1\n lda colourhigh,y\n sta colourjump+1\n sta @call+2")
	emit(" txa\n lsr\n lsr\n clc\n adc #>COLOURS\n sta tabhigh\n txa\n and #3\n lsr\n ror\n ror\n and #$C0\n sta tablow")
	for row := 0; row < kernelColourRows; row++ {
		emit(" ldy #%d\n lda tablow\n sta (colourjump),y\n iny\n lda tabhigh\n sta (colourjump),y", prefix+row*cell+operand)
	}
	emit("@call:\n jsr $FFFF\n rts")
	colourGeneratorSource(emit)
	emit("expandpairs:\n lda #<PAIRS\n sta from\n lda #>PAIRS\n sta from+1\n lda #<INDEX\n sta to\n lda #>INDEX\n sta to+1\n jsr @bank\n lda #<(INDEX+$400)\n sta to\n lda #>(INDEX+$400)\n sta to+1")
	emit("@bank:\n ldx #24\n@row:\n ldy #23\n@cell:\n lda (from),y\n sta (to),y\n dey\n bpl @cell\n lda from\n clc\n adc #24\n sta from\n bcc :+\n inc from+1\n:\n lda to\n clc\n adc #40\n sta to\n bcc :+\n inc to+1\n:\n dex\n bne @row\n rts")
	emit("buildcolours:\n lda #<COLOURS\n sta to\n lda #>COLOURS\n sta to+1\n lda #0\n sta copytemp\n@rotation:\n ldy #0\n@entry:\n tya\n lsr\n lsr\n lsr\n clc\n adc copytemp\n tax\n lda RING,x\n asl\n asl\n asl\n asl\n sta tablow\n tya\n and #7\n clc\n adc copytemp\n tax\n lda RING,x\n ora tablow\n sta (to),y\n iny\n cpy #64\n bne @entry\n lda to\n clc\n adc #64\n sta to\n bcc :+\n inc to+1\n:\n inc copytemp\n lda copytemp\n cmp #8\n bne @rotation\n rts")
}

func colourGeneratorSource(emit func(string, ...any)) {
	const length = 106
	emit("generatecolours:\n lda #<%d\n sta to\n lda #>%d\n sta to+1\n ldx #0\n@routine:\n stx head\n lda bankscreens,x\n sta flags\n lda indexpages,x\n sta bankpage\n lda firstlow,x\n sta linepos\n lda firsthigh,x\n sta linepos+1\n lda #%d\n sta runend\n ldy #0", kernelColourCode, kernelColourCode, kernelColourRows)
	emit(" lda #$C6\n jsr put\n lda #$01\n jsr put\n lda #$A2\n jsr put\n lda #23\n jsr put")
	emit("@row:\n lda #$BC\n jsr put\n lda linepos\n jsr put\n lda linepos+1\n clc\n adc bankpage\n jsr put\n lda #$B9\n jsr put\n lda #0\n jsr put\n lda #>COLOURS\n jsr put")
	emit(" ldx flags\n jsr putstore\n inx\n jsr putstore\n lda linepos\n clc\n adc #40\n sta linepos\n bcc :+\n inc linepos+1\n:\n dec runend\n beq :+\n jmp @row\n:")
	for _, code := range []int{0xCA, 0x10, 0x9D, 0xE6, 0x01, 0x60} {
		emit(" lda #$%02X\n jsr put", code)
	}
	emit(" lda to\n clc\n adc #%d\n sta to\n bcc :+\n inc to+1\n:\n ldx head\n inx\n cpx #6\n beq :+\n jmp @routine\n:\n rts", length)
	emit("putstore:\n lda #$9D\n jsr put\n lda linepos\n clc\n adc #8\n jsr put\n lda linepos+1\n adc #0\n clc\n adc SEGMENT+10,x\nput:\n sta (to),y\n iny\n rts")
	var low, high, screens, pages, firstLow, firstHigh []string
	for bank := 0; bank < 2; bank++ {
		for third := 0; third < 3; third++ {
			address := kernelColourCode + length*len(low)
			low = append(low, fmt.Sprint(address&255))
			high = append(high, fmt.Sprint(address>>8))
			screens = append(screens, fmt.Sprint(bank*spritesDown))
			pages = append(pages, fmt.Sprint((kernelIndex+bank*0x400)>>8))
			offset := third * kernelColourRows * 40
			firstLow = append(firstLow, fmt.Sprint(offset&255))
			firstHigh = append(firstHigh, fmt.Sprint(offset>>8))
		}
	}
	emit("colourlow: .byte %s\ncolourhigh: .byte %s\nbankscreens: .byte %s", strings.Join(low, ", "), strings.Join(high, ", "), strings.Join(screens, ", "))
	emit("indexpages: .byte %s\nfirstlow: .byte %s\nfirsthigh: .byte %s", strings.Join(pages, ", "), strings.Join(firstLow, ", "), strings.Join(firstHigh, ", "))
}

func patchStripesSource(emit func(string, ...any)) {
	const firstOperand, betweenColumns = 4, 5
	emit("patchstripes:\n ldx #%d\n@stripe:\n lda allstripelow,x\n sta to\n lda allstripehigh,x\n sta to+1\n ldy pointeroperands,x\n lda #8\n sta copytemp\n lda SEGMENT+10,x\n clc\n adc #3\n@column:\n sta (to),y\n pha\n tya\n clc\n adc #%d\n tay\n pla\n dec copytemp\n bne @column\n dex\n bpl @stripe\n rts", 2*spritesDown-1, betweenColumns)
	var low, high []string
	var operands []int
	for bank := 0; bank < 2; bank++ {
		for stripe := 0; stripe < spritesDown; stripe++ {
			low = append(low, fmt.Sprintf("<stripe%d%d", bank, stripe))
			high = append(high, fmt.Sprintf(">stripe%d%d", bank, stripe))
			operands = append(operands, firstOperand+2*bank)
		}
	}
	emit("allstripelow: .byte %s\nallstripehigh: .byte %s\npointeroperands: .byte %s", strings.Join(low, ", "), strings.Join(high, ", "), joinNumbers(operands))
}
