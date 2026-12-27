package main

import (
	"cmp"
	"math"
	"slices"
)

const (
	sampleRows      = 3
	seamSamples     = 8
	seamWeight      = 4.0
	seamMargin      = 0.1
	sharedFinalists = 4
	tallSteps       = 64
	flatPenalty     = 1
)

type tallFit struct {
	colours  [2]tallColours
	pictures splitLevels
	stored   *bandStudy
	underlay *spriteUnderlay
}

type tallColours struct {
	own    [8]int
	shared [2]int
}

type tallCosts [4][8][8][8]float32

type tallMove struct {
	apply   func(colours *tallColours, option int)
	columns []int
	options int
}

type tallLayout struct {
	banned  [8][8]bool
	initial [2]tallColours
	moves   []tallMove
	shared  func(colours *tallColours, option int)
	solve   func(choice *cellChoice, costs *tallCosts, cell int, colours *tallColours, limit float32)
	sprites *underlayLayout
}

type tallFitter struct {
	bank   int
	shown  []bool
	layout *tallLayout
	main   []tallCosts
	sample bool
	study  *bandStudy
	upper  []tallCosts
}

func fitTall(truth *bandStudy, plan *ysplitPlan, fixed *[2]tallColours) tallFit {
	weight := blendWeight()
	blended := fitBlended(truth, plan, fixed, weight)
	if plan.hasCuts() || weight == 0 {
		return blended
	}
	plain := fitBlended(truth, plan, fixed, 0)
	if splitScore(truth, plain.pictures, plan) < splitScore(truth, blended.pictures, plan) {
		return plain
	}
	return blended
}

func fitBlended(truth *bandStudy, plan *ysplitPlan, fixed *[2]tallColours, weight float64) tallFit {
	return fitChosen(truth, plan, weight, func(fitter *tallFitter, bank int) tallColours {
		if fixed != nil {
			return fixed[bank]
		}
		return fitter.bestColours(fitter.layout.initial[bank])
	})
}

func fitChosen(truth *bandStudy, plan *ysplitPlan, weight float64, choose func(fitter *tallFitter, bank int) tallColours) tallFit {
	const stored2 = 2 * imageSize * imageSize
	var maps [][]int
	for frame := range plan.Layouts {
		rows := plan.displayMap(frame)
		if plan.Second || studySetting("RIPPLE_YSPLIT_ALTERNATE", 0) == 1 {
			rows = separateUpperCopies(rows)
		}
		maps = append(maps, rows)
	}
	source := sourceLines(truth.segment)
	phase := averagePosition(append(append([]float64(nil), plan.Phase...), plan.Phase...), source, maps)
	if truth.folded() {
		phase = turnedTarget(phase, source, maps)
	}
	stored := &bandStudy{bands: 8, cellColors: 2, phase: phase[:imageSize*imageSize], pieces: truth.pieces, segment: truth.segment, threshold: truth.threshold, ownGroups: truth.ownGroups}
	stored.blend = weight
	full := *stored
	full.phase = phase
	stored.home, full.home = homeRows(maps), homeRows(maps)
	layouts := newTallLayouts(stored)
	underlay := &spriteUnderlay{layout: layouts[0].sprites}
	var levels [2][]int
	var colours [2]tallColours
	var fitters [2]*tallFitter
	for bank := 0; bank < 2; bank++ {
		if underlay.layout == nil {
			underlay.codes[bank] = make([]uint8, stored2)
		} else {
			for sprite := range underlay.layout.codes[bank] {
				underlay.layout.codes[bank][sprite] = make([]uint8, stored2)
			}
		}
		full.bits[bank] = make([]bool, stored2)
		full.fore[bank], full.back[bank] = make([]int, layoutCells), make([]int, layoutCells)
		stored.bits[bank] = full.bits[bank][:imageSize*imageSize]
		stored.fore[bank], stored.back[bank] = full.fore[bank], full.back[bank]
		fitters[bank] = newTallFitter(stored, layouts[bank], truth.phase, maps, bank)
		fitters[bank].shown = shownPixels(maps)
		colours[bank] = choose(fitters[bank], bank)
		underlay.own[bank], underlay.shared[bank] = colours[bank].own, colours[bank].shared
		levels[bank] = fitters[bank].realise(&full, underlay, &colours[bank])
	}
	orderColours(fitters, &full, underlay, &colours, levels, maps)
	if stored.leftRightFolded() {
		stored.mirrorLeftRight(underlay, levels)
	} else if stored.folded() {
		for bank := 0; bank < 2; bank++ {
			stored.turnTopHalf(underlay, bank)
		}
	}
	stored.requireFolded(underlay)
	for bank := 0; bank < 2; bank++ {
		fitters[bank].fillUpperRows(&full, underlay, &colours[bank])
	}
	orderUpperRows(&full, underlay, maps)
	orderSeamSprites(&full, underlay, maps)
	var result splitLevels
	for bank := range result {
		for frame := range result[bank] {
			picture := make([]int, imageSize*imageSize)
			for line := 0; line < imageSize; line++ {
				row := maps[frame][line]
				for x := 0; x < imageSize; x++ {
					pixel := row*imageSize + x
					cell := cellOf(pixel)
					level := full.fore[bank][cell]
					if !full.bits[bank][pixel] {
						level = underlay.levelAt(bank, pixel, full.back[bank][cell])
					}
					picture[line*imageSize+x] = level
				}
			}
			result[bank][frame] = picture
		}
	}
	return tallFit{colours: colours, pictures: result, stored: &full, underlay: underlay}
}

func newTallLayout(study *bandStudy) *tallLayout {
	var banned [8][8]bool
	for first := range banned {
		for second := range banned[first] {
			banned[first][second] = study.partners(first, second)
		}
	}
	if study.paired() {
		return pairedTallLayout(banned)
	}
	if study.symmetric() {
		return symmetricTallLayout(study, banned)
	}
	return columnTallLayout(study, banned)
}

func pairedTallLayout(banned [8][8]bool) *tallLayout {
	layout := &tallLayout{banned: banned, sprites: &underlayLayout{}}
	initial := tallColours{shared: [2]int{7, 6}}
	var all []int
	for pair := 0; pair < pairCount; pair++ {
		hires, multi := pairedHires[pair], pairedMulti[pair]
		layout.sprites.sprites[hires] = layoutSprite{expand: true, x: pair * pairWidth}
		layout.sprites.sprites[multi] = layoutSprite{expand: true, multi: true, x: pair * pairWidth}
		initial.own[hires], initial.own[multi] = 2, 3
		all = append(all, columnRange(pair*pairCellWidth, pairCellWidth)...)
	}
	for pair := 0; pair < pairCount/2; pair++ {
		twin := pairCount - 1 - pair
		hires, multi := pairedHires[pair], pairedMulti[pair]
		twinHires, twinMulti := pairedHires[twin], pairedMulti[twin]
		columns := append(columnRange(pair*pairCellWidth, pairCellWidth), columnRange(twin*pairCellWidth, pairCellWidth)...)
		layout.moves = append(layout.moves, tallMove{columns: columns, options: 64, apply: func(colours *tallColours, option int) {
			colours.own[hires], colours.own[multi] = option/8, option%8
			colours.own[twinHires], colours.own[twinMulti] = option/8, option%8
		}})
	}
	layout.shared = setShared
	layout.moves = append(layout.moves, tallMove{columns: all, options: 64, apply: setShared})
	layout.initial = [2]tallColours{initial, initial}
	layout.solve = func(choice *cellChoice, costs *tallCosts, cell int, colours *tallColours, limit float32) {
		pair := cell % bandCells / pairCellWidth
		solvePairedCell(&banned, choice, costs, pairedHires[pair], pairedMulti[pair], colours, limit)
	}
	return layout
}

func setShared(colours *tallColours, option int) {
	colours.shared = [2]int{option / 8, option % 8}
}

func columnRange(first, count int) []int {
	result := make([]int, count)
	for index := range result {
		result[index] = first + index
	}
	return result
}

func solvePairedCell(banned *[8][8]bool, choice *cellChoice, costs *tallCosts, hiresSprite, multiSprite int, colours *tallColours, limit float32) {
	fore, hires := choice.fore, colours.own[hiresSprite]
	options := [4]int{choice.back, colours.shared[0], colours.own[multiSprite], colours.shared[1]}
	for line := 0; line < 4 && choice.cost < limit; line++ {
		for block := 0; block < 2; block++ {
			blockCost := float32(math.Inf(1))
			for code, level := range options {
				if banned[fore][level] {
					continue
				}
				cost, shown := float32(0), [2]int{level, level}
				for half := range shown {
					left, right := &costs[line][4*block+2*half][fore], &costs[line][4*block+2*half+1][fore]
					plain := left[level] + right[level]
					if lit := left[hires] + right[hires]; !banned[fore][hires] && lit < plain {
						shown[half], plain = hires, lit
					}
					cost += plain
				}
				if cost >= blockCost {
					continue
				}
				blockCost = cost
				for x := 4 * block; x < 4*block+4; x++ {
					half := (x - 4*block) / 2
					choice.codes[line][multiSprite][x] = uint8(code)
					choice.behind[line][x] = shown[half]
					choice.codes[line][hiresSprite][x] = 0
					if shown[half] != level {
						choice.codes[line][hiresSprite][x] = 1
					}
				}
			}
			choice.cost += blockCost
		}
	}
}

func symmetricTallLayout(study *bandStudy, banned [8][8]bool) *tallLayout {
	layout := &tallLayout{banned: banned, sprites: &underlayLayout{}}
	var mirror [8]int
	for sprite := range mirror {
		mirror[sprite] = (sprite + spriteSources) % len(mirror)
	}
	for source, shape := range symmetricSources {
		layout.sprites.sprites[source] = shape
		shape.x = imageSize - shape.x - shape.width()
		layout.sprites.sprites[mirror[source]] = shape
	}
	for bank := range layout.initial {
		layout.initial[bank].shared = symmetricShared[bank]
		for sprite := range mirror {
			layout.initial[bank].own[sprite] = symmetricColours[bank][sprite%spriteSources]
		}
	}
	var all []int
	for column := 0; column < bandCells; column++ {
		all = append(all, column)
	}
	layout.shared = setShared
	layout.moves = append(layout.moves, tallMove{columns: all, options: 64, apply: setShared})
	for source := range symmetricSources {
		source := source
		var columns []int
		for column := 0; column < bandCells; column++ {
			if layout.sprites.sprites[source].covers(column) || layout.sprites.sprites[mirror[source]].covers(column) {
				columns = append(columns, column)
			}
		}
		layout.moves = append(layout.moves, tallMove{columns: columns, options: study.bands, apply: func(colours *tallColours, option int) {
			colours.own[source], colours.own[mirror[source]] = option, option
		}})
	}
	layering := &layoutFitter{banned: banned, mirror: &mirror, study: study}
	layout.solve = func(choice *cellChoice, costs *tallCosts, cell int, colours *tallColours, limit float32) {
		set := spriteSet{shared: colours.shared, sprites: layout.sprites.sprites}
		for sprite := range set.sprites {
			set.sprites[sprite].colour = colours.own[sprite]
		}
		left := cell % bandCells * 8
		for pair := 0; pair < 4 && choice.cost < limit; pair++ {
			behind := &choice.behind[pair]
			for x := range behind {
				behind[x] = choice.back
			}
			var taken [8]uint8
			for index := len(set.sprites) - 1; index >= 0; index-- {
				if set.sprites[index].covers(cell % bandCells) {
					layering.layer(choice, pair, &costs[pair], &set, index, left, &taken)
				}
			}
			for x, level := range behind {
				choice.cost += costs[pair][x][choice.fore][level]
			}
		}
	}
	return layout
}

func columnTallLayout(study *bandStudy, banned [8][8]bool) *tallLayout {
	layout := &tallLayout{banned: banned}
	initial := tallColours{shared: [2]int{0, study.bands / 2}}
	for sprite := range initial.own {
		initial.own[sprite] = study.bands / 4
	}
	layout.initial = [2]tallColours{initial, initial}
	layout.shared = setShared
	layout.moves = append(layout.moves, tallMove{columns: columnRange(0, bandCells), options: 64, apply: setShared})
	for _, group := range study.ownGroups {
		group := group
		var columns []int
		for _, sprite := range group {
			columns = append(columns, columnRange(sprite*3, 3)...)
		}
		layout.moves = append(layout.moves, tallMove{columns: columns, options: study.bands, apply: func(colours *tallColours, option int) {
			for _, sprite := range group {
				colours.own[sprite] = option
			}
		}})
	}
	layout.solve = func(choice *cellChoice, costs *tallCosts, cell int, colours *tallColours, limit float32) {
		solveColumnCell(&banned, choice, costs, cell%bandCells/3, colours, limit)
	}
	return layout
}

func solveColumnCell(banned *[8][8]bool, choice *cellChoice, costs *tallCosts, sprite int, colours *tallColours, limit float32) {
	fore := choice.fore
	options := [4]int{choice.back, colours.shared[0], colours.own[sprite], colours.shared[1]}
	for line := 0; line < 4 && choice.cost < limit; line++ {
		for x := 0; x < 8; x += 2 {
			groupCost := float32(math.Inf(1))
			for code, level := range options {
				if banned[fore][level] {
					continue
				}
				if cost := costs[line][x][fore][level] + costs[line][x+1][fore][level]; cost < groupCost {
					groupCost = cost
					choice.behind[line][x], choice.behind[line][x+1] = level, level
					choice.codes[line][sprite][x], choice.codes[line][sprite][x+1] = uint8(code), uint8(code)
				}
			}
			choice.cost += groupCost
		}
	}
}

func refineTallPlan(truth *bandStudy, search *splitSearch, state searchState) searchState {
	planOf := func(state searchState) *ysplitPlan {
		plan := search.plan(state)
		plan.Segment = truth.segment
		return plan
	}
	score := func(state searchState, fixed *[2]tallColours) (float64, [2]tallColours) {
		fit := fitTall(truth, planOf(state), fixed)
		pictures, colours := fit.pictures, fit.colours
		return splitScore(truth, pictures, planOf(state)), colours
	}
	bestScore, colours := score(state, nil)
	seen := map[searchState]bool{state: true}
	for step := 0; step < tallSteps; step++ {
		var candidates []searchState
		for _, candidate := range append(blockMoves(state), shorterMoves(state)...) {
			if !seen[candidate] && search.allowed(&candidate) {
				seen[candidate] = true
				candidates = append(candidates, candidate)
			}
		}
		values := make([]float64, len(candidates))
		parallel(len(candidates), func(number int) {
			values[number], _ = score(candidates[number], &colours)
		})
		best := -1
		for number, value := range values {
			if value < bestScore-1e-9 {
				best, bestScore = number, value
			}
		}
		if best < 0 {
			break
		}
		value, refitted := score(candidates[best], nil)
		if value >= bestScore-1e-9 {
			break
		}
		state, bestScore, colours = candidates[best], value, refitted
	}
	return state
}

func blockMoves(state searchState) []searchState {
	var result []searchState
	for block := 1; block <= planBlocks/2; block++ {
		for _, shift := range []int{-2, -1, 1, 2} {
			target := block + shift
			if block == planBlocks/2 || target <= 0 || target >= planBlocks/2 {
				continue
			}
			candidate, moved, blocked := state, false, false
			for frame := range candidate {
				cuts := &candidate[frame].cuts
				for _, pair := range [][2]int{{block, target}, {planBlocks - block, planBlocks - target}} {
					if cuts[pair[0]] == 0 {
						continue
					}
					blocked = blocked || state[frame].cuts[pair[1]] != 0
					cuts[pair[1]], cuts[pair[0]], moved = cuts[pair[0]], 0, true
				}
			}
			if moved && !blocked {
				result = append(result, candidate)
			}
		}
	}
	return result
}

func shorterMoves(state searchState) []searchState {
	var result []searchState
	for block := 1; block < planBlocks; block++ {
		groups := [][]int{{block}}
		if twin := planBlocks - block; twin > block {
			groups = append(groups, []int{block, twin})
		}
		for _, group := range groups {
			for _, frames := range [][]int{{0}, {1}, {2}, {0, 1, 2}} {
				for _, remove := range []bool{false, true} {
					candidate, removed := state, [3]int8{}
					for _, frame := range frames {
						for _, row := range group {
							length := candidate[frame].cuts[row]
							shorter := length - 1
							if remove || shorter < 2 {
								shorter = 0
							}
							if length != 0 {
								candidate[frame].cuts[row] = shorter
								removed[frame] += length - shorter
							}
						}
					}
					if candidate == state {
						continue
					}
					result = append(result, candidate)
					for frame := range candidate {
						candidate[frame].start += removed[frame] / 2
					}
					result = append(result, candidate)
				}
			}
		}
	}
	return result
}

func (fitter *tallFitter) penalties() [8][8]float64 {
	var result [8][8]float64
	for target := range result {
		for level := range result[target] {
			gap := fitter.study.ringGap(target, level)
			jump := math.Max(0, gap-1)
			result[target][level] = gap + seamWeight*jump*jump
		}
	}
	return result
}

func newTallFitter(study *bandStudy, layout *tallLayout, truth []float64, maps [][]int, bank int) *tallFitter {
	fitter := &tallFitter{bank: bank, layout: layout, main: make([]tallCosts, layoutCells), study: study, upper: make([]tallCosts, layoutCells)}
	values := make([][]float64, 2*imageSize*imageSize)
	last := imageSize*imageSize - 1
	for frame, rows := range maps {
		for line, row := range rows {
			for x := 0; x < imageSize; x++ {
				pixel := row*imageSize + x
				drifted := []int{frame}
				if row >= imageSize {
					drifted = []int{0, 1, 2}
				}
				for _, each := range drifted {
					value := 8*(truth[line*imageSize+x]+frameDrift(each)) + float64(bank)/2
					values[pixel] = append(values[pixel], value)
					if study.folded() && pixel <= last {
						values[last-pixel] = append(values[last-pixel], value)
					}
				}
			}
		}
	}
	mainShare := 1.0 / 3
	if study.folded() {
		mainShare /= 2
	}
	penalty := fitter.penalties()
	parallel(layoutCells, func(cell int) {
		for index, pixel := range studyCellPixels(cell) {
			line, x := index/8, index%8
			addCosts(&fitter.main[cell][line/2][x], &penalty, values[pixel], mainShare)
			addCosts(&fitter.upper[cell][line/2][x], &penalty, values[last+1+pixel], mainShare/3)
		}
	})
	if study.leftRightFolded() {
		fitter.mergeMirrored()
	}
	return fitter
}

func (fitter *tallFitter) mergeMirrored() {
	for cell := 0; cell < fitter.solvedCells(); cell++ {
		twin := fitter.study.mirrored(cell)
		if fitter.study.copiedCell(cell) || !fitter.study.ownsBits(twin) {
			continue
		}
		for line := range fitter.main[cell] {
			for x := range fitter.main[cell][line] {
				for fore := range fitter.main[cell][line][x] {
					for level := range fitter.main[cell][line][x][fore] {
						fitter.main[cell][line][x][fore][level] += fitter.main[twin][line][7-x][fore][level]
					}
				}
			}
		}
	}
}

func sampleOffset(sample int) float64 {
	return (float64(sample) + 0.5) / seamSamples
}

func addCosts(target *[8][8]float32, penalty *[8][8]float64, values []float64, share float64) {
	if len(values) == 0 {
		return
	}
	mean := 0.0
	for _, value := range values {
		gap := value - values[0]
		mean += gap - 8*math.Floor(gap/8+0.5)
	}
	mean = values[0] + mean/float64(len(values))
	for sample := 0; sample < seamSamples; sample++ {
		var sums [8]float64
		for _, value := range values {
			for level := range sums {
				sums[level] += penalty[mod(int(math.Floor(value+sampleOffset(sample))), 8)][level]
			}
		}
		wanted := &penalty[mod(int(math.Floor(mean+sampleOffset(sample))), 8)]
		for fore := 0; fore < 8; fore++ {
			for level := 0; level < 8; level++ {
				shown := level
				if wanted[fore] <= wanted[level] {
					shown = fore
				}
				target[fore][level] += float32(share * sums[shown] / seamSamples)
			}
		}
	}
}

func (fitter *tallFitter) bestColours(initial tallColours) tallColours {
	type candidate struct {
		colours tallColours
		cost    float64
	}
	fitter.sample = true
	candidates := make([]candidate, 64)
	for option := range candidates {
		colours := initial
		fitter.layout.shared(&colours, option)
		fitter.sweep(&colours, false)
		candidates[option] = candidate{colours, fitter.totalCost(colours)}
	}
	fitter.sample = false
	slices.SortStableFunc(candidates, func(first, second candidate) int { return cmp.Compare(first.cost, second.cost) })
	best, bestCost := initial, math.Inf(1)
	for _, finalist := range candidates[:sharedFinalists] {
		colours := finalist.colours
		fitter.optimise(&colours)
		if cost := fitter.totalCost(colours); cost < bestCost {
			best, bestCost = colours, cost
		}
	}
	return best
}

func (fitter *tallFitter) totalCost(colours tallColours) float64 {
	costs := make([]float64, fitter.solvedCells())
	parallel(len(costs), func(cell int) {
		if fitter.sampled(cell) {
			_, _, cost := fitter.solveCell(cell, &colours)
			costs[cell] = float64(cost)
		}
	})
	total := 0.0
	for _, cost := range costs {
		total += cost
	}
	return total
}

func (fitter *tallFitter) optimise(colours *tallColours) {
	for fitter.sweep(colours, true) {
	}
}

func (fitter *tallFitter) sampled(cell int) bool {
	return !fitter.study.copiedCell(cell) && (!fitter.sample || cell/bandCells%sampleRows == 0)
}

func (fitter *tallFitter) sweep(colours *tallColours, shared bool) bool {
	changed := false
	for _, move := range fitter.layout.moves {
		if !shared && len(move.columns) == bandCells {
			continue
		}
		var cells []int
		for cell := 0; cell < fitter.solvedCells(); cell++ {
			if fitter.sampled(cell) && slices.Contains(move.columns, cell%bandCells) {
				cells = append(cells, cell)
			}
		}
		total := func(candidate tallColours) float64 {
			sum := 0.0
			for _, cell := range cells {
				_, _, cost := fitter.solveCell(cell, &candidate)
				sum += float64(cost)
			}
			return sum
		}
		totals := make([]float64, move.options)
		parallel(len(totals), func(option int) {
			candidate := *colours
			move.apply(&candidate, option)
			totals[option] = total(candidate)
		})
		best, bestCost := *colours, total(*colours)
		for option, cost := range totals {
			if cost < bestCost-0.01 {
				best = *colours
				move.apply(&best, option)
				bestCost, changed = cost, true
			}
		}
		*colours = best
	}
	return changed
}

func (fitter *tallFitter) solvedCells() int {
	if fitter.study.folded() {
		return layoutCells / 2
	}
	return layoutCells
}

func (fitter *tallFitter) solveCell(cell int, colours *tallColours) (int, int, float32) {
	parts := fitter.parts(cell)
	bestFore, bestBack, bestCost := 0, 0, float32(math.Inf(1))
	for fore := 0; fore < 8; fore++ {
		for back := 0; back < 8; back++ {
			if fitter.layout.banned[fore][back] {
				continue
			}
			total := float32(0)
			var choice cellChoice
			for _, part := range parts {
				if total >= bestCost {
					break
				}
				choice = cellChoice{back: back, fore: fore}
				fitter.layout.solve(&choice, part.costs, part.cell, colours, bestCost-total)
				total += choice.cost
			}
			if total < bestCost {
				total += fitter.neighbourhoodCost(cell, &choice)
			}
			if total < bestCost {
				bestFore, bestBack, bestCost = fore, back, total
			}
		}
	}
	return bestFore, bestBack, bestCost
}

func (fitter *tallFitter) neighbourhoodCost(cell int, choice *cellChoice) float32 {
	total := fitter.drawnCellCost(cell, choice, false)
	if twin := fitter.study.mirrored(cell); fitter.study.leftRightFolded() && fitter.study.ownsBits(twin) {
		total += fitter.drawnCellCost(twin, choice, true)
	}
	return float32(total)
}

func (fitter *tallFitter) drawnCellCost(cell int, choice *cellChoice, flipped bool) float64 {
	study, pixels := fitter.study, studyCellPixels(cell)
	var levels [64]int
	var errors [64]float64
	for number, pixel := range pixels {
		line, x := number/8, number%8
		if flipped {
			x = 7 - x
		}
		levels[number] = choice.fore
		if behind := choice.behind[line/2][x]; behind != choice.fore {
			target := study.free(pixel, fitter.bank)
			if study.ringGap(target, behind) < study.ringGap(target, choice.fore) {
				levels[number] = behind
			}
		}
		errors[number] = study.circle(float64(levels[number]) - study.value(pixel, fitter.bank))
	}
	total := 0.0
	for quadrant := 0; quadrant < 4; quadrant++ {
		var tally flatTally
		for number := 0; number < flatSize*flatSize; number++ {
			index := (quadrant/2*flatSize+number/flatSize)*8 + quadrant%2*flatSize + number%flatSize
			tally.add(levels[index], study.free(pixels[index], fitter.bank))
		}
		if tally.flat() {
			total += flatPenalty
		}
	}
	if study.blend > 0 {
		total += study.blend * blendedError(&errors)
	}
	return total
}

type tallPart struct {
	cell   int
	costs  *tallCosts
	offset int
}

func (fitter *tallFitter) parts(cell int) []tallPart {
	area := imageSize * imageSize
	cells := []int{cell}
	if fitter.study.leftRightFolded() {
		cells = append(cells, fitter.study.mirrored(cell))
	}
	var parts []tallPart
	for _, shown := range cells {
		parts = append(parts, tallPart{cell: shown, costs: &fitter.upper[shown], offset: area})
		if !fitter.study.folded() {
			continue
		}
		turned := layoutCells - 1 - shown
		if fitter.study.leftRightFolded() {
			turned = (bandCells-1-shown/bandCells)*bandCells + shown%bandCells
		}
		parts = append(parts, tallPart{cell: turned, costs: &fitter.upper[turned], offset: area})
	}
	return append(parts, tallPart{cell: cell, costs: &fitter.main[cell]})
}

func (fitter *tallFitter) realise(study *bandStudy, underlay *spriteUnderlay, colours *tallColours) []int {
	result := make([]int, imageSize*imageSize)
	for cell := 0; cell < fitter.solvedCells(); cell++ {
		if study.copiedCell(cell) {
			continue
		}
		fore, back, _ := fitter.solveCell(cell, colours)
		study.fore[fitter.bank][cell], study.back[fitter.bank][cell] = fore, back
		fitter.draw(study, underlay, &fitter.main[cell], cell, 0, colours, result)
	}
	if study.leftRightFolded() {
		fitter.drawMirrored(study, underlay, result)
	}
	return result
}

func (fitter *tallFitter) drawMirrored(study *bandStudy, underlay *spriteUnderlay, result []int) {
	bank := fitter.bank
	study.reflect(underlay, bank)
	for y := 0; y < study.solvedRows()*8; y++ {
		for x := imageSize / 2; x < study.keptColumns(y/8)*8; x++ {
			study.chooseBit(underlay, bank, y*imageSize+x)
		}
	}
	if study.folded() {
		study.turnTopHalf(underlay, bank)
	}
	study.compose(underlay, bank, result)
}

func (fitter *tallFitter) draw(study *bandStudy, underlay *spriteUnderlay, costs *tallCosts, cell, offset int, colours *tallColours, result []int) {
	bank := fitter.bank
	choice := cellChoice{back: study.back[bank][cell], fore: study.fore[bank][cell]}
	fitter.layout.solve(&choice, costs, cell, colours, float32(math.Inf(1)))
	for number, stored := range studyCellPixels(cell) {
		line, x, pixel := number/16, number%8, offset+stored
		if underlay.layout == nil {
			underlay.codes[bank][pixel] = choice.codes[line][cell%bandCells/3][x]
		} else {
			for sprite := range underlay.layout.codes[bank] {
				underlay.layout.codes[bank][sprite][pixel] = choice.codes[line][sprite][x]
			}
		}
		set := []int{choice.fore}
		if level := choice.behind[line][x]; level != choice.fore {
			set = append(set, level)
		}
		level := study.nearest(pixel, bank, set)
		study.bits[bank][pixel] = level == choice.fore
		if result != nil {
			result[pixel] = level
		}
	}
}

func (fitter *tallFitter) fillUpperRows(study *bandStudy, underlay *spriteUnderlay, colours *tallColours) {
	for cell := 0; cell < layoutCells; cell++ {
		fitter.draw(study, underlay, &fitter.upper[cell], cell, imageSize*imageSize, colours, nil)
		fitter.shareSeamPixels(study, underlay, cell)
	}
}

func (fitter *tallFitter) shareSeamPixels(study *bandStudy, underlay *spriteUnderlay, cell int) {
	const rowPixels = 16
	bank, penalty := fitter.bank, fitter.penalties()
	pixels := studyCellPixels(cell)
	for start := 0; start < len(pixels); start += rowPixels {
		row := pixels[start : start+rowPixels]
		gain := 0.0
		for _, pixel := range row {
			value := study.value(imageSize*imageSize+pixel, bank)
			base := math.Floor(value)
			fraction := value - base
			cost := func(source int) float64 {
				level := study.fore[bank][cell]
				if !study.bits[bank][source] {
					level = underlay.levelAt(bank, source, study.back[bank][cell])
				}
				return (1-fraction)*penalty[mod(int(base), 8)][level] + fraction*penalty[mod(int(base)+1, 8)][level]
			}
			gain += cost(pixel) - cost(imageSize*imageSize+pixel)
		}
		if gain > seamMargin*rowPixels {
			continue
		}
		for _, pixel := range row {
			upper := imageSize*imageSize + pixel
			study.bits[bank][upper] = study.bits[bank][pixel]
			if underlay.layout == nil {
				underlay.codes[bank][upper] = underlay.codes[bank][pixel]
				continue
			}
			for _, codes := range underlay.layout.codes[bank] {
				codes[upper] = codes[pixel]
			}
		}
	}
}
