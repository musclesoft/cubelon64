package main

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"math/rand"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
)

const (
	layoutCells      = 24 * 24
	layoutCoarseStep = 4
	layoutScale      = 2
	layoutStarts     = 12
	layoutSweeps     = 4
)

type layoutSprite struct {
	colour        int
	expand, multi bool
	x             int
}

type spriteSet struct {
	shared  [2]int
	sprites [8]layoutSprite
}

type cellChoice struct {
	back, fore int
	behind     [4][8]int
	codes      [4][8][8]uint8
	cost       float32
}

type layoutFitter struct {
	banned  [8][8]bool
	bank    int
	mirror  *[8]int
	choices [layoutCells]cellChoice
	columns [layoutCells][4][8][8][8]float32
	set     spriteSet
	study   *bandStudy
}

func runBandLayout() {
	os.Setenv("RIPPLE_RS_SPRITEROWS", "2")
	segments := []int{1, 2, 3, 4}
	if segment := studySetting("RIPPLE_RS_SEGMENT", 0); segment != 0 {
		segments = []int{segment}
	}
	const tile = imageSize*2 + 8
	sheet := image.NewRGBA(image.Rect(0, 0, 3*tile-8, len(segments)*tile-8))
	var report strings.Builder
	for row, segment := range segments {
		study := &bandStudy{bands: 8, cellColors: 2, segment: segment}
		study.load()
		underlay, _ := study.buildUnderlay()
		var before, after [2][]int
		fmt.Fprintf(&report, "segment %d\n", segment)
		for bank := 0; bank < 2; bank++ {
			fitter := newLayoutFitter(study, underlay, bank)
			before[bank] = fitter.picture()
			start := fitter.total()
			fitter.optimise()
			single := fitter.total()
			fitter.restart()
			after[bank] = fitter.picture()
			fmt.Fprintf(&report, "  bank %d: fit cost %.0f -> %.0f from today's layout, %.0f best of %d starts, shared colours %v\n%s", bank, start, single, fitter.total(), layoutStarts, fitter.set.shared, fitter.set.describe())
		}
		for _, variant := range []struct {
			name     string
			pictures [2][]int
		}{{"fixed columns", before}, {"free layout", after}} {
			fmt.Fprintf(&report, "  %-14s %s, glaring %d\n", variant.name, study.score(variant.pictures), study.glaring(variant.pictures))
		}
		drawTile(sheet, 0, row*tile, func(line, x int) color.RGBA {
			return idealColour(study.phase[line*imageSize+x])
		})
		for column, pictures := range [][2][]int{before, after} {
			drawTile(sheet, (column+1)*tile, row*tile, func(line, x int) color.RGBA {
				return study.paletteColour(pictures[0][line*imageSize+x])
			})
		}
	}
	fmt.Print(report.String())
	if err := writePicture("build/bands_layout.png", sheet); err != nil {
		panic(err)
	}
}

func drawTile(sheet *image.RGBA, left, top int, pixel func(line, x int) color.RGBA) {
	for y := 0; y < imageSize*layoutScale; y++ {
		for x := 0; x < imageSize*layoutScale; x++ {
			sheet.SetRGBA(left+x, top+y, pixel(y/layoutScale, x/layoutScale))
		}
	}
}

func writePicture(path string, picture image.Image) error {
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	defer file.Close()
	return png.Encode(file, picture)
}

func newLayoutFitter(study *bandStudy, underlay *spriteUnderlay, bank int) *layoutFitter {
	fitter := &layoutFitter{bank: bank, study: study}
	fitter.set.shared = underlay.shared[bank]
	for column := range fitter.set.sprites {
		fitter.set.sprites[column] = layoutSprite{colour: underlay.own[bank][column], multi: true, x: column * 24}
	}
	for first := range fitter.banned {
		for second := range fitter.banned[first] {
			fitter.banned[first][second] = study.partners(first, second)
		}
	}
	for cell := range fitter.columns {
		for index, pixel := range studyCellPixels(cell) {
			line, x := index/8, index%8
			value := study.value(pixel, bank)
			for fore := 0; fore < 8; fore++ {
				for level := 0; level < 8; level++ {
					set := []int{fore}
					if level != fore {
						set = []int{fore, level}
					}
					fitter.columns[cell][line/2][x][fore][level] += float32(study.snapCost(value, set))
				}
			}
		}
	}
	fitter.refresh()
	return fitter
}

func (fitter *layoutFitter) refresh() {
	parallel(layoutCells, func(cell int) {
		fitter.choices[cell] = fitter.solveCell(cell, &fitter.set)
	})
}

func parallel(count int, work func(int)) {
	var group sync.WaitGroup
	workers := runtime.NumCPU()
	for worker := 0; worker < workers; worker++ {
		worker := worker
		group.Add(1)
		go func() {
			defer group.Done()
			for index := worker; index < count; index += workers {
				work(index)
			}
		}()
	}
	group.Wait()
}

func (sprite layoutSprite) pixelWidth() int {
	width := 1
	if sprite.multi {
		width *= 2
	}
	if sprite.expand {
		width *= 2
	}
	return width
}

func (sprite layoutSprite) width() int {
	if sprite.expand {
		return 48
	}
	return 24
}

func (sprite layoutSprite) covers(column int) bool {
	return sprite.x < column*8+8 && sprite.x+sprite.width() > column*8
}

func (fitter *layoutFitter) solveCell(cell int, set *spriteSet) cellChoice {
	left := cell % 24 * 8
	var covering [8]int
	count := 0
	for index := len(set.sprites) - 1; index >= 0; index-- {
		if set.sprites[index].covers(cell % 24) {
			covering[count] = index
			count++
		}
	}
	best := cellChoice{cost: float32(math.Inf(1))}
	for fore := 0; fore < 8; fore++ {
		for back := 0; back < 8; back++ {
			if fitter.banned[fore][back] {
				continue
			}
			candidate := cellChoice{back: back, fore: fore}
			for pair := 0; pair < 4 && candidate.cost < best.cost; pair++ {
				costs := &fitter.columns[cell][pair]
				behind := &candidate.behind[pair]
				var taken [8]uint8
				for x := range behind {
					behind[x] = back
				}
				for _, index := range covering[:count] {
					fitter.layer(&candidate, pair, costs, set, index, left, &taken)
				}
				for x, level := range behind {
					candidate.cost += costs[x][fore][level]
				}
			}
			if candidate.cost < best.cost {
				best = candidate
			}
		}
	}
	return best
}

func (fitter *layoutFitter) blocked(set *spriteSet, index int) uint8 {
	result := uint8(0)
	if fitter.mirror == nil {
		return result
	}
	one := set.sprites[index]
	for other, two := range set.sprites {
		if other != index && one.x < two.x+two.width() && two.x < one.x+one.width() && (index < other) != (fitter.mirror[index] < fitter.mirror[other]) {
			result |= 1 << other
		}
	}
	return result
}

func (fitter *layoutFitter) layer(choice *cellChoice, pair int, costs *[8][8][8]float32, set *spriteSet, index, left int, taken *[8]uint8) {
	behind, fore, sprite, blocked := &choice.behind[pair], choice.fore, &set.sprites[index], fitter.blocked(set, index)
	colours := [3]int{sprite.colour, set.shared[0], set.shared[1]}
	spriteCodes := [3]uint8{1, 0, 0}
	if sprite.multi {
		spriteCodes = [3]uint8{2, 1, 3}
	}
	usable := 1
	if sprite.multi {
		usable = len(colours)
	}
	width := sprite.pixelWidth()
	for x := 0; x < 8; x += width {
		if left+x < sprite.x || left+x >= sprite.x+sprite.width() {
			continue
		}
		bestLevel, bestCost, bestCode := -1, float32(0), uint8(0)
		for offset := 0; offset < width; offset++ {
			bestCost += costs[x+offset][fore][behind[x+offset]]
		}
		free := true
		for offset := 0; offset < width; offset++ {
			free = free && taken[x+offset]&blocked == 0
		}
		for number, level := range colours[:usable] {
			if !free || fitter.banned[fore][level] {
				continue
			}
			cost := float32(0)
			for offset := 0; offset < width; offset++ {
				cost += costs[x+offset][fore][level]
			}
			if cost < bestCost {
				bestLevel, bestCost, bestCode = level, cost, spriteCodes[number]
			}
		}
		if bestLevel >= 0 {
			for offset := 0; offset < width; offset++ {
				behind[x+offset] = bestLevel
				taken[x+offset] |= 1 << index
				choice.codes[pair][index][x+offset] = bestCode
			}
		}
	}
}

func (fitter *layoutFitter) total() float64 {
	total := 0.0
	for _, choice := range fitter.choices {
		total += float64(choice.cost)
	}
	return total
}

func (fitter *layoutFitter) optimise() {
	for sweep := 0; sweep < layoutSweeps; sweep++ {
		before := fitter.total()
		for index := range fitter.set.sprites {
			fitter.moveSprite(index)
		}
		fitter.recolour()
		fitter.reorder()
		if before-fitter.total() < before/1000 {
			return
		}
	}
}

func (fitter *layoutFitter) restart() {
	best, bestTotal := fitter.set, fitter.total()
	random := rand.New(rand.NewSource(int64(fitter.study.segment*2 + fitter.bank)))
	for start := 1; start < layoutStarts; start++ {
		fitter.set = best
		for _, index := range random.Perm(len(fitter.set.sprites))[:2+random.Intn(4)] {
			sprite := &fitter.set.sprites[index]
			sprite.expand, sprite.multi, sprite.colour = random.Intn(2) == 0, random.Intn(3) > 0, random.Intn(8)
			sprite.x = random.Intn(imageSize/layoutCoarseStep) * layoutCoarseStep
		}
		fitter.refresh()
		fitter.optimise()
		if total := fitter.total(); total < bestTotal {
			best, bestTotal = fitter.set, total
		}
	}
	fitter.set = best
	fitter.refresh()
}

func (fitter *layoutFitter) moveSprite(index int) {
	var coarse []layoutSprite
	for _, shape := range []layoutSprite{{multi: true}, {expand: true, multi: true}, {}, {expand: true}} {
		for x := layoutCoarseStep - shape.width(); x < imageSize; x += layoutCoarseStep {
			for colour := 0; colour < 8; colour++ {
				shape.colour, shape.x = colour, x
				coarse = append(coarse, shape)
			}
		}
	}
	best := fitter.tryShapes(index, coarse)
	var fine []layoutSprite
	for offset := 1 - layoutCoarseStep; offset < layoutCoarseStep; offset++ {
		if offset%best.pixelWidth() == 0 && offset != 0 {
			shape := best
			shape.x += offset
			fine = append(fine, shape)
		}
	}
	fitter.tryShapes(index, fine)
}

func (fitter *layoutFitter) tryShapes(index int, shapes []layoutSprite) layoutSprite {
	old := fitter.set.sprites[index]
	gains := make([]float32, len(shapes))
	parallel(len(shapes), func(number int) {
		set := fitter.set
		set.sprites[index] = shapes[number]
		for cell := range fitter.choices {
			if old.covers(cell%24) || shapes[number].covers(cell%24) {
				gains[number] += fitter.choices[cell].cost - fitter.solveCell(cell, &set).cost
			}
		}
	})
	best, bestGain := old, float32(0.01)
	for number, gain := range gains {
		if gain > bestGain {
			best, bestGain = shapes[number], gain
		}
	}
	if best != old {
		fitter.set.sprites[index] = best
		fitter.refresh()
	}
	return best
}

func (fitter *layoutFitter) recolour() {
	for slot := range fitter.set.shared {
		best, bestTotal := fitter.set.shared[slot], fitter.total()
		for level := 0; level < 8; level++ {
			fitter.set.shared[slot] = level
			fitter.refresh()
			if total := fitter.total(); total < bestTotal-0.01 {
				best, bestTotal = level, total
			}
		}
		fitter.set.shared[slot] = best
		fitter.refresh()
	}
}

func (fitter *layoutFitter) reorder() {
	for first := range fitter.set.sprites {
		for second := first + 1; second < len(fitter.set.sprites); second++ {
			one, two := fitter.set.sprites[first], fitter.set.sprites[second]
			if one.x >= two.x+two.width() || two.x >= one.x+one.width() {
				continue
			}
			before := fitter.total()
			fitter.set.sprites[first], fitter.set.sprites[second] = two, one
			fitter.refresh()
			if fitter.total() >= before-0.01 {
				fitter.set.sprites[first], fitter.set.sprites[second] = one, two
				fitter.refresh()
			}
		}
	}
}

func (fitter *layoutFitter) picture() []int {
	result := make([]int, imageSize*imageSize)
	fitter.study.bits[fitter.bank] = make([]bool, imageSize*imageSize)
	for cell, choice := range fitter.choices {
		for number, pixel := range studyCellPixels(cell) {
			set := []int{choice.fore}
			if level := choice.behind[number/16][number%8]; level != choice.fore {
				set = append(set, level)
			}
			result[pixel] = fitter.study.nearest(pixel, fitter.bank, set)
		}
	}
	return result
}

func (set *spriteSet) describe() string {
	sprites := slices.Clone(set.sprites[:])
	var result strings.Builder
	for number, sprite := range sprites {
		mode := "hires"
		if sprite.multi {
			mode = "multi"
		}
		fmt.Fprintf(&result, "    sprite %d: x %4d, width %d, %s, %d px pixels, colour %d\n", number, sprite.x, sprite.width(), mode, sprite.pixelWidth(), sprite.colour)
	}
	return result.String()
}

func (study *bandStudy) glaring(pictures [2][]int) int {
	count := 0
	for bank, picture := range pictures {
		for index, level := range picture {
			if math.Abs(study.circle(study.value(index, bank)-float64(level))) >= 2 {
				count++
			}
		}
	}
	return count
}
