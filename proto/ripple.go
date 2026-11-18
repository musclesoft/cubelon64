package main

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"strconv"
)

const (
	rippleColumns        = 24
	rippleRows           = 192
	ripplePageSize       = 256
	rippleFirstFrame     = 4002
	rippleFrameOfCall    = 4000
	rippleBlockLimit     = 8
	rippleLastFrame      = 5252
	rippleSegmentCalls   = 320
	rippleSegmentCount   = 4
	rippleInitialStep    = 0x0300
	rippleMaxFrameSearch = 100
	rippleComparePath    = "golden/ripple_compare.png"
)

// The ripple scene (demo frames 4001-5252): four segments of 320 calls, each a burst of concentric rings that fades in, runs and
// fades out. Each interrupt of the ZX calls a generated routine that draws half of the screen, the even rows on one frame and
// the odd rows on the next, with "ld (screen),a" stores. Each store belongs to one of 16 classes (the rings) and stores the byte
// that lies class bytes after a pointer in a 256 byte page, so the picture is a fixed map of classes seen through a 16 byte window
// that slides along a table: the rings travel. The window's position is the high byte of a 16 bit phase with its three low bits
// rotated to the top (and bit 5 cleared), advanced by a step each call; the pages (two, one per half of the screen, for each of
// nine fade levels, the last one black) and the step are set by a script at given calls. Each segment has its own routines.
// The routine of a call is still drawing while the beam passes the top rows, so the ZX frame shows its late stores as they
// were before: the tear mask of each segment says which bytes (fitted to the ZX frames by timing the routine, see ripple_timing.go).

type rippleMap [rippleRows][rippleColumns]uint8

func (classes *rippleMap) bytes() []byte {
	out := make([]byte, 0, rippleRows*rippleColumns)
	for row := range classes {
		out = append(out, classes[row][:]...)
	}
	return out
}

func (classes *rippleMap) classCount() int {
	var used [256]bool
	count := 0
	for row := range classes {
		for _, class := range classes[row] {
			if !used[class] {
				used[class] = true
				count++
			}
		}
	}
	return count
}

type rippleData struct {
	initialPage [ripplePageSize]byte
	maps        [rippleSegmentCount]rippleMap
	script      []byte
	tears       [rippleSegmentCount]rippleTear
	tables      [rippleTablePageCount][ripplePageSize]byte
}

func loadRippleSource() (*rippleData, error) {
	var data rippleData
	tables, err := os.ReadFile(rippleTablePagesPath)
	if err != nil {
		return nil, err
	}
	for page := range data.tables {
		copy(data.tables[page][:], tables[page*ripplePageSize:])
	}
	for segment := range data.maps {
		bytes, err := os.ReadFile(fmt.Sprintf(rippleMapPathFormat, segment))
		if err != nil {
			return nil, err
		}
		for row := range data.maps[segment] {
			copy(data.maps[segment][row][:], bytes[row*rippleColumns:])
		}
	}
	if data.script, err = os.ReadFile(rippleScriptPath); err != nil {
		return nil, err
	}
	initialPage, err := os.ReadFile(rippleInitialPagePath)
	if err != nil {
		return nil, err
	}
	copy(data.initialPage[:], initialPage)
	return &data, nil
}

func loadRippleData() (*rippleData, error) {
	data, err := loadRippleSource()
	if err != nil {
		return nil, err
	}
	for segment := range data.tears {
		bytes, err := os.ReadFile(fmt.Sprintf(rippleTearPathFormat, segment))
		if err != nil {
			return nil, err
		}
		for row := range data.tears[segment] {
			for column := range data.tears[segment][row] {
				data.tears[segment][row][column] = bytes[row*rippleColumns+column] != 0
			}
		}
	}
	return data, nil
}

type rippleScene struct {
	accumulator     uint16
	base            uint8
	call            int
	data            *rippleData
	index           int
	pointerPage     int
	pages           [2][ripplePageSize]byte
	pageToggle      int
	screen          [rippleRows][rippleColumns]byte
	scriptCountdown uint8
	scriptPosition  int
	step            uint16
}

func newRippleScene(data *rippleData) *rippleScene {
	scene := &rippleScene{data: data, pointerPage: 1, step: rippleInitialStep}
	scene.pages[1] = data.initialPage
	scene.scriptCountdown = scene.scriptByte(0)
	return scene
}

// One call of the ZX's interrupt: the even rows on the first, the odd rows on the second, and so on. It draws with the pointer
// and the pages the previous calls left, then prepares the pointer for the next call, runs the script and copies the next page
func (scene *rippleScene) advance() {
	scene.call++
	parity := (scene.call + 1) % 2
	scene.draw(parity)
	scene.movePointer()
	scene.runScript()
	scene.copyPage(parity)
}

func (scene *rippleScene) segment() int {
	return min((scene.call-1)/rippleSegmentCalls, rippleSegmentCount-1)
}

// What the ZX frame of this call shows: the bytes the routine had not reached when the beam passed their rows are still the
// ones the call before left
func (scene *rippleScene) image(before *rippleScene) rippleImage {
	tear := &scene.data.tears[scene.segment()]
	image := rippleImage(scene.screen)
	for row := (scene.call + 1) % 2; row < rippleRows; row += 2 {
		for column := range image[row] {
			if !tear[row][column] {
				image[row][column] = before.screen[row][column]
			}
		}
	}
	return image
}

type rippleImage [rippleRows][rippleColumns]byte

func (scene *rippleScene) draw(parity int) {
	classes := &scene.data.maps[scene.segment()]
	page := &scene.pages[scene.pointerPage]
	for row := parity; row < rippleRows; row += 2 {
		for column := range scene.screen[row] {
			scene.screen[row][column] = page[scene.base+classes[row][column]]
		}
	}
}

func (scene *rippleScene) movePointer() {
	scene.pageToggle ^= 1
	scene.pointerPage = scene.pageToggle
	high := byte(scene.accumulator >> 8)
	scene.base = (high>>3 | high<<5) &^ 0x20
	scene.accumulator += scene.step
}

func (scene *rippleScene) copyPage(parity int) {
	table := 2*scene.index + 1 - parity
	scene.pages[1-parity] = scene.data.tables[table]
}

// The script is a list of entries: a count of calls (0 is 256) before the entry takes effect, flags (1: a table index
// follows, 2: a step follows) and those values
func (scene *rippleScene) runScript() {
	scene.scriptCountdown--
	if scene.scriptCountdown != 0 {
		return
	}
	position := scene.scriptPosition
	flags := scene.scriptByte(position + 1)
	position += 2
	if flags&1 != 0 {
		scene.index = int(scene.scriptByte(position))
		position++
	}
	if flags&2 != 0 {
		scene.step = uint16(scene.scriptByte(position)) | uint16(scene.scriptByte(position+1))<<8
		position += 2
	}
	scene.scriptPosition = position
	scene.scriptCountdown = scene.scriptByte(position)
}

func (scene *rippleScene) scriptByte(position int) uint8 {
	if position >= len(scene.data.script) {
		return 0
	}
	return scene.data.script[position]
}

type rippleReference struct {
	cached int
	pixels [rippleRows][rippleRows]bool
}

// The ZX frame files are only written when the screen changes: the frame is the closest lower-numbered file
func (reference *rippleReference) load(frame int) error {
	for candidate := frame; candidate > frame-rippleMaxFrameSearch; candidate-- {
		file, err := os.Open(fmt.Sprintf("../emulator/frames/frame_%05d_zx.png", candidate))
		if err != nil {
			continue
		}
		defer file.Close()
		if candidate == reference.cached {
			return nil
		}
		img, err := png.Decode(file)
		if err != nil {
			return err
		}
		for y := range reference.pixels {
			for x := range reference.pixels[y] {
				r, _, _, _ := img.At(x, y).RGBA()
				reference.pixels[y][x] = r > 0x8000
			}
		}
		reference.cached = candidate
		return nil
	}
	return fmt.Errorf("no ZX frame at or below %d", frame)
}

func (image *rippleImage) mismatches(reference *rippleReference) int {
	count := 0
	for y := range reference.pixels {
		for x := range reference.pixels[y] {
			if image.pixel(x, y) != reference.pixels[y][x] {
				count++
			}
		}
	}
	return count
}

func (image *rippleImage) pixel(x, y int) bool {
	return image[y][x/8]>>(7-x%8)&1 != 0
}

// The most pixels that differ in one block of 24 by 24 pixels, which is what the frame comparison of the C64 limits
func (image *rippleImage) worstBlock(reference *rippleReference) int {
	const block = 24
	worst := 0
	for blockY := 0; blockY < rippleRows; blockY += block {
		for blockX := 0; blockX < rippleRows; blockX += block {
			count := 0
			for y := blockY; y < blockY+block; y++ {
				for x := blockX; x < blockX+block; x++ {
					if image.pixel(x, y) != reference.pixels[y][x] {
						count++
					}
				}
			}
			worst = max(worst, count)
		}
	}
	return worst
}

func runRipple(args []string) {
	if len(args) > 1 && args[0] == "extract" {
		runRippleExtract(args[1])
		return
	}
	if len(args) > 2 && args[0] == "check" {
		runRippleCheck(args[1:])
		return
	}
	if len(args) > 3 && args[0] == "worst" {
		runRippleWorst(args[1:])
		return
	}
	if len(args) > 1 && args[0] == "image" {
		runRippleImage(args[1:])
		return
	}
	data, err := loadRippleData()
	exitOnRippleError(err)
	compareRipple(data)
}

func compareRipple(data *rippleData) {
	scene := newRippleScene(data)
	var reference rippleReference
	var exact, overLimit, total, worstPixels, worstBlock [rippleSegmentCount]int
	for frame := rippleFrameOfCall + 1; frame <= rippleLastFrame; frame++ {
		before := *scene
		scene.advance()
		exitOnRippleError(reference.load(frame))
		image := scene.image(&before)
		segment := scene.segment()
		total[segment]++
		mismatches := image.mismatches(&reference)
		if mismatches == 0 {
			exact[segment]++
		}
		worstPixels[segment] = max(worstPixels[segment], mismatches)
		block := image.worstBlock(&reference)
		worstBlock[segment] = max(worstBlock[segment], block)
		if block > rippleBlockLimit {
			overLimit[segment]++
		}
	}
	for segment := range total {
		fmt.Printf("Ripple segment %d: %d of %d frames match the ZX exactly; at most %d pixels differ in a frame, %d in a block of 24x24 (%d frames over %d)\n",
			segment+1, exact[segment], total[segment], worstPixels[segment], worstBlock[segment], overLimit[segment], rippleBlockLimit)
	}
}

// Writes the ZX frame, the model's and the difference of each given frame side by side
func runRippleImage(args []string) {
	data, err := loadRippleData()
	exitOnRippleError(err)
	firstFrame, err := strconv.Atoi(args[0])
	exitOnRippleError(err)
	var frames []int
	for _, arg := range args[1:] {
		frame, err := strconv.Atoi(arg)
		exitOnRippleError(err)
		frames = append(frames, frame)
	}
	const gap = 4
	img := image.NewRGBA(image.Rect(0, 0, len(frames)*(rippleRows+gap), 3*(rippleRows+gap)))
	scene := newRippleScene(data)
	var reference rippleReference
	last := frames[len(frames)-1]
	next := 0
	for frame := firstFrame; frame <= last; frame++ {
		before := *scene
		scene.advance()
		if frame != frames[next] {
			continue
		}
		exitOnRippleError(reference.load(frame))
		image := scene.image(&before)
		left := next * (rippleRows + gap)
		for y := 0; y < rippleRows; y++ {
			for x := 0; x < rippleRows; x++ {
				zx, model := reference.pixels[y][x], image.pixel(x, y)
				img.Set(left+x, y, rippleGrey(zx))
				img.Set(left+x, rippleRows+gap+y, rippleGrey(model))
				img.Set(left+x, 2*(rippleRows+gap)+y, rippleDifference(zx, model))
			}
		}
		next++
	}
	file, err := os.Create(rippleComparePath)
	exitOnRippleError(err)
	defer file.Close()
	exitOnRippleError(png.Encode(file, img))
	fmt.Printf("Exported %s (rows: ZX, model, difference)\n", rippleComparePath)
}

func rippleGrey(lit bool) color.RGBA {
	if lit {
		return color.RGBA{R: 255, G: 255, B: 255, A: 255}
	}
	return color.RGBA{A: 255}
}

func rippleDifference(zx, model bool) color.RGBA {
	switch {
	case zx == model:
		return color.RGBA{A: 255}
	case zx:
		return color.RGBA{R: 255, A: 255}
	}
	return color.RGBA{B: 255, G: 128, A: 255}
}

// Compares the model after the given number of calls with a 64K memory dump of the ZX (go run . ripple check <dump> <calls>)
func runRippleCheck(args []string) {
	memory, err := os.ReadFile(args[0])
	exitOnRippleError(err)
	calls, err := strconv.Atoi(args[1])
	exitOnRippleError(err)
	data, err := loadRippleData()
	exitOnRippleError(err)
	scene := newRippleScene(data)
	for range make([]struct{}, calls) {
		scene.advance()
	}
	accumulator := uint16(memory[0x90E2]) | uint16(memory[0x90E3])<<8
	fmt.Printf("accumulator: model %04X, ZX %04X; index: model %d, ZX %d\n", scene.accumulator, accumulator, scene.index, memory[0x925D])
	fmt.Printf("pointer: model page %d base %02X, ZX %02X%02X\n", scene.pointerPage, scene.base, memory[0x9601], memory[0x9600])
	for page := range scene.pages {
		zx := memory[0x9300+0x100*page : 0x9400+0x100*page]
		differing := 0
		for index, value := range zx {
			if scene.pages[page][index] != value {
				differing++
			}
		}
		fmt.Printf("page %02X: %d bytes differ\n", 0x93+page, differing)
	}
	var differing [2]int
	for row := 0; row < rippleRows; row++ {
		for column := 0; column < rippleColumns; column++ {
			address := 0x4000 + (row&7)<<8 + (row>>3&7)<<5 + (row>>6)<<11 + column + rippleFirstColumn
			if memory[address] != scene.screen[row][column] {
				differing[row%2]++
			}
		}
	}
	fmt.Printf("screen bytes that differ: even rows %d, odd rows %d (of 2304 each)\n", differing[0], differing[1])
}

// The frames of a range whose image differs from the ZX frame by more than the given number of pixels
func runRippleWorst(args []string) {
	first, err := strconv.Atoi(args[0])
	exitOnRippleError(err)
	last, err := strconv.Atoi(args[1])
	exitOnRippleError(err)
	limit, err := strconv.Atoi(args[2])
	exitOnRippleError(err)
	data, err := loadRippleData()
	exitOnRippleError(err)
	scene := newRippleScene(data)
	var reference rippleReference
	for frame := rippleFrameOfCall + 1; frame <= last; frame++ {
		before := *scene
		scene.advance()
		if frame < first {
			continue
		}
		exitOnRippleError(reference.load(frame))
		image := scene.image(&before)
		if mismatches := image.mismatches(&reference); mismatches > limit {
			fmt.Printf("frame %d (call %d): %d pixels, %d in the worst block\n", frame, scene.call, mismatches, image.worstBlock(&reference))
		}
	}
}
