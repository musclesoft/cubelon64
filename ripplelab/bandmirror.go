package main

import "math"

const (
	stripColumn  = bandCells / 2
	stripPenalty = 0.3
)

func (study *bandStudy) leftRightFolded() bool {
	return study.segment == 1 || study.segment == 2 || study.segment == 4
}

func (study *bandStudy) stripLines() int {
	if study.folded() {
		return imageSize/2 - 8
	}
	return imageSize
}

func (study *bandStudy) keptColumns(row int) int {
	if study.folded() && row == stripColumn-1 {
		return bandCells
	}
	return stripColumn + 1
}

func (study *bandStudy) mirrorLeftRight(underlay *spriteUnderlay, levels [2][]int) {
	for bank := 0; bank < 2; bank++ {
		today := append([]int(nil), levels[bank]...)
		study.reflect(underlay, bank)
		if study.folded() {
			study.turnTopHalf(underlay, bank)
		}
		study.compose(underlay, bank, levels[bank])
		study.blendStrip(underlay, bank, levels[bank], today)
	}
}

func (study *bandStudy) solvedRows() int {
	if study.folded() {
		return bandCells / 2
	}
	return bandCells
}

func (study *bandStudy) copiedCell(cell int) bool {
	return study.leftRightFolded() && cell%bandCells >= stripColumn
}

func (study *bandStudy) mirrored(cell int) int {
	return cell/bandCells*bandCells + bandCells - 1 - cell%bandCells
}

func (study *bandStudy) ownsBits(cell int) bool {
	return cell%bandCells < study.keptColumns(cell/bandCells)
}

func (study *bandStudy) reflect(underlay *spriteUnderlay, bank int) {
	rows := study.solvedRows()
	for row := 0; row < rows; row++ {
		for column := stripColumn; column < bandCells; column++ {
			cell := row*bandCells + column
			twin := study.mirrored(cell)
			study.fore[bank][cell], study.back[bank][cell] = study.fore[bank][twin], study.back[bank][twin]
		}
	}
	for sprite := 0; sprite < 8; sprite++ {
		shape := underlay.spriteShape(bank, sprite)
		codes, twins := underlay.spriteCodes(bank, sprite), underlay.spriteCodes(bank, underlay.mirrorPartner(sprite))
		for y := 0; y < rows*8; y++ {
			for x := max(shape.x, imageSize/2); x < shape.x+shape.width(); x++ {
				codes[y*imageSize+x] = twins[y*imageSize+imageSize-1-x]
			}
		}
	}
	for y := 0; y < rows*8; y++ {
		for x := study.keptColumns(y/8) * 8; x < imageSize; x++ {
			study.bits[bank][y*imageSize+x] = study.bits[bank][y*imageSize+imageSize-1-x]
		}
	}
}

func (study *bandStudy) mirrorUpperRows(underlay *spriteUnderlay, bank int) {
	const area = imageSize * imageSize
	for sprite := 0; sprite < 8; sprite++ {
		shape := underlay.spriteShape(bank, sprite)
		codes, twins := underlay.spriteCodes(bank, sprite), underlay.spriteCodes(bank, underlay.mirrorPartner(sprite))
		for y := 0; y < imageSize; y++ {
			for x := max(shape.x, imageSize/2); x < shape.x+shape.width(); x++ {
				codes[area+y*imageSize+x] = twins[area+y*imageSize+imageSize-1-x]
			}
		}
	}
	for y := 0; y < imageSize; y++ {
		for x := imageSize / 2; x < imageSize; x++ {
			index := area + y*imageSize + x
			if x < (stripColumn+1)*8 {
				study.chooseBit(underlay, bank, index)
			} else {
				study.bits[bank][index] = study.bits[bank][index-x+imageSize-1-x]
			}
		}
	}
}

func (study *bandStudy) chooseBit(underlay *spriteUnderlay, bank, index int) {
	cell := cellOf(index)
	fore := study.fore[bank][cell]
	set := []int{fore, underlay.levelAt(bank, index, study.back[bank][cell])}
	study.bits[bank][index] = study.nearest(index, bank, set) == fore
}

func (study *bandStudy) turnTopHalf(underlay *spriteUnderlay, bank int) {
	last := imageSize*imageSize - 1
	for index := 0; index <= last/2; index++ {
		study.bits[bank][last-index] = study.bits[bank][index]
	}
	for sprite := 0; sprite < 8; sprite++ {
		shape := underlay.spriteShape(bank, sprite)
		codes, partners := underlay.spriteCodes(bank, sprite), underlay.spriteCodes(bank, underlay.mirrorPartner(sprite))
		for index := 0; index <= last/2; index++ {
			if x := index % imageSize; x >= shape.x && x < shape.x+shape.width() {
				twin := underlay.spriteShape(bank, underlay.mirrorPartner(sprite))
				if mirrored := imageSize - 1 - x; mirrored >= twin.x && mirrored < twin.x+twin.width() {
					partners[last-index] = codes[index]
				}
			}
		}
	}
	for cell := 0; cell < foldCells; cell++ {
		study.fore[bank][layoutCells-1-cell], study.back[bank][layoutCells-1-cell] = study.fore[bank][cell], study.back[bank][cell]
	}
}

func (study *bandStudy) compose(underlay *spriteUnderlay, bank int, levels []int) {
	for index := range levels {
		cell := cellOf(index)
		levels[index] = study.fore[bank][cell]
		if !study.bits[bank][index] {
			levels[index] = underlay.levelAt(bank, index, study.back[bank][cell])
		}
	}
}

func cellOf(pixel int) int {
	return pixel%(imageSize*imageSize)/imageSize/8*24 + pixel%imageSize/8
}

func (study *bandStudy) blendStrip(underlay *spriteUnderlay, bank int, picture, today []int) {
	blend := newStripBlend(study, bank, picture, today)
	for sweep := 0; sweep < 8; sweep++ {
		changes := 0
		for y := 0; y < study.stripLines(); y++ {
			for x := stripColumn * 8; x < stripColumn*8+8; x++ {
				cell := y/8*bandCells + x/8
				fore := study.fore[bank][cell]
				old, other := picture[y*imageSize+x], fore
				if old == fore {
					other = underlay.levelAt(bank, y*imageSize+x, study.back[bank][cell])
				}
				if other == old || math.Abs(study.circle(study.value(y*imageSize+x, bank)-float64(other))) >= 1 {
					continue
				}
				before := blend.cost(x, y)
				blend.set(x, y, other)
				if blend.cost(x, y) >= before-1e-9 {
					blend.set(x, y, old)
				} else {
					changes++
				}
			}
		}
		if changes == 0 {
			break
		}
	}
	for index, level := range picture {
		study.bits[bank][index] = level == study.fore[bank][cellOf(index)]
	}
}

type stripBlend struct {
	bank           int
	difference     [16][]float64
	picture, today []int
	study          *bandStudy
	tones          [8]float64
}

func newStripBlend(study *bandStudy, bank int, picture, today []int) *stripBlend {
	blend := &stripBlend{bank: bank, picture: picture, study: study, today: today}
	for level := range blend.tones {
		blend.tones[level] = tone(float64(level) / 8)
	}
	for step := bank; step < 16; step += 2 {
		blend.difference[step] = make([]float64, imageSize*imageSize)
		for index, level := range picture {
			blend.difference[step][index] = blend.tones[(level+step>>1)&7] - tone(study.phase[index]+float64(step)/16)
		}
	}
	return blend
}

func (blend *stripBlend) set(x, y, level int) {
	index := y*imageSize + x
	blend.picture[index] = level
	if blend.study.folded() {
		blend.picture[imageSize*imageSize-1-index] = level
	}
	for step := blend.bank; step < 16; step += 2 {
		blend.difference[step][index] = blend.tones[(level+step>>1)&7] - tone(blend.study.phase[index]+float64(step)/16)
	}
}

func (blend *stripBlend) cost(x, y int) float64 {
	total := 0.0
	for step := blend.bank; step < 16; step += 2 {
		difference := blend.difference[step]
		for _, radius := range []int{1, 3} {
			area := float64((2*radius + 1) * (2*radius + 1))
			for centreY := max(y-radius, radius); centreY <= min(y+radius, imageSize-1-radius); centreY++ {
				for centreX := x - radius; centreX <= x+radius; centreX++ {
					sum := 0.0
					for dy := -radius; dy <= radius; dy++ {
						for dx := -radius; dx <= radius; dx++ {
							sum += difference[(centreY+dy)*imageSize+centreX+dx]
						}
					}
					total += math.Abs(sum) / area
				}
			}
		}
	}
	return total/8 + stripPenalty*blend.stripes(x, y)
}

func (blend *stripBlend) stripes(x, y int) float64 {
	same := func(levels []int, first, second int) bool { return levels[first] == levels[second] }
	total := 0.0
	for top := max(y-2, 0); top <= y && top+2 < blend.study.stripLines(); top++ {
		first, second, third := top*imageSize+x, (top+1)*imageSize+x, (top+2)*imageSize+x
		if same(blend.picture, first, second) && same(blend.picture, first, third) && !(same(blend.today, first, second) && same(blend.today, first, third)) {
			total++
		}
	}
	for left := x - 1; left <= x; left++ {
		first := y*imageSize + left
		if same(blend.picture, first, first+1) && !same(blend.today, first, first+1) {
			total++
		}
	}
	return total
}
