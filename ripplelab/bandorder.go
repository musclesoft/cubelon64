package main

import "math"

const orderJumpWeight = 4.0

type orderedCell struct {
	colours [2][2]int
	cost    float64
}

func (study *bandStudy) orderBanks(underlay *spriteUnderlay, levels [2][]int) {
	weight := float64(studySetting("RIPPLE_RS_ORDER", 1600)) / 100
	if weight <= 0 {
		return
	}
	dense := studySetting("RIPPLE_RS_DENSE", 6)
	parallel(layoutCells, func(cell int) {
		if study.idealColours(cell) >= dense {
			return
		}
		ordered := true
		for _, pixel := range studyCellPixels(cell) {
			ordered = ordered && mod(levels[1][pixel]-levels[0][pixel], study.bands) <= 1
		}
		if ordered {
			return
		}
		best := orderedCell{cost: math.Inf(1)}
		for bank := range best.colours {
			best.colours[bank] = [2]int{study.fore[bank][cell], study.back[bank][cell]}
		}
		best.cost = study.orderCell(underlay, cell, best.colours, weight, best.cost, nil)
		for first := 0; first < 64; first++ {
			for second := 0; second < 64; second++ {
				colours := [2][2]int{{first / 8, first % 8}, {second / 8, second % 8}}
				if study.partners(colours[0][0], colours[0][1]) || study.partners(colours[1][0], colours[1][1]) {
					continue
				}
				if cost := study.orderCell(underlay, cell, colours, weight, best.cost, nil); cost < best.cost-1e-9 {
					best = orderedCell{colours: colours, cost: cost}
				}
			}
		}
		for bank, colours := range best.colours {
			study.fore[bank][cell], study.back[bank][cell] = colours[0], colours[1]
		}
		study.orderCell(underlay, cell, best.colours, weight, math.Inf(1), levels[:])
	})
}

func (study *bandStudy) idealColours(cell int) int {
	found := map[int]bool{}
	for _, pixel := range studyCellPixels(cell) {
		found[mod(int(math.Floor(float64(study.bands)*study.phase[pixel])), study.bands)] = true
	}
	return len(found)
}

func (study *bandStudy) orderCell(underlay *spriteUnderlay, cell int, colours [2][2]int, weight, limit float64, levels [][]int) float64 {
	total := 0.0
	for _, pixel := range studyCellPixels(cell) {
		var options [2][2]int
		var costs [2][2]float64
		for bank := range options {
			options[bank] = [2]int{colours[bank][0], underlay.levelAt(bank, pixel, colours[bank][1])}
			target := study.free(pixel, bank)
			for choice, level := range options[bank] {
				gap := study.ringGap(target, level)
				jump := math.Max(0, gap-1)
				costs[bank][choice] = gap + orderJumpWeight*jump*jump
			}
		}
		cheapest, chosen := math.Inf(1), [2]int{}
		for first := range options[0] {
			for second := range options[1] {
				cost := costs[0][first] + costs[1][second]
				if mod(options[1][second]-options[0][first], study.bands) > 1 {
					cost += weight
				}
				if cost < cheapest {
					cheapest, chosen = cost, [2]int{first, second}
				}
			}
		}
		total += cheapest
		if total >= limit {
			return total
		}
		if levels == nil {
			continue
		}
		for bank, choice := range chosen {
			study.bits[bank][pixel] = choice == 0
			levels[bank][pixel] = options[bank][choice]
		}
	}
	return total
}
