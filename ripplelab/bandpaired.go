package main

const (
	pairCount     = 4
	pairWidth     = 48
	pairCellWidth = pairWidth / 8
)

var (
	pairedHires = [pairCount]int{0, 1, 5, 4}
	pairedMulti = [pairCount]int{2, 3, 7, 6}
)

func (study *bandStudy) paired() bool {
	return study.segment == 4 && studySetting("RIPPLE_RS_PAIRED", 1) == 1
}
