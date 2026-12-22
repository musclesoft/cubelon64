package main

import (
	"bytes"
	"compress/flate"
	"fmt"
	"math"
	"os"
)

type pixelTransform func(x, y int) (int, int)

type bandDecoder struct {
	classes   []uint8
	stored    []int
	orbit     []int
	study     *bandStudy
	transform []pixelTransform
	via       []int
}

func runBandDecoder() {
	if os.Getenv("RIPPLE_RS_SPRITEROWS") == "" {
		os.Setenv("RIPPLE_RS_SPRITEROWS", "2")
	}
	study := &bandStudy{bands: 8, cellColors: 2, segment: studySetting("RIPPLE_RS_SEGMENT", 1)}
	study.load()
	decoder := &bandDecoder{study: study, classes: newCellField(study.segment).classes}
	decoder.transform = foldGroup(study.segment)
	decoder.checkSymmetry()
	decoder.buildOrbits()

	_, reference := study.buildUnderlay()
	fmt.Printf("current design (dither before storing): %s\n", study.score(reference))

	study.ownGroups = ownColumnGroups(study.segment)
	underlay, constrained := study.buildUnderlay()
	fmt.Printf("own colours constrained to the symmetry: %s\n", study.score(constrained))

	decoder.symmetrise(underlay)
	levels, differing := decoder.regenerate(underlay)
	fmt.Printf("decoder model (folded data, regenerated dither): %s\n", study.score(levels))
	fmt.Printf("  regenerated levels differ from the constrained design in %d of %d pixels\n", differing, 2*len(study.phase))
	decoder.sizes(underlay)
	decoder.cycles()
}

func foldGroup(segment int) []pixelTransform {
	identity := func(x, y int) (int, int) { return x, y }
	mirrorX := func(x, y int) (int, int) { return imageSize - 1 - x, y }
	mirrorY := func(x, y int) (int, int) { return x, imageSize - 1 - y }
	half := func(x, y int) (int, int) { return imageSize - 1 - x, imageSize - 1 - y }
	transpose := func(x, y int) (int, int) { return y, x }
	anti := func(x, y int) (int, int) { return imageSize - 1 - y, imageSize - 1 - x }
	quarter := func(x, y int) (int, int) { return imageSize - 1 - y, x }
	threeQuarters := func(x, y int) (int, int) { return y, imageSize - 1 - x }
	switch segment {
	case 2:
		return []pixelTransform{identity, mirrorX}
	case 3:
		return []pixelTransform{identity, quarter, half, threeQuarters}
	}
	return []pixelTransform{identity, mirrorX, mirrorY, half, transpose, anti, quarter, threeQuarters}
}

func ownColumnGroups(segment int) [][]int {
	if segment == 2 {
		return [][]int{{0, 7}, {1, 6}, {2, 5}, {3, 4}}
	}
	return [][]int{{0, 1, 2, 3, 4, 5, 6, 7}}
}

func (decoder *bandDecoder) checkSymmetry() {
	for number, transform := range decoder.transform {
		same := 0
		for index, class := range decoder.classes {
			x, y := transform(index%imageSize, index/imageSize)
			if decoder.classes[y*imageSize+x] == class {
				same++
			}
		}
		fmt.Printf("  transform %d keeps the class map in %.2f%% of the pixels\n", number, 100*float64(same)/float64(len(decoder.classes)))
	}
}

func (decoder *bandDecoder) buildOrbits() {
	cells := bandCells * bandCells
	decoder.orbit = make([]int, cells)
	decoder.via = make([]int, cells)
	for cell := range decoder.orbit {
		decoder.orbit[cell] = -1
	}
	for cell := 0; cell < cells; cell++ {
		if decoder.orbit[cell] >= 0 {
			continue
		}
		for number, transform := range decoder.transform {
			x, y := transform(cell%bandCells*8, cell/bandCells*8)
			image := (y/8)*bandCells + x/8
			if decoder.orbit[image] < 0 {
				decoder.orbit[image], decoder.via[image] = cell, number
			}
		}
	}
	representatives := 0
	for cell, representative := range decoder.orbit {
		if representative == cell {
			representatives++
			decoder.stored = append(decoder.stored, cell)
		}
	}
	fmt.Printf("  %d of %d cells are stored, the others are transformed copies\n", representatives, cells)
}

func (decoder *bandDecoder) symmetrise(underlay *spriteUnderlay) {
	study := decoder.study
	for bank := 0; bank < 2; bank++ {
		for cell := 0; cell < bandCells*bandCells; cell++ {
			representative := decoder.orbit[cell]
			if representative == cell {
				continue
			}
			study.fore[bank][cell], study.back[bank][cell] = study.fore[bank][representative], study.back[bank][representative]
			transform := decoder.transform[decoder.via[cell]]
			for line := 0; line < 8; line++ {
				for column := 0; column < 8; column++ {
					x, y := representative%bandCells*8+column, representative/bandCells*8+line
					destinationX, destinationY := transform(x, y)
					underlay.codes[bank][destinationY*imageSize+destinationX] = underlay.codes[bank][y*imageSize+x]
				}
			}
		}
	}
}

type ditherEntry struct {
	limit    int
	positive bool
}

func (study *bandStudy) ditherTable() [128][8]ditherEntry {
	var table [128][8]ditherEntry
	for position := 0; position < 128; position++ {
		for offset := 0; offset < 8; offset++ {
			set := []int{0}
			if offset != 0 {
				set = []int{0, offset}
			}
			below, above, chanceAbove := study.plan(float64(position)/16, set)
			limit := 0
			for rank := 0; rank < 64; rank++ {
				if (float64(rank)+0.5)/64 < chanceAbove {
					limit++
				}
			}
			switch {
			case below == above:
				table[position][offset] = ditherEntry{limit: map[bool]int{true: 64, false: 0}[below == 0], positive: true}
			case above == 0:
				table[position][offset] = ditherEntry{limit: limit, positive: true}
			default:
				table[position][offset] = ditherEntry{limit: limit, positive: false}
			}
		}
	}
	return table
}

func (decoder *bandDecoder) regenerate(underlay *spriteUnderlay) ([2][]int, int) {
	study := decoder.study
	table := study.ditherTable()
	var levels [2][]int
	differing := 0
	for bank := 0; bank < 2; bank++ {
		levels[bank] = make([]int, len(study.phase))
		for index := range study.phase {
			x, y := index%imageSize, index/imageSize
			cell := (y/8)*bandCells + x/8
			foreground, background := study.fore[bank][cell], study.back[bank][cell]
			options := [4]int{background, underlay.shared[bank][0], underlay.own[bank][x/24], underlay.shared[bank][1]}
			option := options[underlay.codes[bank][index]]
			position := (int(decoder.classes[index])>>1 + 8*bank - 16*foreground) & 127
			entry := table[position][(option-foreground)&7]
			rank := int(study.threshold[(y%8)*8+x%8] * 64)
			bit := rank < entry.limit
			if !entry.positive {
				bit = !bit
			}
			if bit {
				levels[bank][index] = foreground
			} else {
				levels[bank][index] = option
			}
			study.bits[bank][index] = bit
		}
	}
	reference := decoder.reference(underlay)
	for bank := 0; bank < 2; bank++ {
		for index := range levels[bank] {
			if levels[bank][index] != reference[bank][index] {
				differing++
			}
		}
	}
	return levels, differing
}

func (decoder *bandDecoder) reference(underlay *spriteUnderlay) [2][]int {
	study := decoder.study
	var result [2][]int
	for bank := 0; bank < 2; bank++ {
		result[bank] = make([]int, len(study.phase))
		for index := range study.phase {
			x, y := index%imageSize, index/imageSize
			cell := (y/8)*bandCells + x/8
			foreground, background := study.fore[bank][cell], study.back[bank][cell]
			options := [4]int{background, underlay.shared[bank][0], underlay.own[bank][x/24], underlay.shared[bank][1]}
			option := options[underlay.codes[bank][index]]
			set := []int{foreground}
			if option != foreground {
				set = []int{foreground, option}
			}
			result[bank][index] = study.choose(index, bank, set)
		}
	}
	return result
}

func (decoder *bandDecoder) sizes(underlay *spriteUnderlay) {
	study := decoder.study
	deflated := func(data []byte) int {
		var buffer bytes.Buffer
		writer, err := flate.NewWriter(&buffer, flate.BestCompression)
		if err != nil {
			panic(err)
		}
		writer.Write(data)
		writer.Close()
		return buffer.Len()
	}
	var cells, codes, classes []byte
	for bank := 0; bank < 2; bank++ {
		for _, cell := range decoder.stored {
			cells = append(cells, byte(study.fore[bank][cell]*8+study.back[bank][cell]))
			for quad := 0; quad < 16; quad += 4 {
				var packed byte
				for part := 0; part < 4; part++ {
					x, y := cell%bandCells*8+(quad+part)%4*2, cell/bandCells*8+(quad+part)/4*2
					packed = packed<<2 | underlay.codes[bank][y*imageSize+x]
				}
				codes = append(codes, packed)
			}
		}
	}
	for _, cell := range decoder.stored {
		previous := byte(0)
		for line := 0; line < 8; line++ {
			for column := 0; column < 8; column++ {
				value := decoder.classes[(cell/bandCells*8+line)*imageSize+cell%bandCells*8+column] >> 1
				classes = append(classes, (value-previous)&127)
				previous = value
			}
		}
	}
	total := deflated(cells) + deflated(codes) + deflated(classes) + 24
	fmt.Printf("  stored for both banks, raw -> deflate: cell colours %d -> %d, sprite codes %d -> %d, class map %d -> %d; total about %d bytes (the unfolded dithered design needs 8.5-10 KB)\n", len(cells), deflated(cells), len(codes), deflated(codes), len(classes), deflated(classes), total)
}

func (decoder *bandDecoder) cycles() {
	pixels := float64(imageSize * imageSize)
	unfold := pixels * 2 * 14
	dither := pixels * 2 * 42
	sprites := 2.0 * 40 * 63 * 18
	screens := 2.0 * 8 * 576 * 17
	table := 128.0 * 8 * 160
	fmt.Printf("  estimated 6502 cycles to rebuild a segment: unfold %.2fM, dither %.2fM, sprite blocks %.2fM, 16 screens %.2fM, table %.2fM, total %.2fM (a segment is %.1fM cycles long)\n", unfold/1e6, dither/1e6, sprites/1e6, screens/1e6, table/1e6, math.Round((unfold+dither+sprites+screens+table)/1e4)/100, 320*19656/1e6)
}
