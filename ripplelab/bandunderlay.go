package main

type underlayLayout struct {
	codes   [2][8][]uint8
	other   *[8]layoutSprite
	sprites [8]layoutSprite
}

func (underlay *spriteUnderlay) mirrorPartner(sprite int) int {
	if underlay.layout != nil {
		return (sprite + spriteSources) % 8
	}
	return 7 - sprite
}

func (underlay *spriteUnderlay) spriteShape(bank, sprite int) layoutSprite {
	if underlay.layout != nil {
		if bank == 1 && underlay.layout.other != nil {
			return underlay.layout.other[sprite]
		}
		return underlay.layout.sprites[sprite]
	}
	return layoutSprite{multi: true, x: sprite * 24}
}

func (underlay *spriteUnderlay) spriteModes(bank int) (int, int) {
	multi, expand := 0, 0
	for sprite := 0; sprite < 8; sprite++ {
		shape := underlay.spriteShape(bank, sprite)
		if shape.multi {
			multi |= 1 << sprite
		}
		if shape.expand {
			expand |= 1 << sprite
		}
	}
	return multi, expand
}

func (underlay *spriteUnderlay) spriteRow(bank, sprite, line int) uint32 {
	shape := underlay.spriteShape(bank, sprite)
	bits := 1
	if shape.multi {
		bits = 2
	}
	packed := uint32(0)
	for pixel := 0; pixel < 24/bits; pixel++ {
		code := uint8(0)
		if codes := underlay.spriteCodes(bank, sprite); line >= 0 && (line+1)*imageSize <= len(codes) {
			code = codes[line*imageSize+shape.x+pixel*shape.pixelWidth()]
		}
		packed = packed<<bits | uint32(code)
	}
	return packed
}

func (underlay *spriteUnderlay) spriteCodes(bank, sprite int) []uint8 {
	if underlay.layout != nil {
		return underlay.layout.codes[bank][sprite]
	}
	return underlay.codes[bank]
}

func (underlay *spriteUnderlay) levelAt(bank, index, back int) int {
	x := index % imageSize
	for sprite := 0; sprite < 8; sprite++ {
		shape := underlay.spriteShape(bank, sprite)
		if x < shape.x || x >= shape.x+shape.width() {
			continue
		}
		code := underlay.spriteCodes(bank, sprite)[index]
		if code == 0 {
			continue
		}
		if shape.multi {
			return [3]int{underlay.shared[bank][0], underlay.own[bank][sprite], underlay.shared[bank][1]}[code-1]
		}
		return underlay.own[bank][sprite]
	}
	return back
}

func (underlay *spriteUnderlay) spriteUnit(bank, sprite int) int {
	return underlay.spriteShape(bank, sprite).width() / 12
}

func (underlay *spriteUnderlay) unitCode(bank, sprite, unit, row int) uint8 {
	return uint8(underlay.spriteRow(bank, sprite, row/2*2) >> (22 - 2*unit) & 3)
}

func (underlay *spriteUnderlay) spritePositions(bank int) ([8]int, int) {
	var low [8]int
	high := 0
	for sprite := range low {
		x := 88 + underlay.spriteShape(bank, sprite).x
		low[sprite] = x & 255
		if x > 255 {
			high |= 1 << sprite
		}
	}
	return low, high
}
