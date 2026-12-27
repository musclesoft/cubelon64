package main

import (
	"math"
	"slices"
)

const (
	blockSide      = 4
	smoothSweeps   = 4
	smoothOffLevel = 4.0
	smoothSpeckle  = 0.15
)

const (
	averageFrame     = 1
	denseTurnColours = 6
)

var denseTurnShares = []float64{1, 0.33, 0}

type smoothPixel struct {
	bank, frame, index int
}

type smoothVariable struct {
	pixel    int
	places   []smoothPixel
	sourceOf []int
	sources  []int
}

type smoother struct {
	block      float64
	blurred    [6][]float64
	dense      []bool
	errors     [6][]float64
	jump       float64
	jumpShares []float64
	levels     [6][]int
	links      [2]*spriteLinks
	pattern    float64
	rotation   float64
	rows       [][]int
	stuck      float64
	tone       float64
	truth      *bandStudy
	turnShare  []float64
	wanted     [6][]int
	runs       []int
	uniform    [6][]int
}

func smoothPixels(truth *bandStudy, plan *ysplitPlan, fit tallFit) tallFit {
	const area = imageSize * imageSize
	var maps [][]int
	for frame := range plan.Layouts {
		maps = append(maps, separateUpperCopies(plan.displayMap(frame)))
	}
	state := &smoother{block: float64(studySetting("RIPPLE_RS_BLOCK", 30000)) / 100, pattern: patternWeight(), stuck: float64(studySetting("RIPPLE_RS_BREAK", 1000)) / 100, rotation: float64(studySetting("RIPPLE_RS_TURN", 3000)) / 100, jump: float64(studySetting("RIPPLE_RS_JUMP", 5000)) / 100, tone: float64(studySetting("RIPPLE_RS_TONE", 600)) / 100, truth: truth}
	state.rows = maps
	for number := range state.levels {
		state.levels[number] = append([]int(nil), fit.pictures[number/3][number%3]...)
		state.errors[number] = make([]float64, area)
		state.blurred[number] = make([]float64, area)
	}
	for number := range state.levels {
		for index, level := range state.levels[number] {
			state.add(number, index, truth.circle(float64(level)-state.target(number, index)))
		}
	}
	for number := range state.wanted {
		state.wanted[number] = patternLevels(truth, fit.stored.home, maps[number%3], number)
	}
	state.dense, state.turnShare = make([]bool, layoutCells), make([]float64, layoutCells)
	exempt := studySetting("RIPPLE_RS_EXEMPT", 6)
	for cell := range state.turnShare {
		state.turnShare[cell] = 1
		colours := truth.idealColours(cell)
		state.dense[cell] = exempt > 0 && colours >= exempt
		if level := colours - denseTurnColours; level >= 0 {
			state.turnShare[cell] = denseTurnShares[min(level, len(denseTurnShares)-1)]
		}
	}
	state.jumpShares = edgeJumpShares(state.dense, float64(studySetting("RIPPLE_RS_EDGE", 50))/100)
	state.runs = make([]int, area)
	for number := range state.uniform {
		state.uniform[number] = make([]int, area)
	}
	for corner := range state.runs {
		if corner%imageSize < imageSize-1 && corner/imageSize < imageSize-1 {
			for number := range state.uniform {
				state.uniform[number][corner] = state.square(number, corner)
			}
			state.runs[corner] = state.countRuns(corner)
		}
	}
	stored := fit.stored
	if studySetting("RIPPLE_YSPLIT_SPRITESET", 1) == 1 {
		for bank := range state.links {
			state.links[bank] = newSpriteLinks(stored, plan, maps, fit.underlay, bank)
		}
	}
	var shown [2 * area][]smoothPixel
	for frame, rows := range maps {
		for line, row := range rows {
			for x := 0; x < imageSize; x++ {
				shown[row*imageSize+x] = append(shown[row*imageSize+x], smoothPixel{frame: frame, index: line*imageSize + x})
			}
		}
	}
	var variables []*smoothVariable
	for pixel := range shown {
		sources, owned := stored.linkedPixels(pixel)
		if !owned {
			continue
		}
		variable := &smoothVariable{pixel: pixel, sources: sources}
		for _, source := range sources {
			for _, place := range shown[source] {
				variable.places, variable.sourceOf = append(variable.places, place), append(variable.sourceOf, source)
			}
		}
		if len(variable.places) > 0 {
			variables = append(variables, variable)
		}
	}
	choose := func(variable *smoothVariable, optimise bool) (float64, bool) {
		apply := func(bank int, bit bool) float64 {
			total := 0.0
			for number, place := range variable.places {
				source := variable.sourceOf[number]
				cell := cellOf(source)
				level := stored.fore[bank][cell]
				if !bit {
					level = fit.underlay.levelAt(bank, source, stored.back[bank][cell])
				}
				place.bank = bank
				total += state.set(place, level)
			}
			return total
		}
		current := [2]bool{stored.bits[0][variable.pixel], stored.bits[1][variable.pixel]}
		start := apply(0, current[0]) + apply(1, current[1])
		if !optimise {
			return start, false
		}
		best, bestChange, total := current, 0.0, 0.0
		for _, step := range []struct {
			bank int
			flip [2]bool
		}{{0, [2]bool{true, false}}, {1, [2]bool{true, true}}, {0, [2]bool{false, true}}} {
			bits := [2]bool{current[0] != step.flip[0], current[1] != step.flip[1]}
			total += apply(step.bank, bits[step.bank])
			if total < bestChange-1e-9 {
				best, bestChange = bits, total
			}
		}
		back := 0.0
		for bank := range best {
			back += apply(bank, best[bank])
			for _, source := range variable.sources {
				stored.bits[bank][source] = best[bank]
			}
		}
		return start + total + back, best != current
	}
	for sweep := 0; sweep < smoothSweeps; sweep++ {
		changed := false
		for _, variable := range variables {
			_, moved := choose(variable, true)
			changed = changed || moved
		}
		if !changed {
			break
		}
	}
	state.repaint(stored, fit.underlay, variables, choose)
	if studySetting("RIPPLE_RS_RECOLOUR", 1) == 1 {
		for round := 0; round < studySetting("RIPPLE_RS_ROUNDS", 3); round++ {
			state.recolour(stored, variables, choose)
			state.repaint(stored, fit.underlay, variables, choose)
		}
	}
	for number := range state.levels {
		fit.pictures[number/3][number%3] = state.levels[number]
	}
	return fit
}

func (state *smoother) recolour(stored *bandStudy, variables []*smoothVariable, choose func(*smoothVariable, bool) (float64, bool)) {
	owner := func(cell int) int {
		return slices.Min(stored.linkedCells(cell))
	}
	var members [layoutCells][]*smoothVariable
	var faulty [layoutCells]bool
	for _, variable := range variables {
		cell := owner(cellOf(variable.pixel))
		members[cell] = append(members[cell], variable)
		for _, place := range variable.places {
			x, y := place.index%imageSize, place.index/imageSize
			if x < imageSize-1 && y < imageSize-1 && state.runs[place.index] > 0 {
				faulty[cell] = true
			}
			for number := range state.levels {
				levels := state.levels[number]
				if x < imageSize-1 && ringDistance(levels[place.index], levels[place.index+1]) > 1 || y < imageSize-1 && ringDistance(levels[place.index], levels[place.index+imageSize]) > 1 {
					faulty[cell] = true
				}
			}
		}
	}
	var phases [4][]int
	for cell, pixels := range members {
		if faulty[cell] && len(pixels) > 0 {
			phase := cell%bandCells%2 + 2*(cell/bandCells%2)
			phases[phase] = append(phases[phase], cell)
		}
	}
	retry := func(cell int) {
		pixels := members[cell]
		cells := stored.linkedCells(cell)
		for bank := 0; bank < 2; bank++ {
			var wanted [8]bool
			for _, variable := range pixels {
				for _, place := range variable.places {
					value := state.target(bank*3+place.frame, place.index)
					wanted[mod(int(math.Floor(value)), 8)], wanted[mod(int(math.Ceil(value)), 8)] = true, true
				}
			}
			remember := func() []bool {
				var result []bool
				for _, variable := range pixels {
					result = append(result, stored.bits[0][variable.pixel], stored.bits[1][variable.pixel])
				}
				return result
			}
			apply := func(fore, back int, bits []bool, optimise bool) float64 {
				for _, each := range cells {
					stored.fore[bank][each], stored.back[bank][each] = fore, back
				}
				total := 0.0
				for number, variable := range pixels {
					for side := range stored.bits {
						for _, source := range variable.sources {
							stored.bits[side][source] = bits[2*number+side]
						}
					}
					change, _ := choose(variable, optimise)
					total += change
				}
				return total
			}
			originalFore, originalBack := stored.fore[bank][cell], stored.back[bank][cell]
			original := remember()
			bestFore, bestBack, bestBits, bestChange := originalFore, originalBack, original, -1e-6
			for fore := range wanted {
				for back := range wanted {
					if !wanted[fore] || !wanted[back] || fore == back || stored.partners(fore, back) {
						continue
					}
					change := apply(fore, back, original, true)
					if change < bestChange {
						bestFore, bestBack, bestBits, bestChange = fore, back, remember(), change
					}
					apply(originalFore, originalBack, original, false)
				}
			}
			apply(bestFore, bestBack, bestBits, false)
		}
	}
	for _, cells := range phases {
		parallel(len(cells), func(number int) { retry(cells[number]) })
	}
}

func (state *smoother) repaint(stored *bandStudy, underlay *spriteUnderlay, variables []*smoothVariable, choose func(*smoothVariable, bool) (float64, bool)) {
	var members [2][layoutCells][]*smoothVariable
	var linked [2][]*smoothVariable
	var phases [4][]int
	var listed [layoutCells]bool
	for _, variable := range variables {
		cell := cellOf(variable.pixel)
		if !listed[cell] {
			phase := cell%bandCells%2 + 2*(cell/bandCells%2)
			phases[phase], listed[cell] = append(phases[phase], cell), true
		}
		for bank := range members {
			if links := state.links[bank]; links != nil {
				if _, _, joined := links.root(variable.pixel); joined {
					linked[bank] = append(linked[bank], variable)
					continue
				}
			}
			members[bank][cell] = append(members[bank][cell], variable)
		}
	}
	optimiseGroups := func(bank int, groups []*spriteGroup, shared bool) {
		for _, group := range groups {
			var bits []bool
			for _, variable := range group.pixels {
				bits = append(bits, stored.bits[0][variable.pixel], stored.bits[1][variable.pixel])
			}
			sprites := []int{group.sprite}
			if hires := underlay.stackedOn(bank, group.sprite); hires >= 0 {
				sprites = append(sprites, hires)
			}
			targets := func(sprite, source int) []uint8 {
				return underlay.spriteCodes(bank, underlay.covering(bank, sprite, source))
			}
			current := func() []uint8 {
				var result []uint8
				for _, sprite := range sprites {
					for _, variable := range group.pixels {
						result = append(result, targets(sprite, variable.sources[0])[variable.sources[0]])
					}
				}
				return result
			}
			apply := func(codes []uint8, bits []bool, optimise bool) float64 {
				total := 0.0
				for number, variable := range group.pixels {
					for _, source := range variable.sources {
						for layer, sprite := range sprites {
							targets(sprite, source)[source] = codes[layer*len(group.pixels)+number]
						}
						for side := range stored.bits {
							stored.bits[side][source] = bits[2*number+side]
						}
					}
					change, _ := choose(variable, optimise)
					total += change
				}
				return total
			}
			original := current()
			best, bestBits, bestChange := original, bits, -1e-6
			if shared && !slices.ContainsFunc(underlay.codeChoices(bank, group, sprites), func(codes []uint8) bool { return slices.Equal(codes, original) }) {
				bestChange = math.Inf(1)
			}
			for _, codes := range underlay.codeChoices(bank, group, sprites) {
				if slices.Equal(codes, original) {
					continue
				}
				if change := apply(codes, bits, true); change < bestChange {
					var found []bool
					for _, variable := range group.pixels {
						found = append(found, stored.bits[0][variable.pixel], stored.bits[1][variable.pixel])
					}
					best, bestBits, bestChange = codes, found, change
				}
				apply(original, bits, false)
			}
			apply(best, bestBits, false)
		}
	}
	for _, cells := range phases {
		parallel(len(cells), func(number int) {
			for bank := range members {
				optimiseGroups(bank, underlay.spriteGroups(bank, members[bank][cells[number]]), false)
			}
		})
	}
	for bank := range linked {
		if state.links[bank] == nil {
			continue
		}
		var columns [bandCells][]*spriteGroup
		for _, group := range underlay.linkedGroups(bank, linked[bank], state.links[bank]) {
			columns[group.corner/8] = append(columns[group.corner/8], group)
		}
		for parity := 0; parity < 2; parity++ {
			parity := parity
			parallel(bandCells/2, func(number int) { optimiseGroups(bank, columns[2*number+parity], true) })
		}
	}
}

type spriteGroup struct {
	corner, sprite int
	pixels         []*smoothVariable
}

func (underlay *spriteUnderlay) spriteGroups(bank int, variables []*smoothVariable) []*spriteGroup {
	var groups []*spriteGroup
	for _, variable := range variables {
		x := variable.pixel % imageSize
		for sprite := 0; sprite < 8; sprite++ {
			shape := underlay.spriteShape(bank, sprite)
			if shape.unused || x < shape.x || x >= shape.x+shape.width() || underlay.stackedUnder(bank, sprite) {
				continue
			}
			corner := variable.pixel - (x-shape.x)%shape.pixelWidth() - variable.pixel/imageSize%2*imageSize
			index := slices.IndexFunc(groups, func(group *spriteGroup) bool { return group.sprite == sprite && group.corner == corner })
			if index < 0 {
				index, groups = len(groups), append(groups, &spriteGroup{corner: corner, sprite: sprite})
			}
			groups[index].pixels = append(groups[index].pixels, variable)
		}
	}
	return groups
}

func (underlay *spriteUnderlay) stackedOn(bank, sprite int) int {
	shape := underlay.spriteShape(bank, sprite)
	if !shape.multi {
		return -1
	}
	for other := 0; other < 8; other++ {
		if each := underlay.spriteShape(bank, other); !each.unused && !each.multi && each.x == shape.x && each.expand == shape.expand {
			return other
		}
	}
	return -1
}

func (underlay *spriteUnderlay) stackedUnder(bank, sprite int) bool {
	for other := 0; other < 8; other++ {
		if underlay.stackedOn(bank, other) == sprite {
			return true
		}
	}
	return false
}

func (underlay *spriteUnderlay) codeChoices(bank int, group *spriteGroup, sprites []int) [][]uint8 {
	shape := underlay.spriteShape(bank, group.sprite)
	options := 2
	if shape.multi {
		options = 4
	}
	lit := 1
	if len(sprites) > 1 {
		lit = 4
	}
	var result [][]uint8
	for code := 0; code < options; code++ {
		for mask := 0; mask < lit; mask++ {
			codes := make([]uint8, len(sprites)*len(group.pixels))
			for number, variable := range group.pixels {
				codes[number] = uint8(code)
				if len(sprites) > 1 {
					x := variable.pixel % imageSize
					if x < shape.x || x >= shape.x+shape.width() {
						x = imageSize - 1 - x
					}
					half := (x - shape.x) % shape.pixelWidth() / (shape.pixelWidth() / 2)
					codes[len(group.pixels)+number] = uint8(mask >> half & 1)
				}
			}
			result = append(result, codes)
		}
	}
	return result
}

func (underlay *spriteUnderlay) covering(bank, sprite, source int) int {
	shape := underlay.spriteShape(bank, sprite)
	if x := source % imageSize; x >= shape.x && x < shape.x+shape.width() {
		return sprite
	}
	return underlay.mirrorPartner(sprite)
}

func (study *bandStudy) linkedPixels(pixel int) ([]int, bool) {
	const area = imageSize * imageSize
	x, row := pixel%imageSize, pixel/imageSize/8
	if pixel >= area {
		const kept = (stripColumn + 1) * 8
		if !study.leftRightFolded() {
			return []int{pixel}, true
		}
		if x >= kept {
			return nil, false
		}
		if mirrored := imageSize - 1 - x; mirrored >= kept {
			return []int{pixel, pixel - x + mirrored}, true
		}
		return []int{pixel}, true
	}
	if row >= study.keptRows() || study.leftRightFolded() && x >= study.keptColumns(row)*8 {
		return nil, false
	}
	sources := []int{pixel}
	if study.leftRightFolded() && imageSize-1-x >= study.keptColumns(row)*8 {
		sources = append(sources, pixel-x+imageSize-1-x)
	}
	if study.folded() {
		for _, source := range sources {
			sources = append(sources, area-1-source)
		}
	}
	return sources, true
}

func (study *bandStudy) linkedCells(cell int) []int {
	cells := []int{cell}
	if study.leftRightFolded() {
		cells = append(cells, study.mirrored(cell))
	}
	if study.folded() {
		for _, each := range cells {
			cells = append(cells, layoutCells-1-each)
		}
	}
	return cells
}

func idealValue(truth *bandStudy, bank, frame, index int) float64 {
	return 8*(truth.phase[index]+frameDrift(frame)) + float64(bank)/2
}

func (state *smoother) target(number, index int) float64 {
	return shownValue(state.truth, number/3, number%3, index, state.rows[number%3])
}

func shownValue(truth *bandStudy, bank, frame, index int, rows []int) float64 {
	if rows[index/imageSize] >= imageSize {
		frame = averageFrame
	}
	return idealValue(truth, bank, frame, index)
}

func (state *smoother) add(number, index int, change float64) {
	state.errors[number][index] += change
	x, y := index%imageSize, index/imageSize
	for row := max(0, y-1); row <= min(imageSize-1, y+1); row++ {
		for column := max(0, x-1); column <= min(imageSize-1, x+1); column++ {
			state.blurred[number][row*imageSize+column] += change * float64((2-max(row-y, y-row))*(2-max(column-x, x-column))) / 16
		}
	}
}

func (state *smoother) set(place smoothPixel, level int) float64 {
	number := place.bank*3 + place.frame
	old := state.levels[number][place.index]
	if old == level {
		return 0
	}
	before := state.energy(number, place.index)
	state.levels[number][place.index] = level
	state.refresh(number, place.index)
	error := state.truth.circle(float64(level) - state.target(number, place.index))
	state.add(number, place.index, error-state.errors[number][place.index])
	return state.energy(number, place.index) - before
}

func (state *smoother) energy(number, index int) float64 {
	x, y := index%imageSize, index/imageSize
	total := smoothOffLevel * math.Max(0, math.Abs(state.errors[number][index])-1)
	strict := 1.0
	if state.dense[cellOf(index)] {
		strict = 0
	}
	if state.levels[number][index] != state.wanted[number][index] {
		total += strict * state.pattern
	}
	for row := max(0, y-1); row <= min(imageSize-1, y+1); row++ {
		for column := max(0, x-1); column <= min(imageSize-1, x+1); column++ {
			value := state.blurred[number][row*imageSize+column]
			total += state.tone * value * value
		}
	}
	for _, offset := range [][2]int{{0, 0}, {-1, 0}, {1, 0}, {0, -1}, {0, 1}} {
		if state.stray(number, x+offset[0], y+offset[1]) {
			total += smoothSpeckle
		}
	}
	level := state.levels[number][index]
	for _, offset := range [][2]int{{-1, 0}, {1, 0}, {0, -1}, {0, 1}} {
		if column, row := x+offset[0], y+offset[1]; column >= 0 && row >= 0 && column < imageSize && row < imageSize {
			total += state.jumpShares[cellOf(index)] * state.jump * float64(max(0, ringDistance(level, state.levels[number][row*imageSize+column])-1))
		}
	}
	small := 0
	for top := max(0, y-1); top <= min(imageSize-2, y); top++ {
		for left := max(0, x-1); left <= min(imageSize-2, x); left++ {
			runs := state.runs[top*imageSize+left]
			total, small = total+state.stuck*float64(runs), small+runs
		}
	}
	for top := max(0, y-blockSide+1); small > 0 && top <= min(imageSize-blockSide, y); top++ {
		for left := max(0, x-blockSide+1); left <= min(imageSize-blockSide, x); left++ {
			if state.stuckBlock(top*imageSize + left) {
				total += state.block
			}
		}
	}
	return total + state.turnShare[cellOf(index)]*state.rotation*float64(state.backwards(index))/3
}

func (state *smoother) speckle(number, x, y int) bool {
	if x <= 0 || y <= 0 || x >= imageSize-1 || y >= imageSize-1 {
		return false
	}
	levels, index := state.levels[number], y*imageSize+x
	level := levels[index]
	return levels[index-1] != level && levels[index+1] != level && levels[index-imageSize] != level && levels[index+imageSize] != level
}

func (state *smoother) stray(number, x, y int) bool {
	return state.speckle(number, x, y) && state.levels[number][y*imageSize+x] != state.wanted[number][y*imageSize+x]
}

func (state *smoother) refresh(number, index int) {
	x, y := index%imageSize, index/imageSize
	for top := max(0, y-1); top <= min(imageSize-2, y); top++ {
		for left := max(0, x-1); left <= min(imageSize-2, x); left++ {
			corner := top*imageSize + left
			if level := state.square(number, corner); level != state.uniform[number][corner] {
				state.uniform[number][corner] = level
				state.runs[corner] = state.countRuns(corner)
			}
		}
	}
}

func (state *smoother) square(number, corner int) int {
	levels := state.levels[number]
	level := levels[corner]
	if levels[corner+1] != level || levels[corner+imageSize] != level || levels[corner+imageSize+1] != level {
		return -1
	}
	return level
}

func (state *smoother) countRuns(corner int) int {
	const run = 4
	result := 0
	for start := range state.uniform {
		level := state.uniform[start][corner]
		stuck := level >= 0
		for step := start + 1; step < start+run && stuck; step++ {
			other := state.uniform[step%6][corner]
			stuck = other >= 0 && (other+step/6)%8 == level
		}
		if stuck {
			result++
		}
	}
	return result
}

func (state *smoother) stuckBlock(corner int) bool {
	const run, steps = 4, 6
	var uniform [steps]int
	mixed := 0
	for number := range uniform {
		levels := state.levels[number]
		uniform[number] = levels[corner]
		for offset := 1; offset < blockSide*blockSide; offset++ {
			if levels[corner+offset/blockSide*imageSize+offset%blockSide] != uniform[number] {
				uniform[number] = -1
				mixed++
				break
			}
		}
		if mixed > steps-run {
			return false
		}
	}
	for start, level := range uniform {
		stuck := level >= 0
		for step := start + 1; step < start+run && stuck; step++ {
			other := uniform[step%steps]
			stuck = other >= 0 && (other+step/steps)%8 == level
		}
		if stuck {
			return true
		}
	}
	return false
}

func (state *smoother) backwards(index int) int {
	result := 0
	for frame := 0; frame < 3; frame++ {
		first, second := state.levels[frame][index], state.levels[3+frame][index]
		if mod(second-first, 8) > 1 {
			result++
		}
		if mod(first+1-second, 8) > 1 {
			result++
		}
	}
	return result
}

func patternWeight() float64 {
	return float64(studySetting("RIPPLE_RS_PATTERN", 30)) / 100
}

func edgeJumpShares(dense []bool, edge float64) []float64 {
	const side = imageSize / 8
	result := make([]float64, len(dense))
	for cell := range result {
		x, y := cell%side, cell/side
		switch {
		case !dense[cell]:
			result[cell] = 1
		case x > 0 && !dense[cell-1], x < side-1 && !dense[cell+1], y > 0 && !dense[cell-side], y < side-1 && !dense[cell+side]:
			result[cell] = edge
		}
	}
	return result
}

func patternLevels(truth *bandStudy, home, rows []int, number int) []int {
	result := make([]int, imageSize*imageSize)
	for index := range result {
		source := rows[index/imageSize]*imageSize + index%imageSize
		threshold := truth.threshold[home[source/imageSize]%8*8+source%8]
		result[index] = mod(int(math.Floor(shownValue(truth, number/3, number%3, index, rows)+threshold)), 8)
	}
	return result
}
