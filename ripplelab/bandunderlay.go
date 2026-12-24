package main

type underlayLayout struct {
	codes   [2][8][]uint8
	sprites [8]layoutSprite
}

func (underlay *spriteUnderlay) mirrorPartner(sprite int) int {
	if underlay.layout != nil {
		return (sprite + spriteSources) % 8
	}
	return 7 - sprite
}

func (underlay *spriteUnderlay) spriteShape(sprite int) layoutSprite {
	if underlay.layout != nil {
		return underlay.layout.sprites[sprite]
	}
	return layoutSprite{multi: true, x: sprite * 24}
}

func (underlay *spriteUnderlay) spriteModes() (int, int) {
	multi, expand := 0, 0
	for sprite := 0; sprite < 8; sprite++ {
		shape := underlay.spriteShape(sprite)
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
	shape := underlay.spriteShape(sprite)
	bits := 1
	if shape.multi {
		bits = 2
	}
	packed := uint32(0)
	for pixel := 0; pixel < 24/bits; pixel++ {
		code := uint8(0)
		if line >= 0 && line < imageSize {
			index := line*imageSize + shape.x + pixel*shape.pixelWidth()
			if underlay.layout != nil {
				code = underlay.layout.codes[bank][sprite][index]
			} else {
				code = underlay.codes[bank][index]
			}
		}
		packed = packed<<bits | uint32(code)
	}
	return packed
}

func (underlay *spriteUnderlay) spritePositions() ([8]int, int) {
	var low [8]int
	high := 0
	for sprite := range low {
		x := 88 + underlay.spriteShape(sprite).x
		low[sprite] = x & 255
		if x > 255 {
			high |= 1 << sprite
		}
	}
	return low, high
}
