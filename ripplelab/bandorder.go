package main

import (
	"math"
	"slices"
)

const orderJumpWeight = 4.0

type orderedCell struct {
	colours [2][2]int
	cost    float64
}

func orderWeight() float64 {
	return float64(studySetting("RIPPLE_RS_ORDER", 1600)) / 100
}

func denseColours() int {
	return studySetting("RIPPLE_RS_DENSE", 6)
}

func (study *bandStudy) orderBanks(underlay *spriteUnderlay, levels [2][]int, cells int, pixelsOf func(cell int) []int) {
	weight := orderWeight()
	if weight <= 0 {
		return
	}
	dense := denseColours()
	parallel(cells, func(cell int) {
		pixels := pixelsOf(cell)
		if study.idealColours(cell) >= dense {
			if bits := float64(studySetting("RIPPLE_RS_DENSE_BITS", 101)) / 100; bits > 0 {
				var current [2][2]int
				for bank := range current {
					current[bank] = [2]int{study.fore[bank][cell], study.back[bank][cell]}
				}
				study.orderCell(underlay, pixels, current, bits, math.Inf(1), levels[:])
			}
			return
		}
		ordered := true
		for _, pixel := range pixels {
			ordered = ordered && mod(study.drawnLevel(underlay, cell, 1, pixel)-study.drawnLevel(underlay, cell, 0, pixel), study.bands) <= 1
		}
		if ordered {
			return
		}
		best := orderedCell{cost: math.Inf(1)}
		for bank := range best.colours {
			best.colours[bank] = [2]int{study.fore[bank][cell], study.back[bank][cell]}
		}
		best.cost = study.orderCell(underlay, pixels, best.colours, weight, best.cost, nil)
		for first := 0; first < 64; first++ {
			for second := 0; second < 64; second++ {
				colours := [2][2]int{{first / 8, first % 8}, {second / 8, second % 8}}
				if study.partners(colours[0][0], colours[0][1]) || study.partners(colours[1][0], colours[1][1]) {
					continue
				}
				if cost := study.orderCell(underlay, pixels, colours, weight, best.cost, nil); cost < best.cost-1e-9 {
					best = orderedCell{colours: colours, cost: cost}
				}
			}
		}
		for bank, colours := range best.colours {
			study.fore[bank][cell], study.back[bank][cell] = colours[0], colours[1]
		}
		study.orderCell(underlay, pixels, best.colours, weight, math.Inf(1), levels[:])
	})
}

func (study *bandStudy) idealColours(cell int) int {
	found := map[int]bool{}
	for _, pixel := range studyCellPixels(cell) {
		found[mod(int(math.Floor(float64(study.bands)*study.phase[pixel])), study.bands)] = true
	}
	return len(found)
}

func (study *bandStudy) orderCell(underlay *spriteUnderlay, pixels []int, colours [2][2]int, weight, limit float64, levels [][]int) float64 {
	total := 0.0
	var tallies [2][8]flatTally
	var errors [2][2][64]float64
	for _, pixel := range pixels {
		var options [2][2]int
		var costs [2][2]float64
		for bank := range options {
			options[bank] = [2]int{colours[bank][0], underlay.levelAt(bank, pixel, colours[bank][1])}
			costs[bank] = study.optionCosts(pixel, bank, options[bank])
		}
		cheapest, chosen := cheapestPair(costs, options, weight, study.bands)
		if study.shares != nil {
			cheapest *= study.shares[pixel]
		}
		total += cheapest
		if total >= limit {
			return total
		}
		if pixel < imageSize*imageSize {
			quadrant := pixel/imageSize%8/flatSize*2 + pixel%8/flatSize
			twin := 0
			if cellOf(pixel) != cellOf(pixels[0]) {
				twin = 1
			}
			for bank, choice := range chosen {
				tallies[bank][4*twin+quadrant].add(options[bank][choice], study.free(pixel, bank))
				errors[bank][twin][pixel/imageSize%8*8+pixel%8] = study.circle(float64(options[bank][choice]) - study.value(pixel, bank))
			}
		}
		if levels == nil {
			continue
		}
		for bank, choice := range chosen {
			study.bits[bank][pixel] = choice == 0
			if pixel < len(levels[bank]) {
				levels[bank][pixel] = options[bank][choice]
			}
		}
	}
	for bank := range tallies {
		for _, tally := range tallies[bank] {
			if tally.flat() {
				total += flatPenalty
			}
		}
	}
	if study.blend > 0 {
		for bank := range errors {
			for twin := range errors[bank] {
				total += study.blend * blendedError(&errors[bank][twin])
			}
		}
	}
	return total
}

func blendWeight() float64 {
	return float64(studySetting("RIPPLE_RS_BLEND", 25)) / 100
}

func blendedError(errors *[64]float64) float64 {
	total := 0.0
	for number := range errors {
		x, y := number%8, number/8
		sum, count := 0.0, 0
		for row := max(0, y-1); row <= min(7, y+1); row++ {
			for column := max(0, x-1); column <= min(7, x+1); column++ {
				sum += errors[row*8+column]
				count++
			}
		}
		total += math.Abs(sum) / float64(count)
	}
	return total
}

type flatTally struct {
	count, first int
	varied       bool
	wanted       [8]int
}

func (tally *flatTally) add(level, wanted int) {
	if tally.count == 0 {
		tally.first = level
	}
	tally.count++
	tally.varied = tally.varied || level != tally.first
	tally.wanted[wanted]++
}

func (tally *flatTally) flat() bool {
	return tally.count == flatSize*flatSize && !tally.varied && float64(slices.Max(tally.wanted[:])) <= flatMajority*flatSize*flatSize
}

func (study *bandStudy) optionCosts(pixel, bank int, options [2]int) [2]float64 {
	var result [2]float64
	target := study.free(pixel, bank)
	for choice, level := range options {
		gap := study.ringGap(target, level)
		jump := math.Max(0, gap-1)
		result[choice] = gap + orderJumpWeight*jump*jump
	}
	return result
}

func cheapestPair(costs [2][2]float64, options [2][2]int, weight float64, bands int) (float64, [2]int) {
	cheapest, chosen := math.Inf(1), [2]int{}
	for first := range options[0] {
		for second := range options[1] {
			cost := costs[0][first] + costs[1][second]
			if mod(options[1][second]-options[0][first], bands) > 1 {
				cost += weight
			}
			if cost < cheapest {
				cheapest, chosen = cost, [2]int{first, second}
			}
		}
	}
	return cheapest, chosen
}

func (study *bandStudy) drawnLevel(underlay *spriteUnderlay, cell, bank, pixel int) int {
	if study.bits[bank][pixel] {
		return study.fore[bank][cell]
	}
	return underlay.levelAt(bank, pixel, study.back[bank][cell])
}
