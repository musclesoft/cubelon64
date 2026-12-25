package main

var (
	symmetricColours = [2][spriteSources]int{{5, 0, 0, 6}, {4, 2, 4, 5}}
	symmetricShared  = [2][2]int{{7, 3}, {0, 1}}
	symmetricSources = [spriteSources]layoutSprite{
		{x: 72},
		{multi: true, x: 72},
		{expand: true, multi: true, x: 24},
		{multi: true, x: 0},
	}
)

func (study *bandStudy) buildChosenUnderlay() (*spriteUnderlay, [2][]int) {
	underlay, levels := study.buildSegmentUnderlay()
	study.orderBanks(underlay, levels)
	if study.leftRightFolded() {
		study.mirrorLeftRight(underlay, levels)
	}
	return underlay, levels
}

func (study *bandStudy) buildSegmentUnderlay() (*spriteUnderlay, [2][]int) {
	if study.paired() {
		return study.buildPairedUnderlay()
	}
	if study.symmetric() {
		return study.buildSymmetricUnderlay(true)
	}
	return study.buildUnderlay()
}

func (study *bandStudy) symmetric() bool {
	return study.segment == 3 && studySetting("RIPPLE_RS_SYMMETRIC", 1) == 1
}

func (study *bandStudy) buildSymmetricUnderlay(mirrored bool) (*spriteUnderlay, [2][]int) {
	underlay := &spriteUnderlay{layout: &underlayLayout{}, shared: symmetricShared}
	var mirror [8]int
	for sprite := range mirror {
		mirror[sprite] = (sprite + spriteSources) % len(mirror)
	}
	for source, shape := range symmetricSources {
		underlay.layout.sprites[source] = shape
		shape.x = imageSize - shape.x - shape.width()
		underlay.layout.sprites[mirror[source]] = shape
	}
	var levels [2][]int
	for bank := 0; bank < 2; bank++ {
		for sprite := range underlay.own[bank] {
			underlay.own[bank][sprite] = symmetricColours[bank][sprite%spriteSources]
		}
		fitter := newLayoutFitter(study, underlay, bank)
		if mirrored {
			fitter.mirror = &mirror
		}
		for sprite, shape := range underlay.layout.sprites {
			shape.colour = underlay.own[bank][sprite]
			fitter.set.sprites[sprite] = shape
		}
		fitter.refresh()
		levels[bank] = fitter.realise(underlay.layout)
	}
	return underlay, levels
}

func (fitter *layoutFitter) realise(layout *underlayLayout) []int {
	study, bank := fitter.study, fitter.bank
	codes := &layout.codes[bank]
	for sprite := range codes {
		codes[sprite] = make([]uint8, imageSize*imageSize)
	}
	study.bits[bank] = make([]bool, imageSize*imageSize)
	study.back[bank] = make([]int, layoutCells)
	study.fore[bank] = make([]int, layoutCells)
	result := make([]int, imageSize*imageSize)
	cells := layoutCells
	if fitter.mirror != nil {
		cells = foldCells
	}
	for cell := 0; cell < cells; cell++ {
		choice := fitter.choices[cell]
		study.back[bank][cell], study.fore[bank][cell] = choice.back, choice.fore
		if fitter.mirror != nil {
			study.back[bank][layoutCells-1-cell], study.fore[bank][layoutCells-1-cell] = choice.back, choice.fore
		}
		for number, pixel := range studyCellPixels(cell) {
			pair, x := number/16, number%8
			set := []int{choice.fore}
			if level := choice.behind[pair][x]; level != choice.fore {
				set = append(set, level)
			}
			result[pixel] = study.nearest(pixel, bank, set)
			study.bits[bank][pixel] = result[pixel] == choice.fore
			for sprite := range codes {
				codes[sprite][pixel] = choice.codes[pair][sprite][x]
			}
			if fitter.mirror == nil {
				continue
			}
			mirrored := imageSize*imageSize - 1 - pixel
			result[mirrored] = result[pixel]
			study.bits[bank][mirrored] = study.bits[bank][pixel]
			for sprite := range codes {
				codes[fitter.mirror[sprite]][mirrored] = choice.codes[pair][sprite][x]
			}
		}
	}
	return result
}
