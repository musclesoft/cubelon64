package main

import (
	"runtime"
	"sync"
	"sync/atomic"
)

const (
	layoutCells = 24 * 24
)

type layoutSprite struct {
	colour        int
	expand, multi bool
	unused        bool
	x             int
}

type spriteSet struct {
	shared  [2]int
	sprites [8]layoutSprite
}

type cellChoice struct {
	back, fore int
	behind     [4][8]int
	codes      [4][8][8]uint8
	cost       float32
}

type layoutFitter struct {
	banned [8][8]bool
	mirror *[8]int
	study  *bandStudy
}

func parallel(count int, work func(int)) {
	if count < 2 || atomic.LoadInt32(&parallelBusy) > 0 {
		for index := 0; index < count; index++ {
			work(index)
		}
		return
	}
	if count >= runtime.NumCPU() {
		atomic.AddInt32(&parallelBusy, 1)
		defer atomic.AddInt32(&parallelBusy, -1)
	}
	var group sync.WaitGroup
	next := int64(-1)
	for worker := 0; worker < min(count, runtime.NumCPU()); worker++ {
		group.Add(1)
		go func() {
			defer group.Done()
			for index := int(atomic.AddInt64(&next, 1)); index < count; index = int(atomic.AddInt64(&next, 1)) {
				work(index)
			}
		}()
	}
	group.Wait()
}

var parallelBusy int32

func (sprite layoutSprite) pixelWidth() int {
	width := 1
	if sprite.multi {
		width *= 2
	}
	if sprite.expand {
		width *= 2
	}
	return width
}

func (sprite layoutSprite) width() int {
	if sprite.expand {
		return 48
	}
	return 24
}

func (sprite layoutSprite) covers(column int) bool {
	return sprite.x < column*8+8 && sprite.x+sprite.width() > column*8
}

func (fitter *layoutFitter) blocked(set *spriteSet, index int) uint8 {
	result := uint8(0)
	if fitter.mirror == nil {
		return result
	}
	one := set.sprites[index]
	for other, two := range set.sprites {
		if other != index && one.x < two.x+two.width() && two.x < one.x+one.width() && (index < other) != (fitter.mirror[index] < fitter.mirror[other]) {
			result |= 1 << other
		}
	}
	return result
}

func (fitter *layoutFitter) layer(choice *cellChoice, pair int, costs *[8][8][8]float32, set *spriteSet, index, left int, taken *[8]uint8) {
	behind, fore, sprite, blocked := &choice.behind[pair], choice.fore, &set.sprites[index], fitter.blocked(set, index)
	colours := [3]int{sprite.colour, set.shared[0], set.shared[1]}
	spriteCodes := [3]uint8{1, 0, 0}
	if sprite.multi {
		spriteCodes = [3]uint8{2, 1, 3}
	}
	usable := 1
	if sprite.multi {
		usable = len(colours)
	}
	width := sprite.pixelWidth()
	for x := 0; x < 8; x += width {
		if left+x < sprite.x || left+x >= sprite.x+sprite.width() {
			continue
		}
		bestLevel, bestCost, bestCode := -1, float32(0), uint8(0)
		for offset := 0; offset < width; offset++ {
			bestCost += costs[x+offset][fore][behind[x+offset]]
		}
		free := true
		for offset := 0; offset < width; offset++ {
			free = free && taken[x+offset]&blocked == 0
		}
		for number, level := range colours[:usable] {
			if !free || fitter.banned[fore][level] {
				continue
			}
			cost := float32(0)
			for offset := 0; offset < width; offset++ {
				cost += costs[x+offset][fore][level]
			}
			if cost < bestCost {
				bestLevel, bestCost, bestCode = level, cost, spriteCodes[number]
			}
		}
		if bestLevel >= 0 {
			for offset := 0; offset < width; offset++ {
				behind[x+offset] = bestLevel
				taken[x+offset] |= 1 << index
				choice.codes[pair][index][x+offset] = bestCode
			}
		}
	}
}
