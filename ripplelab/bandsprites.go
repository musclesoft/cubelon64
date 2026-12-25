package main

import (
	"fmt"
)

type spriteUnderlay struct {
	codes  [2][]uint8
	own    [2][8]int
	shared [2][2]int
	layout *underlayLayout
}

func (study *bandStudy) spriteStudy() {
	_, levels := study.buildChosenUnderlay()
	fmt.Printf("with sprite underlay: %s\n", study.score(levels))
	fmt.Printf("ring distance: %s\n", study.ringIndexScore(levels))
	path := fmt.Sprintf("build/bands_sprites_segment%d.png", study.segment)
	if err := study.writeSheet(path, levels, []int{0, 5, 8, 13}); err != nil {
		panic(err)
	}
	study.flatReport(levels)
	study.speckleReport(levels)
	fmt.Printf("wrote %s (columns: ideal, actual, bitmap)\n", path)
}
