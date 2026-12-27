package main

import (
	"bytes"
	"compress/flate"
	"fmt"
	"image"
	"image/png"
	"os"
	"sort"
	"strings"
)

const (
	bandBankA        = 0x4000
	bandBankB        = 0xC000
	bandBitmapOffset = 0x2000
	bandFirstRaster  = 51
	bandStripes      = 5
	bandStripeLines  = 42
	bandCells        = 24
)

var (
	bandPalette = [8]int{uphillColours[0], uphillColours[1], uphillColours[2], uphillColours[3], uphillColours[4], downhillColours[3], downhillColours[2], downhillColours[1]}
	bandBanks   = [2]int{bandBankA, bandBankB}
)

type bandEvent struct {
	column, line, stripe int
}

func runBandPRG() {
	if os.Getenv("RIPPLE_RS_SPRITEROWS") == "" {
		os.Setenv("RIPPLE_RS_SPRITEROWS", "2")
	}
	study := &bandStudy{bands: 8, cellColors: 2, segment: studySetting("RIPPLE_RS_SEGMENT", 1)}
	study.load()
	underlay, levels := study.buildChosenUnderlay()
	fmt.Printf("with sprite underlay: %s\n", study.score(levels))
	memory := make([]byte, 0x10000)
	study.placeBanks(memory, underlay)
	source := bandSource(study, underlay)
	if err := os.WriteFile("build/band_prg.s", []byte(source), 0o644); err != nil {
		panic(err)
	}
	program, err := assemble("build/band_prg.s", map[string]int{})
	if err != nil {
		panic(err)
	}
	copy(memory[codeOrigin:], program.code)
	path := fmt.Sprintf("build/ripple_bands_segment%d.prg", study.segment)
	if study.paired() {
		path = fmt.Sprintf("build/ripple_bands_segment%d_paired.prg", study.segment)
	}
	if study.symmetric() {
		path = fmt.Sprintf("build/ripple_bands_segment%d_symmetric.prg", study.segment)
	}
	if err := os.WriteFile(path, append([]byte{0x01, 0x08}, memory[0x0801:]...), 0o644); err != nil {
		panic(err)
	}
	fmt.Printf("code %d bytes, wrote %s (%d bytes)\n", len(program.code), path, len(memory)-0x0801+2)
	study.sizeReport(memory, underlay)
	study.verifyBandPRG(memory, program.symbols, levels)
}

func (study *bandStudy) placeBanks(memory []byte, underlay *spriteUnderlay) {
	for bank := 0; bank < 2; bank++ {
		base := bandBanks[bank]
		for cell := 0; cell < bandCells*bandCells; cell++ {
			cellX, cellY := cell%bandCells, cell/bandCells
			for line := 0; line < 8; line++ {
				value := byte(0)
				for column := 0; column < 8; column++ {
					if study.bits[bank][(cellY*8+line)*imageSize+cellX*8+column] {
						value |= 0x80 >> uint(column)
					}
				}
				memory[base+bandBitmapOffset+((cellY*40)+8+cellX)*8+line] = value
			}
		}
		for column := 0; column < 8; column++ {
			for stripe := 0; stripe < bandStripes; stripe++ {
				address := base + bandSpriteBlock(column, stripe)*64
				top := bandStripeTop(column, stripe)
				for row := 0; row < 21; row++ {
					line := top + 2*row
					packed := underlay.spriteRow(bank, column, line)
					memory[address+row*3], memory[address+row*3+1], memory[address+row*3+2] = byte(packed>>16), byte(packed>>8), byte(packed)
				}
			}
		}
	}
}

func bandSpriteBlock(column, stripe int) int {
	number := column*bandStripes + stripe
	return bandBitmapOffset/64 + number/2*5 + number%2*4
}

func bandStripeTop(column, stripe int) int {
	return -2*column + bandStripeLines*stripe
}

func bandEvents() [][]bandEvent {
	var events []bandEvent
	for column := 0; column < 8; column++ {
		for stripe := 1; stripe < bandStripes; stripe++ {
			events = append(events, bandEvent{column, bandFirstRaster + bandStripeTop(column, stripe) - 1, stripe})
		}
	}
	sort.Slice(events, func(first, second int) bool {
		if events[first].line != events[second].line {
			return events[first].line < events[second].line
		}
		return events[first].column < events[second].column
	})
	var clusters [][]bandEvent
	for index, event := range events {
		if index == 0 || event.line-events[index-1].line >= 24 {
			clusters = append(clusters, nil)
		}
		clusters[len(clusters)-1] = append(clusters[len(clusters)-1], event)
	}
	return clusters
}

func bandSource(study *bandStudy, underlay *spriteUnderlay) string {
	var source strings.Builder
	emit := func(format string, arguments ...any) {
		fmt.Fprintf(&source, format+"\n", arguments...)
	}
	emit(".zeropage")
	emit(".exportzp step, framecount, remapflag, target")
	for _, name := range []string{"step", "phase", "remapflag", "target", "rot", "bankx", "bank8", "rows", "framecount", "tmp", "value", "fbase", "fcount"} {
		emit("%s: .res 1", name)
	}
	for _, name := range []string{"idp", "scp", "irqnext"} {
		emit("%s: .res 2", name)
	}
	emit("TAB = $0200\nHI8 = $0240\nLO8 = $0248\nSCREENA = $%04X\nSCREENB = $%04X\nPTRA = SCREENA + $3F8\nPTRB = SCREENB + $3F8", bandBankA, bandBankB)
	emit(".export start, mainloop, remapstep")
	emit(".code\n.byte 0\n.word $080D\n.word 10\n.byte $9E, \"2064\", 0\n.word 0\n.res 3")
	emit("start:\n sei\n cld\n ldx #$FF\n txs\n lda #$35\n sta $01\n lda #0\n sta $D020\n sta $D021\n sta step\n sta remapflag\n sta framecount\n lda #3\n sta phase")
	emit(" lda #$7F\n sta $DC0D\n sta $DD0D\n lda $DC0D\n lda $DD0D\n lda #$96\n sta $DD00\n lda #$08\n sta $D016\n lda #$08\n sta $D018\n lda #$3B\n sta $D011")
	multi, expand := underlay.spriteModes(0)
	positions, high := underlay.spritePositions(0)
	emit(" lda #$FF\n sta $D015\n sta $D017\n sta $D01B\n lda #$%02X\n sta $D01C\n lda #$%02X\n sta $D01D\n lda #$%02X\n sta $D010", multi, expand, high)
	for column := 0; column < 8; column++ {
		emit(" lda #%d\n sta $%04X", positions[column], 0xD000+2*column)
	}
	emit(" jsr framesprites\n jsr spritecolours\n lda #0\n jsr remapstep\n lda #1\n jsr remapstep\n jsr installirq")
	emit("mainloop:\n lda remapflag\n beq mainloop\n lda target\n jsr remapstep\n lda #0\n sta remapflag\n jmp mainloop")
	emit("remapstep:\n tax\n and #1\n sta bankx\n txa\n lsr\n and #7\n sta rot\n ldx #7\n@pal:\n txa\n clc\n adc rot\n and #7\n tay\n lda pal,y\n sta LO8,x\n asl\n asl\n asl\n asl\n sta HI8,x\n dex\n bpl @pal")
	emit(" lda #7\n sta fcount\n@f:\n ldx fcount\n lda HI8,x\n sta tmp\n txa\n asl\n asl\n asl\n sta fbase\n ldy #7\n@b:\n lda LO8,y\n ora tmp\n sta value\n tya\n ora fbase\n tax\n lda value\n sta TAB,x\n dey\n bpl @b\n dec fcount\n bpl @f")
	emit(" lda bankx\n bne @bankb\n lda #<indexa\n sta idp\n lda #>indexa\n sta idp+1\n lda #<(SCREENA+8)\n sta scp\n lda #>(SCREENA+8)\n sta scp+1\n jmp @go\n@bankb:\n lda #<indexb\n sta idp\n lda #>indexb\n sta idp+1\n lda #<(SCREENB+8)\n sta scp\n lda #>(SCREENB+8)\n sta scp+1")
	emit("@go:\n lda #24\n sta rows\n@row:\n ldy #23\n@cell:\n lda (idp),y\n tax\n lda TAB,x\n sta (scp),y\n dey\n bpl @cell\n clc\n lda idp\n adc #24\n sta idp\n lda idp+1\n adc #0\n sta idp+1\n clc\n lda scp\n adc #40\n sta scp\n lda scp+1\n adc #0\n sta scp+1\n dec rows\n bne @row\n rts")
	emit("spritecolours:\n lda step\n lsr\n and #7\n sta rot\n lda step\n and #1\n sta bankx\n asl\n asl\n asl\n sta bank8\n ldx bankx")
	for slot, register := range []int{0xD025, 0xD026} {
		emit(" lda shared%d,x\n clc\n adc rot\n and #7\n tay\n lda pal,y\n sta $%04X", slot, register)
	}
	for column := 0; column < 8; column++ {
		emit(" ldx bank8\n lda own+%d,x\n clc\n adc rot\n and #7\n tay\n lda pal,y\n sta $%04X", column, 0xD027+column)
	}
	emit(" rts")
	emit("framesprites:")
	for column := 0; column < 8; column++ {
		emit(" lda #%d\n sta $%04X\n lda #%d\n sta PTRA+%d\n sta PTRB+%d", bandFirstRaster+bandStripeTop(column, 0)-1, 0xD001+2*column, bandSpriteBlock(column, 0), column, column)
	}
	emit(" rts")
	exit := func(next string, line int, control int) {
		emit(" lda #<%s\n sta irqnext\n lda #>%s\n sta irqnext+1\n lda #%d\n sta $D012\n lda #$%02X\n sta $D011\n lda #1\n sta $D019\n pla\n tay\n pla\n tax\n pla\n rti", next, next, line, control)
	}
	clusters := bandEvents()
	emit("irqframe:\n inc framecount\n dec phase\n bne @sprites\n lda #3\n sta phase\n lda step\n clc\n adc #1\n and #15\n sta step\n and #1\n tax\n lda ddvalue,x\n sta $DD00\n jsr spritecolours\n lda step\n clc\n adc #1\n and #15\n sta target\n lda #1\n sta remapflag\n@sprites:\n jsr framesprites")
	exit("irqc0", clusters[0][0].line-3, 0x3B)
	label := 0
	for number, cluster := range clusters {
		emit("irqc%d:", number)
		for _, event := range cluster {
			emit("ew%d:\n lda $D012\n cmp #%d\n bne ew%d\n lda #%d\n sta PTRA+%d\n sta PTRB+%d\n lda #%d\n sta $%04X", label, event.line, label, bandSpriteBlock(event.column, event.stripe), event.column, event.column, event.line, 0xD001+2*event.column)
			label++
		}
		if number == len(clusters)-1 {
			exit("irqframe", 10, 0xBB)
		} else {
			exit(fmt.Sprintf("irqc%d", number+1), clusters[number+1][0].line-3, 0x3B)
		}
	}
	emit("irqtrampoline:\n pha\n txa\n pha\n tya\n pha\n jmp (irqnext)")
	emit("installirq:\n ldx #7\n@copy:\n lda irqtrampoline,x\n sta $0130,x\n dex\n bpl @copy\n lda #$30\n sta $FFFE\n lda #$01\n sta $FFFF\n lda #<irqframe\n sta irqnext\n lda #>irqframe\n sta irqnext+1\n lda #10\n sta $D012\n lda #$BB\n sta $D011\n lda #1\n sta $D019\n sta $D01A\n cli\n rts")
	emit("pal: .byte %s\nddvalue: .byte $96, $94", joinNumbers(bandPalette[:]))
	for slot := 0; slot < 2; slot++ {
		emit("shared%d: .byte %d, %d", slot, underlay.shared[0][slot], underlay.shared[1][slot])
	}
	emit("own: .byte %s, %s", joinNumbers(underlay.own[0][:]), joinNumbers(underlay.own[1][:]))
	return source.String() + bandIndexTables(study)
}

func joinNumbers(values []int) string {
	text := make([]string, len(values))
	for index, value := range values {
		text[index] = fmt.Sprint(value)
	}
	return strings.Join(text, ", ")
}

func bandIndexTables(study *bandStudy) string {
	var source strings.Builder
	for bank, name := range []string{"indexa", "indexb"} {
		fmt.Fprintf(&source, "%s:\n", name)
		for row := 0; row < bandCells; row++ {
			values := make([]int, bandCells)
			for column := range values {
				cell := row*bandCells + column
				values[column] = study.fore[bank][cell]*8 + study.back[bank][cell]
			}
			fmt.Fprintf(&source, " .byte %s\n", joinNumbers(values))
		}
	}
	return source.String()
}

func (study *bandStudy) verifyBandPRG(memory []byte, symbols map[string]uint16, levels [2][]int) {
	machine := newMachine()
	machine.vic.Recording = true
	machine.load(0x0801, memory[0x0801:])
	machine.cpu.PC = symbols["start"]
	machine.cpu.SP = 0xFF
	frameAddress, stepAddress, flagAddress := symbols["framecount"], symbols["step"], symbols["remapflag"]
	last := machine.memory.RAM[frameAddress]
	lastFlag := byte(0)
	var flagStart, longest uint64
	frames := 0
	snapshots := map[int][]int{}
	mismatches := map[int]int{}
	idle, started := uint64(0), uint64(0)
	for machine.cpu.Cycles < 20_000_000 && frames < 70 {
		before, pc := machine.cpu.Cycles, machine.cpu.PC
		machine.step()
		if frames >= 6 {
			if started == 0 {
				started = before
			}
			if pc == symbols["mainloop"] || pc == symbols["mainloop"]+3 {
				idle += machine.cpu.Cycles - before
			}
		}
		if flag := machine.memory.RAM[flagAddress]; flag != lastFlag {
			if flag == 1 {
				flagStart = machine.cpu.Cycles
			} else {
				longest = max(longest, machine.cpu.Cycles-flagStart)
			}
			lastFlag = flag
		}
		current := machine.memory.RAM[frameAddress]
		if current == last {
			continue
		}
		last = current
		frames++
		if frames < 4 {
			continue
		}
		shown := int(machine.memory.RAM[stepAddress])
		picture := composeBandFrame(machine)
		wrong := 0
		for index, colour := range picture {
			if colour != bandPalette[(levels[shown&1][index]+shown>>1)&7] {
				wrong++
			}
		}
		snapshots[shown], mismatches[shown] = picture, wrong
	}
	fmt.Printf("the main loop waits for work in %.1f%% of the cycles after the start\n", 100*float64(idle)/float64(machine.cpu.Cycles-started))
	fmt.Printf("emulated %d frames, remap of the next screen took at most %d cycles (%.2f frames)\n", frames, longest, float64(longest)/cyclesPerFrame)
	var pictures [][]int
	for step := 0; step < 16; step++ {
		fmt.Printf("  step %2d: %d of %d pixels differ from the study\n", step, mismatches[step], imageSize*imageSize)
		if snapshots[step] != nil {
			pictures = append(pictures, snapshots[step])
		}
	}
	path := fmt.Sprintf("build/bands_prg_segment%d.png", study.segment)
	if err := writeBandSheet(path, pictures); err != nil {
		panic(err)
	}
	fmt.Printf("wrote %s (the emulated frames of steps 0 to 15)\n", path)
}

func composeBandFrame(machine *machine) []int {
	vic := machine.vic
	ram := machine.memory.RAM
	base := (3 - int(machine.memory.VICBank)) * 0x4000
	result := make([]int, imageSize*imageSize)
	for y := 0; y < imageSize; y++ {
		state := &vic.Lines[bandFirstRaster+y]
		registers := &state.Registers
		for x := 0; x < imageSize; x++ {
			cell := (y/8)*40 + 8 + x/8
			screen := ram[base+int(registers[0x18]>>4)*0x400+cell]
			colour := int(screen & 15)
			if ram[base+bandBitmapOffset+cell*8+y%8]>>uint(7-x%8)&1 == 1 {
				result[y*imageSize+x] = int(screen >> 4)
				continue
			}
			for sprite := 0; sprite < 8; sprite++ {
				if !state.Sprites[sprite].Display {
					continue
				}
				left := (int(registers[2*sprite]) | int(registers[0x10]>>uint(sprite)&1)<<8) - 24 - 64
				expand := int(registers[0x1D]>>uint(sprite)) & 1
				if x < left || x >= left+24<<expand {
					continue
				}
				dot := (x - left) >> expand
				value := state.Sprites[sprite].Data[dot/8] >> uint(7-dot%8) & 1 << 1
				if registers[0x1C]>>uint(sprite)&1 == 1 {
					value = state.Sprites[sprite].Data[dot/8] >> uint(6-dot%8/2*2) & 3
				}
				if value == 0 {
					continue
				}
				colour = int(registers[[4]int{0, 0x25, 0x27 + sprite, 0x26}[value]] & 15)
				break
			}
			result[y*imageSize+x] = colour
		}
	}
	return result
}

func writeBandSheet(path string, frames [][]int) error {
	const scale, columns = 2, 4
	rows := (len(frames) + columns - 1) / columns
	sheet := image.NewRGBA(image.Rect(0, 0, columns*imageSize*scale, rows*imageSize*scale))
	for number, frame := range frames {
		for index, colour := range frame {
			for dy := 0; dy < scale; dy++ {
				for dx := 0; dx < scale; dx++ {
					sheet.Set(number%columns*imageSize*scale+index%imageSize*scale+dx, number/columns*imageSize*scale+index/imageSize*scale+dy, peptoColour(colour))
				}
			}
		}
	}
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	defer file.Close()
	return png.Encode(file, sheet)
}

func (study *bandStudy) sizeReport(memory []byte, underlay *spriteUnderlay) {
	deflated := func(data []byte) int {
		var buffer bytes.Buffer
		writer, err := flate.NewWriter(&buffer, flate.BestCompression)
		if err != nil {
			panic(err)
		}
		writer.Write(data)
		writer.Close()
		return buffer.Len()
	}
	lz4Total := 0
	for bank := 0; bank < 2; bank++ {
		region := memory[bandBanks[bank]+bandBitmapOffset : bandBanks[bank]+bandBitmapOffset+8000]
		packed := lz4Compress(region)
		lz4Decompress(packed, len(region))
		lz4Total += len(packed)
	}
	fmt.Printf("segment %d: both bank images (8000 bytes each) as LZ4: %d bytes\n", study.segment, lz4Total)
	imageA := memory[bandBankA+bandBitmapOffset : bandBankA+bandBitmapOffset+8000]
	imageB := memory[bandBankB+bandBitmapOffset : bandBankB+bandBitmapOffset+8000]
	difference := make([]byte, 8000)
	for index := range difference {
		difference[index] = imageA[index] ^ imageB[index]
	}
	fmt.Printf("segment %d: bank A %d + (A xor B) %d bytes as LZ4\n", study.segment, len(lz4Compress(imageA)), len(lz4Compress(difference)))
	totals := [3][2]int{}
	for bank := 0; bank < 2; bank++ {
		base := bandBanks[bank]
		var bitmap, sprites, index []byte
		for cell := 0; cell < bandCells*bandCells; cell++ {
			offset := base + bandBitmapOffset + (cell/bandCells*40+8+cell%bandCells)*8
			bitmap = append(bitmap, memory[offset:offset+8]...)
			index = append(index, byte(study.fore[bank][cell]*8+study.back[bank][cell]))
		}
		for column := 0; column < 8; column++ {
			for stripe := 0; stripe < bandStripes; stripe++ {
				address := base + bandSpriteBlock(column, stripe)*64
				sprites = append(sprites, memory[address:address+63]...)
			}
		}
		for kind, data := range [][]byte{bitmap, sprites, index} {
			totals[kind][0] += len(data)
			totals[kind][1] += deflated(data)
		}
	}
	fmt.Printf("segment %d, both banks, raw -> deflate: bitmap %d -> %d, sprites %d -> %d, cell colours %d -> %d, total %d -> %d bytes\n", study.segment, totals[0][0], totals[0][1], totals[1][0], totals[1][1], totals[2][0], totals[2][1], totals[0][0]+totals[1][0]+totals[2][0], totals[0][1]+totals[1][1]+totals[2][1])
}
