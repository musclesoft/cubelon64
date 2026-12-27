package main

import (
	"fmt"
	"os"
	"slices"
	"sort"
	"strings"
)

const (
	blockPixels   = spriteDataRows * 12
	testControl   = 0x30
	testTop       = 56
	testRamBlocks = 32
	testSprites   = 0x0800
	testBitmap    = 0x2000
	testMainBit   = 0x08
	testGapBlocks = 50
	testSyncPad   = 29
)

var testBanks = [2]int{bandBankA, bandBankB}

type spriteUse struct {
	codes          [blockPixels]int8
	column, sprite int
	frames         []int
	shown          [blockPixels]bool
}

type sharedBlock struct {
	codes [blockPixels]int8
	uses  []*spriteUse
}

type testEvent struct {
	line            int
	code            string
	register, value int
}

type testScene struct {
	alternate bool
	blocks    [2][3][spritesDown][8]int
	data      [2][][]byte
	layout    *spriteLayout
	maps      [][]int
	offsets   []int
	plan      *ysplitPlan
	screens   [2]int
	stored    *bandStudy
	underlay  *spriteUnderlay
}

func runYSplitTest() {
	os.Setenv("RIPPLE_RS_SPRITEROWS", "2")
	segment := studySetting("RIPPLE_RS_SEGMENT", 4)
	scene := newTestScene(segment)
	memory := make([]byte, 0x10000)
	scene.place(memory)
	if err := os.WriteFile("build/ysplit_test.s", []byte(scene.source()), 0o644); err != nil {
		panic(err)
	}
	program, err := assemble("build/ysplit_test.s", map[string]int{})
	if err != nil {
		panic(err)
	}
	if len(program.code) > bandBankA-codeOrigin {
		panic("code overlaps bank A")
	}
	copy(memory[codeOrigin:], program.code)
	path := fmt.Sprintf("build/ripple_split_segment%d.prg", segment)
	if flatten := studySetting("RIPPLE_YSPLIT_FLATTEN", 0); flatten > 0 {
		suffix := ""
		if studySetting("RIPPLE_YSPLIT_SHARE", 0) == 1 {
			suffix += "_share"
		}
		if studySetting("RIPPLE_YSPLIT_ANGLE", 0) == 1 {
			suffix += "_angle"
		}
		path = fmt.Sprintf("build/ripple_split_segment%d_flat%d%s.prg", segment, flatten, suffix)
	}
	if scene.alternate {
		path = fmt.Sprintf("build/ripple_split_segment%d_alternate.prg", segment)
	}
	if err := os.WriteFile(path, append([]byte{0x01, 0x08}, memory[0x0801:]...), 0o644); err != nil {
		panic(err)
	}
	fmt.Printf("code %d bytes, sprite blocks %d and %d, wrote %s\n", len(program.code), len(scene.data[0]), len(scene.data[1]), path)
	scene.verify(memory, program.symbols)
	scene.writeExpected("build/ysplit_test_expected.bin")
}

func newTestScene(segment int) *testScene {
	truth := &bandStudy{bands: 8, cellColors: 2, segment: segment}
	truth.load()
	fit, plan := chosenFit(truth)
	scene := &testScene{plan: plan, layout: layoutSprites(plan)}
	scene.stored, scene.underlay = fit.stored, fit.underlay
	scene.alternate = plan.Second
	for frame := range plan.Layouts {
		rows := plan.displayMap(frame)
		if scene.alternate {
			rows = separateUpperCopies(rows)
		}
		scene.maps = append(scene.maps, rows)
	}
	scene.allocate()
	for bank := 0; bank < 2; bank++ {
		for index, block := range mergeBlocks(joinFrames(scene.spriteUses(bank))) {
			data := make([]byte, 64)
			for pixel, code := range block.codes {
				data[pixel/4] |= byte(max(code, 0)) << (6 - 2*(pixel%4))
			}
			scene.data[bank] = append(scene.data[bank], data)
			for _, use := range block.uses {
				for _, frame := range use.frames {
					scene.blocks[bank][frame][use.sprite][use.column] = scene.blockOffset(index) / 64
				}
			}
		}
	}
	return scene
}

func (scene *testScene) allocate() {
	var taken [0x2000]bool
	if scene.alternate {
		for _, layout := range scene.plan.Layouts {
			for _, cut := range layout.Cuts {
				for offset := cut.Row*320 + 64; offset < cut.Row*320+256; offset++ {
					taken[offset] = true
				}
			}
		}
	}
	free := func(from, size int) bool {
		return !slices.Contains(taken[from:from+size], true)
	}
	found := 0
	for slot := 0; slot < 8 && found < 2; slot++ {
		if free(slot*0x400, 0x400) {
			scene.screens[found] = slot
			found++
			for offset := 0; offset < 0x400; offset++ {
				taken[slot*0x400+offset] = true
			}
		}
	}
	if found < 2 {
		panic("no room for two screens")
	}
	from, to := testSprites, testSprites+64*testRamBlocks
	if scene.alternate {
		from, to = 0, testBitmap
	}
	for offset := from; offset < to; offset += 64 {
		if !scene.alternate || free(offset, 64) {
			scene.offsets = append(scene.offsets, offset)
		}
	}
	for gap := 0; gap < testGapBlocks; gap++ {
		scene.offsets = append(scene.offsets, testBitmap+gap/2*320+gap%2*256)
	}
}

func (scene *testScene) blockOffset(index int) int {
	if index >= len(scene.offsets) {
		panic("too many sprite blocks")
	}
	return scene.offsets[index]
}

func (scene *testScene) spriteUses(bank int) []*spriteUse {
	var uses []*spriteUse
	for frame := range scene.layout.quads {
		line := scene.plan.Layouts[frame].P
		for sprite := 0; sprite < spritesDown; sprite++ {
			first := len(uses)
			for column := 0; column < 8; column++ {
				uses = append(uses, &spriteUse{column: column, frames: []int{frame}, sprite: sprite})
			}
			for row := 0; row < spriteDataRows; row++ {
				index, height, quad := sprite*spriteDataRows+row, 2, -1
				if index < len(scene.layout.quads[frame]) {
					height, quad = scene.layout.heights[frame][index], scene.layout.quads[frame][index]
				}
				for column, use := range uses[first:] {
					for pixel := 0; pixel < 12 && quad >= 0; pixel++ {
						x := scene.underlay.spriteShape(bank, column).x + pixel*scene.underlay.spriteUnit(bank, column)
						use.codes[row*12+pixel] = int8(scene.underlay.unitCode(bank, column, pixel, scene.quadRow(frame, quad, line, height)))
						for offset := 0; offset < height; offset++ {
							if at := line + offset; at >= 0 && at < imageSize {
								if !scene.covered(bank, scene.maps[frame][at], x, scene.underlay.spriteUnit(bank, column)) {
									use.shown[row*12+pixel] = true
								}
							}
						}
					}
				}
				line += height
			}
		}
	}
	return uses
}

func spriteRowsFit(plan *ysplitPlan) bool {
	layout := layoutSprites(plan)
	for frame := range layout.quads {
		for next := spriteDataRows; next < len(layout.heights[frame]); next += spriteDataRows {
			if layout.heights[frame][next-1] == 1 && layout.heights[frame][next] == 1 {
				return false
			}
		}
		rows := separateUpperCopies(plan.displayMap(frame))
		line := plan.Layouts[frame].P
		for _, height := range layout.heights[frame] {
			for at := max(line, 0) + 1; at < min(line+height, imageSize); at++ {
				if rows[at]/imageSize != rows[at-1]/imageSize {
					return false
				}
			}
			line += height
		}
	}
	return true
}

func (scene *testScene) quadRow(frame, quad, line, height int) int {
	result := -1
	for at := max(line, 0); at < min(line+height, imageSize); at++ {
		row := scene.maps[frame][at]/imageSize*imageSize + 2*quad
		if result >= 0 && row != result {
			panic("sprite row spans both bitmaps")
		}
		result = row
	}
	return max(result, 2*quad)
}

func (scene *testScene) covered(bank, row, x, width int) bool {
	return !slices.Contains(scene.stored.bits[bank][row*imageSize+x:row*imageSize+x+width], false)
}

func mergeBlocks(uses []*spriteUse) []*sharedBlock {
	count := func(use *spriteUse) int {
		total := 0
		for _, shown := range use.shown {
			if shown {
				total++
			}
		}
		return total
	}
	order := slices.Clone(uses)
	sort.SliceStable(order, func(first, second int) bool { return count(order[first]) > count(order[second]) })
	var blocks []*sharedBlock
	for _, use := range order {
		var target *sharedBlock
		for _, block := range blocks {
			fits := true
			for pixel, code := range use.codes {
				fits = fits && (!use.shown[pixel] || block.codes[pixel] < 0 || block.codes[pixel] == code)
			}
			if fits {
				target = block
				break
			}
		}
		if target == nil {
			target = &sharedBlock{}
			for pixel := range target.codes {
				target.codes[pixel] = -1
			}
			blocks = append(blocks, target)
		}
		for pixel, code := range use.codes {
			if use.shown[pixel] {
				target.codes[pixel] = code
			}
		}
		target.uses = append(target.uses, use)
	}
	return blocks
}

func rotated(level, rotation int) int {
	return bandPalette[(level+rotation)&7]
}

func (scene *testScene) pair(bank, cell int) int {
	return scene.stored.fore[bank][cell]<<4 | scene.stored.back[bank][cell]
}

func (scene *testScene) colour(bank, cell, rotation int) byte {
	return byte(rotated(scene.stored.fore[bank][cell], rotation)<<4 | rotated(scene.stored.back[bank][cell], rotation))
}

func screenOffset(cell int) int {
	return cell/24*40 + 8 + cell%24
}

func (scene *testScene) place(memory []byte) {
	for bank := 0; bank < 2; bank++ {
		base := testBanks[bank]
		for cell := 0; cell < cellCount; cell++ {
			for line := 0; line < 8; line++ {
				memory[base+testBitmap+screenOffset(cell)*8+line] = scene.bitmapByte(bank, cell/24*8+line, cell%24)
			}
		}
		for _, rows := range scene.maps {
			for _, row := range rows {
				for column := 0; column < 24 && row >= imageSize; column++ {
					offset := screenOffset((row-imageSize)/8*24 + column)
					memory[base+offset*8+row%8] = scene.bitmapByte(bank, row, column)
				}
			}
		}
		for index, block := range scene.data[bank] {
			copy(memory[base+scene.blockOffset(index):], block)
		}
	}
}

func (scene *testScene) bitmapByte(bank, row, column int) byte {
	value := byte(0)
	for pixel := 0; pixel < 8; pixel++ {
		if scene.stored.bits[bank][row*imageSize+column*8+pixel] {
			value |= 0x80 >> uint(pixel)
		}
	}
	return value
}

func (scene *testScene) screen(bank, index int) int {
	return testBanks[bank] + 0x400*scene.screens[index&1]
}

func (scene *testScene) start(frame int) int {
	return testTop + scene.plan.Layouts[frame].P
}

func (scene *testScene) topControl(frame int) int {
	if scene.start(frame) == testTop {
		return testControl | 7
	}
	return testControl | scene.start(frame)&7
}

func (scene *testScene) events(frame int) ([]testEvent, []int) {
	var events []testEvent
	add := func(line int, code string, register, value int) {
		events = append(events, testEvent{line, code, register, value})
	}
	control := func(line, value int) {
		add(line, fmt.Sprintf(" lda #$%02X\n sta $D011", value), 0xD011, value)
	}
	if scene.start(frame) == testTop {
		control(testTop-7, testControl|testTop&7)
	}
	prior := 0
	for _, cut := range scene.plan.Layouts[frame].Cuts {
		restart := scene.start(frame) + cut.Row*8 + prior + cut.D
		control(restart-1, testControl|restart&7)
		prior += cut.D
	}
	line, single := scene.start(frame), false
	var stripes []int
	for row, height := range scene.layout.heights[frame] {
		if row%spriteDataRows == 0 {
			stripes = append(stripes, line-1)
		}
		if height == 1 && !single {
			add(line-1, " lda #0\n sta $D017", 0xD017, 0)
		}
		if height == 2 && single {
			add(line-1, " nop\n nop\n lda #$FF\n sta $D017", 0xD017, 0xFF)
		}
		single = height == 1
		line += height
	}
	return events, stripes
}

func (scene *testScene) memoryWrites(frame int, stripes []int) (map[int]int, map[int]bool) {
	state := func(line int) (int, int) {
		index := 0
		for sprite := 1; sprite < spritesDown; sprite++ {
			if stripes[sprite] <= line {
				index = sprite & 1
			}
		}
		bit := testMainBit
		if next := line + 1 - testTop; next >= 0 && next < imageSize && scene.maps[frame][next] >= imageSize {
			bit = 0
		}
		return scene.screens[index]<<4 | bit, bit
	}
	values, synced := map[int]int{}, map[int]bool{}
	for line := testTop - 1; line < testTop+imageSize; line++ {
		value, bit := state(line)
		previous, previousBit := state(line - 1)
		if value != previous {
			values[line] = value
			synced[line] = bit != previousBit
		}
	}
	return values, synced
}

func (scene *testScene) spriteSetup(bank, frame, sprite, top int) string {
	var source strings.Builder
	screen := scene.screen(bank, sprite)
	if underIO(screen) {
		source.WriteString(" dec $01\n")
	}
	for column := 0; column < 8; column++ {
		fmt.Fprintf(&source, " lda #%d\n sta $%04X\n", scene.blocks[bank][frame][sprite][column], screen+0x3F8+column)
	}
	if underIO(screen) {
		source.WriteString(" inc $01\n")
	}
	fmt.Fprintf(&source, " lda #%d\n", top&255)
	for column := 0; column < 8; column++ {
		fmt.Fprintf(&source, " sta $%04X\n", 0xD001+2*column)
	}
	return strings.TrimRight(source.String(), "\n")
}

func underIO(address int) bool {
	return address >= 0xD000 && address < 0xE000
}

func (scene *testScene) spriteColourRegisters(bank int) ([]int, []int) {
	registers := []int{0xD025, 0xD026}
	levels := []int{scene.underlay.shared[bank][0], scene.underlay.shared[bank][1]}
	for column := 0; column < 8; column++ {
		registers = append(registers, 0xD027+column)
		levels = append(levels, scene.underlay.own[bank][column])
	}
	return registers, levels
}

func (scene *testScene) source() string {
	var source strings.Builder
	emit := func(format string, arguments ...any) {
		fmt.Fprintf(&source, format+"\n", arguments...)
	}
	emit(".zeropage\nrotation: .res 1")
	exports := []string{"start", "frameloop"}
	for bank := 0; bank < 2; bank++ {
		for frame := 0; frame < 3; frame++ {
			exports = append(exports, fmt.Sprintf("top%d%d", bank, frame))
		}
	}
	emit(".export %s", strings.Join(exports, ", "))
	emit(".code\n.byte 0\n.word $080D\n.word 10\n.byte $9E, \"2064\", 0\n.word 0\n.res 3")
	emit("start:\n sei\n cld\n ldx #$FF\n txs\n lda #$35\n sta $01\n lda #$7F\n sta $DC0D\n sta $DD0D\n lda $DC0D\n lda $DD0D")
	emit(" lda #0\n sta $D020\n sta $D021\n sta $D015\n sta $D01D\n sta rotation\n lda #$96\n sta $DD00\n lda #$08\n sta $D016\n lda #$%02X\n sta $D018\n lda #$%02X\n sta $D011", scene.screens[0]<<4|testMainBit, testControl|3)
	scene.spriteShapes(emit, 0)
	emit(" lda #$FF\n sta $D017\n sta $D01B")
	for bank := 0; bank < 2; bank++ {
		for part := 0; part < 3; part++ {
			emit(" ldx #0\n jsr remap%d%d", bank, part)
		}
	}
	emit("frameloop:")
	for bank := 0; bank < 2; bank++ {
		for frame := 0; frame < 3; frame++ {
			scene.frameSource(emit, bank, frame)
		}
	}
	emit(" jmp frameloop")
	scene.remapSource(emit)
	return source.String()
}

func (scene *testScene) spriteShapes(emit func(string, ...any), bank int) {
	positions, high := scene.underlay.spritePositions(bank)
	for column := 0; column < 8; column++ {
		emit(" lda #%d\n sta $%04X", positions[column], 0xD000+2*column)
	}
	multi, expand := scene.underlay.spriteModes(bank)
	emit(" lda #$%02X\n sta $D010\n lda #$%02X\n sta $D01C\n lda #$%02X\n sta $D01D", high, multi, expand)
}

func (scene *testScene) frameSource(emit func(string, ...any), bank, frame int) {
	events, stripes := scene.events(frame)
	emit("frame%d%d:\n:\n bit $D011\n bpl :-\n:\n bit $D011\n bmi :-", bank, frame)
	emit("top%d%d:\n lda #$%02X\n sta $D011\n lda #$%02X\n sta $D018\n lda #$FF\n sta $D017\n sta $D015", bank, frame, scene.topControl(frame), scene.screens[0]<<4|testMainBit)
	if frame == 0 {
		emit(" lda #$%02X\n sta $DD00\n ldx rotation", []int{0x96, 0x94}[bank])
		if scene.underlay.layout != nil && scene.underlay.layout.other != nil {
			scene.spriteShapes(emit, bank)
		}
		registers, levels := scene.spriteColourRegisters(bank)
		for index, register := range registers {
			emit(" lda ring+%d,x\n sta $%04X", levels[index], register)
		}
	}
	emit("%s", scene.spriteSetup(bank, frame, 0, stripes[0]))
	busy := map[int]bool{}
	mark := func(line int) {
		for offset := -5; offset <= 2; offset++ {
			busy[line+offset] = true
		}
	}
	writes, synced := scene.memoryWrites(frame, stripes)
	for _, event := range events {
		mark(event.line)
	}
	for line := range writes {
		mark(line)
	}
	for sprite := 1; sprite < spritesDown; sprite++ {
		line := stripes[sprite-1] + 3
		for busy[line] && line < stripes[sprite]-6 {
			line++
		}
		mark(line)
		events = append(events, testEvent{line: line, code: scene.spriteSetup(bank, frame, sprite, stripes[sprite])})
	}
	for line, value := range writes {
		if !synced[line] {
			events = append(events, testEvent{line: line, code: fmt.Sprintf(" lda #$%02X\n sta $D018", value)})
		}
	}
	for line := range synced {
		if synced[line] && !slices.ContainsFunc(events, func(event testEvent) bool { return event.line == line }) {
			events = append(events, testEvent{line: line})
		}
	}
	sort.SliceStable(events, func(first, second int) bool { return events[first].line < events[second].line })
	for index := 0; index < len(events); {
		line, code := events[index].line, []string{}
		for ; index < len(events) && events[index].line == line; index++ {
			if events[index].code != "" {
				code = append(code, events[index].code)
			}
		}
		if synced[line] {
			emitSynced(emit, line, writes[line], code)
			continue
		}
		emit(":\n lda $D012\n cmp #%d\n bcc :-", line)
		emit("%s", strings.Join(code, "\n"))
	}
	if bank == 0 {
		emit(" ldx rotation")
	} else {
		emit(" ldx rotation\n inx\n txa\n and #7\n tax")
	}
	emit(" jsr remap%d%d", 1-bank, frame)
	if bank == 1 && frame == 2 {
		emit(" ldx rotation\n inx\n txa\n and #7\n sta rotation")
	}
}

func emitSynced(emit func(string, ...any), line, value int, code []string) {
	emit(" lda #%d\n:\n cmp $D012\n bcs :-\n nop", line-1)
	pad := testSyncPad - 2
	for _, part := range code {
		for _, instruction := range strings.Split(part, "\n") {
			switch {
			case strings.HasPrefix(instruction, " sta"):
				pad -= 4
			default:
				pad -= 2
			}
		}
		emit("%s", part)
	}
	if pad < 0 || pad == 1 {
		panic(fmt.Sprintf("line %d: too much work before the bitmap switch", line))
	}
	if pad%2 == 1 {
		emit(" bit $EA")
		pad -= 3
	}
	for ; pad > 0; pad -= 2 {
		emit(" nop")
	}
	emit(" lda #$%02X\n sta $D018", value)
}

func (scene *testScene) remapSource(emit func(string, ...any)) {
	emit("ring: .byte %s, %s", joinNumbers(bandPalette[:]), joinNumbers(bandPalette[:]))
	for bank := 0; bank < 2; bank++ {
		cells := map[int][]int{}
		var pairs []int
		for cell := 0; cell < cellCount; cell++ {
			pair := scene.pair(bank, cell)
			if cells[pair] == nil {
				pairs = append(pairs, pair)
			}
			cells[pair] = append(cells[pair], cell)
		}
		sort.Ints(pairs)
		var parts [3][]int
		done := 0
		for _, pair := range pairs {
			part := min(done*3/cellCount, 2)
			parts[part] = append(parts[part], pair)
			done += len(cells[pair])
		}
		for part, list := range parts {
			emit("remap%d%d:", bank, part)
			hidden := underIO(scene.screen(bank, 0)) || underIO(scene.screen(bank, 1))
			if hidden {
				emit(" lda #$34\n sta $01")
			}
			for _, pair := range list {
				emit(" lda pair%d_%d,x", bank, pair)
				for _, cell := range cells[pair] {
					for screen := 0; screen < 2; screen++ {
						emit(" sta $%04X", scene.screen(bank, screen)+screenOffset(cell))
					}
				}
			}
			if hidden {
				emit(" lda #$35\n sta $01")
			}
			emit(" rts")
		}
		for _, pair := range pairs {
			values := make([]int, 8)
			for rotation := range values {
				values[rotation] = int(scene.colour(bank, cells[pair][0], rotation))
			}
			emit("pair%d_%d: .byte %s", bank, pair, joinNumbers(values))
		}
	}
}

func (scene *testScene) verify(memory []byte, symbols map[string]uint16) {
	machine := newMachine()
	machine.vic.Recording = true
	machine.load(0x0801, memory[0x0801:])
	machine.cpu.PC = symbols["start"]
	machine.cpu.SP = 0xFF
	reach := func(address uint16) {
		for limit := 0; machine.cpu.PC != address && limit < stepLimit; limit++ {
			machine.step()
		}
	}
	reach(symbols["top00"])
	last := machine.cpu.Cycles
	var badBytes, badRows, badSprites, badColours, longFrames int
	const steps = 34
	for index := 0; index < 3*steps; index++ {
		step, frame := index/3, index%3
		bank, rotation := step%2, step/2%8
		next := (index + 1) % 6
		machine.step()
		reach(symbols[fmt.Sprintf("top%d%d", next/3, next%3)])
		if machine.cpu.Cycles-last > cyclesPerFrame+200 {
			longFrames++
		}
		last = machine.cpu.Cycles
		for line := 0; line < imageSize; line++ {
			state := &machine.vic.Lines[testTop+line]
			row := scene.maps[frame][line]
			colours := true
			for column := 0; column < 24; column++ {
				colours = colours && state.Matrix[8+column] == scene.colour(bank, row%imageSize/8*24+column, rotation)
				if state.Graphics[8+column] != scene.bitmapByte(bank, row, column) {
					badBytes++
				}
			}
			registers, levels := scene.spriteColourRegisters(bank)
			for number, register := range registers {
				colours = colours && int(state.Registers[register-0xD000]&15) == rotated(levels[number], rotation)
			}
			multi, expand := scene.underlay.spriteModes(bank)
			positions, high := scene.underlay.spritePositions(bank)
			colours = colours && int(state.Registers[0x10]) == high && int(state.Registers[0x1C]) == multi && int(state.Registers[0x1D]) == expand
			for column, position := range positions {
				colours = colours && int(state.Registers[2*column]) == position
			}
			if state.Idle || state.RowCounter != row%8 {
				badRows++
			}
			if !colours {
				badColours++
			}
			for column := 0; column < 8; column++ {
				sprite := state.Sprites[column]
				matches := sprite.Display
				for pixel := 0; pixel < 12 && matches; pixel++ {
					x := scene.underlay.spriteShape(bank, column).x + pixel*scene.underlay.spriteUnit(bank, column)
					shift := 6 - 2*(pixel%4)
					matches = scene.covered(bank, row, x, scene.underlay.spriteUnit(bank, column)) || sprite.Data[pixel/4]>>shift&3 == scene.underlay.unitCode(bank, column, pixel, row)
				}
				if !matches {
					badSprites++
					break
				}
			}
		}
	}
	fmt.Printf("emulated %d frames: %d wrong bitmap lines, %d wrong bitmap bytes, %d wrong sprite lines, %d lines with wrong colours, %d frames overran\n", 3*steps, badRows, badBytes, badSprites, badColours, longFrames)
}

func (scene *testScene) writeExpected(path string) {
	var result []byte
	for step := 0; step < 16; step++ {
		bank, rotation := step%2, step/2
		for frame := 0; frame < 3; frame++ {
			for line := 0; line < imageSize; line++ {
				row := scene.maps[frame][line]
				for x := 0; x < imageSize; x++ {
					cell := row%imageSize/8*24 + x/8
					level := scene.stored.back[bank][cell]
					if scene.stored.bits[bank][row*imageSize+x] {
						level = scene.stored.fore[bank][cell]
					} else {
						level = scene.underlay.levelAt(bank, row/2*2*imageSize+x, level)
					}
					result = append(result, byte(rotated(level, rotation)))
				}
			}
		}
	}
	if err := os.WriteFile(path, result, 0o644); err != nil {
		panic(err)
	}
}
