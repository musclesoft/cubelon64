package main

import (
	"fmt"
	"math"
)

type spriteUnderlay struct {
	codes  [2][]uint8
	costs  [2][]float32
	layer  [2][]int8
	own    [2][8]int
	shared [2][2]int
	layout *underlayLayout
}

const (
	underlayColumns = 8
	underlaySweeps  = 3
)

func (study *bandStudy) buildUnderlay() (*spriteUnderlay, [2][]int) {
	underlay := &spriteUnderlay{}
	underlay.prepare(study)
	var levels [2][]int
	for bank := 0; bank < 2; bank++ {
		underlay.optimise(study, bank)
		levels[bank] = underlay.realise(study, bank)
		fmt.Printf("bank %d sprite levels: shared %v, own per column %v\n", bank, underlay.shared[bank], underlay.own[bank])
	}
	return underlay, levels
}

func (study *bandStudy) spriteStudy() {
	underlay, levels := study.buildUnderlay()
	fmt.Printf("with sprite underlay: %s\n", study.score(levels))
	fmt.Printf("ring distance: %s\n", study.ringIndexScore(levels))
	study.sprites = underlay.layer
	path := fmt.Sprintf("build/bands_sprites_segment%d.png", study.segment)
	if err := study.writeSheet(path, levels, []int{0, 5, 8, 13}); err != nil {
		panic(err)
	}
	study.flatReport(levels)
	study.speckleReport(levels)
	fmt.Printf("wrote %s (columns: ideal, actual, sprite layer, bitmap)\n", path)
}

func (underlay *spriteUnderlay) prepare(study *bandStudy) {
	bands := study.bands
	for bank := 0; bank < 2; bank++ {
		underlay.costs[bank] = make([]float32, len(study.phase)*bands*bands)
		for index := range study.phase {
			v := study.value(index, bank)
			for first := 0; first < bands; first++ {
				for second := 0; second < bands; second++ {
					set := []int{first}
					if second != first {
						set = []int{first, second}
					}
					underlay.costs[bank][(index*bands+first)*bands+second] = float32(study.snapCost(v, set))
				}
			}
		}
	}
}

func (underlay *spriteUnderlay) optimise(study *bandStudy, bank int) {
	underlay.shared[bank] = [2]int{0, study.bands / 2}
	for column := range underlay.own[bank] {
		underlay.own[bank][column] = study.bands / 4
	}
	for sweep := 0; sweep < underlaySweeps; sweep++ {
		for slot := 0; slot < 2; slot++ {
			underlay.shared[bank][slot] = underlay.bestLevel(study, bank, func(level int) { underlay.shared[bank][slot] = level }, nil)
		}
		groups := study.ownGroups
		if groups == nil {
			for column := 0; column < underlayColumns; column++ {
				groups = append(groups, []int{column})
			}
		}
		for _, group := range groups {
			var cells []int
			for _, column := range group {
				cells = append(cells, columnCells(column)...)
			}
			assign := func(level int) {
				for _, column := range group {
					underlay.own[bank][column] = level
				}
			}
			assign(underlay.bestLevel(study, bank, assign, cells))
		}
	}
}

func columnCells(column int) []int {
	var cells []int
	for row := 0; row < 24; row++ {
		for cellX := column * 3; cellX < column*3+3; cellX++ {
			cells = append(cells, row*24+cellX)
		}
	}
	return cells
}

func (underlay *spriteUnderlay) bestLevel(study *bandStudy, bank int, assign func(int), cells []int) int {
	if cells == nil {
		cells = make([]int, 24*24)
		for cell := range cells {
			cells[cell] = cell
		}
	}
	best, bestCost := 0, math.Inf(1)
	for level := 0; level < study.bands; level++ {
		assign(level)
		total := 0.0
		for _, cell := range cells {
			cost, _, _ := underlay.cellBest(study, bank, cell)
			total += cost
		}
		if total < bestCost {
			best, bestCost = level, total
		}
	}
	return best
}

func (underlay *spriteUnderlay) fixedColours(cell, bank int) [3]int {
	return [3]int{underlay.shared[bank][0], underlay.own[bank][cell%24/3], underlay.shared[bank][1]}
}

func (underlay *spriteUnderlay) groupCost(study *bandStudy, bank int, group []int, foreground, level int) float64 {
	bands := study.bands
	costs := underlay.costs[bank]
	total := float32(0)
	for _, index := range group {
		total += costs[(index*bands+foreground)*bands+level]
	}
	return float64(total)
}

func spriteGroups(cell int) [][]int {
	rows := studySetting("RIPPLE_RS_SPRITEROWS", 1)
	pixels := studyCellPixels(cell)
	var groups [][]int
	for line := 0; line < 8; line += rows {
		for column := 0; column < 8; column += 2 {
			var group []int
			for dy := 0; dy < rows; dy++ {
				group = append(group, pixels[(line+dy)*8+column], pixels[(line+dy)*8+column+1])
			}
			groups = append(groups, group)
		}
	}
	return groups
}

func (underlay *spriteUnderlay) cellBest(study *bandStudy, bank, cell int) (float64, int, int) {
	groups := spriteGroups(cell)
	fixed := underlay.fixedColours(cell, bank)
	bestCost, bestForeground, bestBackground := math.Inf(1), 0, 0
	floor := make([]float64, len(groups))
	for foreground := 0; foreground < study.bands; foreground++ {
		for index, group := range groups {
			floor[index] = math.Inf(1)
			for _, level := range fixed {
				if study.partners(foreground, level) {
					continue
				}
				floor[index] = math.Min(floor[index], underlay.groupCost(study, bank, group, foreground, level))
			}
		}
		for background := 0; background < study.bands; background++ {
			if study.partners(foreground, background) {
				continue
			}
			total := 0.0
			for index, group := range groups {
				total += math.Min(floor[index], underlay.groupCost(study, bank, group, foreground, background))
			}
			if total < bestCost {
				bestCost, bestForeground, bestBackground = total, foreground, background
			}
		}
	}
	return bestCost, bestForeground, bestBackground
}

func (underlay *spriteUnderlay) realise(study *bandStudy, bank int) []int {
	result := make([]int, len(study.phase))
	underlay.layer[bank] = make([]int8, len(study.phase))
	underlay.codes[bank] = make([]uint8, len(study.phase))
	study.bits[bank] = make([]bool, len(study.phase))
	study.back[bank] = make([]int, 24*24)
	study.fore[bank] = make([]int, 24*24)
	for cell := 0; cell < 24*24; cell++ {
		mirrored := study.folded() && cell >= foldCells
		var foreground, background int
		if mirrored {
			foreground, background = study.fore[bank][2*foldCells-1-cell], study.back[bank][2*foldCells-1-cell]
		} else {
			_, foreground, background = underlay.cellBest(study, bank, cell)
		}
		study.back[bank][cell], study.fore[bank][cell] = background, foreground
		fixed := underlay.fixedColours(cell, bank)
		options := [4]int{background, fixed[0], fixed[1], fixed[2]}
		for _, group := range spriteGroups(cell) {
			code, bestCost := 0, math.Inf(1)
			for candidate, level := range options {
				if study.partners(foreground, level) {
					continue
				}
				if cost := underlay.groupCost(study, bank, group, foreground, level); cost < bestCost {
					code, bestCost = candidate, cost
				}
			}
			if mirrored {
				code = int(underlay.codes[bank][len(study.phase)-1-group[0]])
			}
			for _, index := range group {
				set := []int{foreground}
				if options[code] != foreground {
					set = []int{foreground, options[code]}
				}
				level := study.nearest(index, bank, set)
				result[index] = level
				study.bits[bank][index] = level == foreground
				underlay.codes[bank][index] = uint8(code)
				underlay.layer[bank][index] = int8(options[code])
				if code == 0 {
					underlay.layer[bank][index] = -1
				}
			}
		}
	}
	return result
}
