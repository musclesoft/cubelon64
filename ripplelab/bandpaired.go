package main

import (
	"fmt"
	"math"
)

const (
	pairCount     = 4
	pairWidth     = 48
	pairCellWidth = pairWidth / 8
)

var (
	pairedHires = [pairCount]int{0, 1, 5, 4}
	pairedMulti = [pairCount]int{2, 3, 7, 6}
)

type pairedColours struct {
	hires, multi [pairCount]int
	shared       [2]int
}

type pairedCell struct {
	back, fore int
	behind     [4][4]int
	hires      [4][4]bool
	multi      [4][2]uint8
	cost       float32
}

type pairedFitter struct {
	banned [8][8]bool
	bank   int
	halves [layoutCells][4][4][8][8]float32
	study  *bandStudy
}

func (study *bandStudy) buildPairedUnderlay() (*spriteUnderlay, [2][]int) {
	underlay := &spriteUnderlay{layout: &underlayLayout{}}
	for pair := 0; pair < pairCount; pair++ {
		underlay.layout.sprites[pairedHires[pair]] = layoutSprite{expand: true, x: pair * pairWidth}
		underlay.layout.sprites[pairedMulti[pair]] = layoutSprite{expand: true, multi: true, x: pair * pairWidth}
	}
	var levels [2][]int
	for bank := 0; bank < 2; bank++ {
		fitter := newPairedFitter(study, bank)
		colours := fitter.optimise()
		underlay.shared[bank] = colours.shared
		for pair := 0; pair < pairCount; pair++ {
			underlay.own[bank][pairedHires[pair]], underlay.own[bank][pairedMulti[pair]] = colours.hires[pair], colours.multi[pair]
		}
		levels[bank] = fitter.realise(colours, underlay.layout)
		fmt.Printf("bank %d paired sprites: shared %v, hires %v, multi %v\n", bank, colours.shared, colours.hires, colours.multi)
	}
	return underlay, levels
}

func (study *bandStudy) paired() bool {
	return study.segment == 4 && studySetting("RIPPLE_RS_PAIRED", 1) == 1
}

func newPairedFitter(study *bandStudy, bank int) *pairedFitter {
	fitter := &pairedFitter{bank: bank, study: study}
	for first := range fitter.banned {
		for second := range fitter.banned[first] {
			fitter.banned[first][second] = study.partners(first, second)
		}
	}
	for cell := range fitter.halves {
		for index, pixel := range studyCellPixels(cell) {
			line, x := index/8, index%8
			value := study.value(pixel, bank)
			for fore := 0; fore < 8; fore++ {
				for level := 0; level < 8; level++ {
					set := []int{fore}
					if level != fore {
						set = []int{fore, level}
					}
					fitter.halves[cell][line/2][x/2][fore][level] += float32(study.snapCost(value, set))
				}
			}
		}
	}
	return fitter
}

func (fitter *pairedFitter) optimise() pairedColours {
	colours := pairedColours{hires: [pairCount]int{2, 2, 2, 2}, multi: [pairCount]int{3, 3, 3, 3}, shared: [2]int{7, 6}}
	for {
		changed := false
		for pair := 0; pair < pairCount; pair++ {
			best, bestCost := colours, fitter.pairCost(pair, colours)
			for choice := 0; choice < 64; choice++ {
				candidate := colours
				candidate.hires[pair], candidate.multi[pair] = choice/8, choice%8
				if cost := fitter.pairCost(pair, candidate); cost < bestCost-0.01 {
					best, bestCost, changed = candidate, cost, true
				}
			}
			colours = best
		}
		totals := make([]float64, 64)
		parallel(len(totals), func(choice int) {
			candidate := colours
			candidate.shared = [2]int{choice / 8, choice % 8}
			totals[choice] = fitter.totalCost(candidate)
		})
		best, bestCost := colours.shared, fitter.totalCost(colours)
		for choice, cost := range totals {
			if cost < bestCost-0.01 {
				best, bestCost, changed = [2]int{choice / 8, choice % 8}, cost, true
			}
		}
		colours.shared = best
		if !changed {
			return colours
		}
	}
}

func (fitter *pairedFitter) totalCost(colours pairedColours) float64 {
	total := 0.0
	for pair := 0; pair < pairCount; pair++ {
		total += fitter.pairCost(pair, colours)
	}
	return total
}

func (fitter *pairedFitter) pairCost(pair int, colours pairedColours) float64 {
	total := 0.0
	for row := 0; row < bandCells; row++ {
		for column := pair * pairCellWidth; column < (pair+1)*pairCellWidth; column++ {
			total += float64(fitter.solveCell(row*bandCells+column, colours).cost)
		}
	}
	return total
}

func (fitter *pairedFitter) solveCell(cell int, colours pairedColours) pairedCell {
	pair := cell % bandCells / pairCellWidth
	best := pairedCell{cost: float32(math.Inf(1))}
	for fore := 0; fore < 8; fore++ {
		for back := 0; back < 8; back++ {
			if fitter.banned[fore][back] {
				continue
			}
			candidate := pairedCell{back: back, fore: fore}
			for line := 0; line < 4 && candidate.cost < best.cost; line++ {
				for block := 0; block < 2; block++ {
					fitter.solveBlock(&candidate, cell, line, block, colours.hires[pair], [4]int{back, colours.shared[0], colours.multi[pair], colours.shared[1]})
				}
			}
			if candidate.cost < best.cost {
				best = candidate
			}
		}
	}
	return best
}

func (fitter *pairedFitter) solveBlock(candidate *pairedCell, cell, line, block, hires int, options [4]int) {
	blockCost := float32(math.Inf(1))
	for code, level := range options {
		if fitter.banned[candidate.fore][level] {
			continue
		}
		cost, shown, covered := float32(0), [2]int{level, level}, [2]bool{}
		for half := range shown {
			costs := &fitter.halves[cell][line][2*block+half][candidate.fore]
			if !fitter.banned[candidate.fore][hires] && costs[hires] < costs[level] {
				shown[half], covered[half] = hires, true
			}
			cost += costs[shown[half]]
		}
		if cost < blockCost {
			blockCost = cost
			candidate.multi[line][block] = uint8(code)
			for half := range shown {
				candidate.behind[line][2*block+half] = shown[half]
				candidate.hires[line][2*block+half] = covered[half]
			}
		}
	}
	candidate.cost += blockCost
}

func (fitter *pairedFitter) realise(colours pairedColours, sprites *underlayLayout) []int {
	study := fitter.study
	bank := fitter.bank
	for sprite := range sprites.codes[bank] {
		sprites.codes[bank][sprite] = make([]uint8, imageSize*imageSize)
	}
	study.bits[bank] = make([]bool, imageSize*imageSize)
	study.back[bank] = make([]int, layoutCells)
	study.fore[bank] = make([]int, layoutCells)
	result := make([]int, imageSize*imageSize)
	for cell := 0; cell < layoutCells; cell++ {
		choice := fitter.solveCell(cell, colours)
		study.back[bank][cell], study.fore[bank][cell] = choice.back, choice.fore
		pair := cell % bandCells / pairCellWidth
		for number, pixel := range studyCellPixels(cell) {
			line, x := number/16, number%8
			if choice.hires[line][x/2] {
				sprites.codes[bank][pairedHires[pair]][pixel] = 1
			}
			sprites.codes[bank][pairedMulti[pair]][pixel] = choice.multi[line][x/4]
			set := []int{choice.fore}
			if level := choice.behind[line][x/2]; level != choice.fore {
				set = append(set, level)
			}
			result[pixel] = study.nearest(pixel, bank, set)
			study.bits[bank][pixel] = result[pixel] == choice.fore
		}
	}
	return result
}
