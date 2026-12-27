package main

const seamSpriteWeight = 6.0

func orderColours(fitters [2]*tallFitter, study *bandStudy, underlay *spriteUnderlay, colours *[2]tallColours, levels [2][]int, maps [][]int) {
	const area = imageSize * imageSize
	cells := fitters[0].solvedCells()
	parallel(cells, func(cell int) {
		if study.copiedCell(cell) {
			return
		}
		for bank, fitter := range fitters {
			for _, part := range fitter.parts(cell) {
				if part.offset == 0 {
					continue
				}
				study.fore[bank][part.cell], study.back[bank][part.cell] = study.fore[bank][cell], study.back[bank][cell]
				fitter.draw(study, underlay, part.costs, part.cell, part.offset, &colours[bank], nil)
			}
		}
	})
	study.shares = study.screenShares(maps)
	study.orderBanks(underlay, levels, cells, func(cell int) []int {
		if study.copiedCell(cell) {
			return nil
		}
		pixels := studyCellPixels(cell)
		if twin := study.mirrored(cell); study.leftRightFolded() && study.ownsBits(twin) {
			pixels = append(pixels, studyCellPixels(twin)...)
		}
		for _, part := range fitters[0].parts(cell) {
			if part.offset == 0 {
				continue
			}
			for _, pixel := range studyCellPixels(part.cell) {
				if fitters[0].shown[area+pixel] {
					pixels = append(pixels, area+pixel)
				}
			}
		}
		return pixels
	})
}

func (study *bandStudy) screenShares(maps [][]int) []float64 {
	const area, last = imageSize * imageSize, imageSize*imageSize - 1
	times := make([]float64, 2*area)
	for _, rows := range maps {
		for _, row := range rows {
			for x := 0; x < imageSize; x++ {
				times[row*imageSize+x]++
			}
		}
	}
	result := make([]float64, 2*area)
	for pixel := range result {
		shown := times[pixel]
		if pixel < area {
			places := []int{pixel}
			x := pixel % imageSize
			if study.leftRightFolded() && imageSize-1-x >= study.keptColumns(pixel/imageSize/8)*8 {
				places = append(places, pixel-x+imageSize-1-x)
				shown += times[places[1]]
			}
			if study.folded() {
				for _, place := range places {
					shown += times[last-place]
				}
			}
		}
		result[pixel] = shown / float64(len(maps)*study.screenPlaces(cellOf(pixel)))
	}
	return result
}

func (study *bandStudy) screenPlaces(cell int) int {
	row, column := cell/bandCells, cell%bandCells
	places := 1
	if study.folded() {
		row = min(row, bandCells-1-row)
		places = 2
	}
	if study.leftRightFolded() && !study.ownsBits(study.mirrored(row*bandCells+min(column, bandCells-1-column))) {
		places *= 2
	}
	return places
}

func (study *bandStudy) orderPixel(underlay *spriteUnderlay, cell, pixel int, weight float64) [2]int {
	var options [2][2]int
	var costs [2][2]float64
	for bank := range options {
		options[bank] = [2]int{study.fore[bank][cell], underlay.levelAt(bank, pixel, study.back[bank][cell])}
		costs[bank] = study.optionCosts(pixel, bank, options[bank])
	}
	_, chosen := cheapestPair(costs, options, weight, study.bands)
	var result [2]int
	for bank, choice := range chosen {
		study.bits[bank][pixel] = choice == 0
		result[bank] = options[bank][choice]
	}
	return result
}

func orderUpperRows(study *bandStudy, underlay *spriteUnderlay, maps [][]int) {
	weight := orderWeight()
	if weight <= 0 {
		return
	}
	shown := shownPixels(maps)
	for cell := 0; cell < layoutCells; cell++ {
		if study.idealColours(cell) >= denseColours() {
			continue
		}
		for _, pixel := range studyCellPixels(cell) {
			if shown[imageSize*imageSize+pixel] {
				study.orderPixel(underlay, cell, imageSize*imageSize+pixel, weight)
			}
		}
	}
}

func orderSeamSprites(study *bandStudy, underlay *spriteUnderlay, maps [][]int) {
	const area = imageSize * imageSize
	shown := shownPixels(maps)
	for sprite := 0; sprite < 8; sprite++ {
		shape := underlay.spriteShape(0, sprite)
		if shape.unused || shape != underlay.spriteShape(1, sprite) {
			continue
		}
		step := shape.width() / 24
		if shape.multi {
			step *= 2
		}
		for y := 0; y < imageSize; y += 2 {
			for x := shape.x; x < shape.x+shape.width(); x += step {
				var pixels []int
				for dy := 0; dy < 2; dy++ {
					for dx := 0; dx < step; dx++ {
						if pixel := area + (y+dy)*imageSize + x + dx; shown[pixel] {
							pixels = append(pixels, pixel)
						}
					}
				}
				study.orderSpritePixel(underlay, sprite, pixels)
			}
		}
	}
}

func (study *bandStudy) orderSpritePixel(underlay *spriteUnderlay, sprite int, pixels []int) {
	jumps := false
	for _, pixel := range pixels {
		cell := cellOf(pixel)
		jumps = jumps || mod(study.drawnLevel(underlay, cell, 1, pixel)-study.drawnLevel(underlay, cell, 0, pixel), study.bands) > 1
	}
	if !jumps {
		return
	}
	codeCount := 2
	if underlay.spriteShape(0, sprite).multi {
		codeCount = 4
	}
	var best [2]uint8
	var bestBits [2][]bool
	for bank := range bestBits {
		best[bank] = underlay.spriteCodes(bank, sprite)[pixels[0]]
		for _, pixel := range pixels {
			bestBits[bank] = append(bestBits[bank], study.bits[bank][pixel])
		}
	}
	setCodes := func(codes [2]uint8) {
		for bank, code := range codes {
			for _, pixel := range pixels {
				underlay.spriteCodes(bank, sprite)[pixel] = code
			}
		}
	}
	bestCost := study.spriteCost(underlay, pixels)
	for first := 0; first < codeCount; first++ {
		for second := 0; second < codeCount; second++ {
			codes := [2]uint8{uint8(first), uint8(second)}
			setCodes(codes)
			if !study.chooseSpriteBits(underlay, pixels) {
				continue
			}
			if cost := study.spriteCost(underlay, pixels); cost < bestCost-1e-9 {
				best, bestCost = codes, cost
				for bank := range bestBits {
					for number, pixel := range pixels {
						bestBits[bank][number] = study.bits[bank][pixel]
					}
				}
			}
		}
	}
	setCodes(best)
	for bank := range bestBits {
		for number, pixel := range pixels {
			study.bits[bank][pixel] = bestBits[bank][number]
		}
	}
}

func (study *bandStudy) chooseSpriteBits(underlay *spriteUnderlay, pixels []int) bool {
	for _, pixel := range pixels {
		cell := cellOf(pixel)
		var options [2][2]int
		var costs [2][2]float64
		for bank := range options {
			fore, back := study.fore[bank][cell], study.back[bank][cell]
			level := underlay.levelAt(bank, pixel, back)
			if level != back && study.partners(fore, level) {
				return false
			}
			options[bank] = [2]int{fore, level}
			costs[bank] = study.optionCosts(pixel, bank, options[bank])
		}
		_, chosen := cheapestPair(costs, options, seamSpriteWeight, study.bands)
		for bank, choice := range chosen {
			study.bits[bank][pixel] = choice == 0
		}
	}
	return true
}

func (study *bandStudy) spriteCost(underlay *spriteUnderlay, pixels []int) float64 {
	total := 0.0
	quadrants := map[int]bool{}
	for _, pixel := range pixels {
		cell := cellOf(pixel)
		var levels [2]int
		for bank := range levels {
			levels[bank] = study.drawnLevel(underlay, cell, bank, pixel)
			total += study.optionCosts(pixel, bank, [2]int{levels[bank], levels[bank]})[0]
		}
		if mod(levels[1]-levels[0], study.bands) > 1 {
			total += seamSpriteWeight
		}
		quadrants[pixel-pixel%flatSize-pixel/imageSize%flatSize*imageSize] = true
	}
	for origin := range quadrants {
		cell := cellOf(origin)
		for bank := 0; bank < 2; bank++ {
			var tally flatTally
			for number := 0; number < flatSize*flatSize; number++ {
				pixel := origin + number/flatSize*imageSize + number%flatSize
				tally.add(study.drawnLevel(underlay, cell, bank, pixel), study.free(pixel, bank))
			}
			if tally.flat() {
				total += flatPenalty
			}
		}
	}
	return total
}

func shownPixels(maps [][]int) []bool {
	result := make([]bool, 2*imageSize*imageSize)
	for _, rows := range maps {
		for _, row := range rows {
			for x := 0; x < imageSize; x++ {
				result[row*imageSize+x] = true
			}
		}
	}
	return result
}
