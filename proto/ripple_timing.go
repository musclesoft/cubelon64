package main

import "fmt"

const (
	rippleDisplayEnd    = 58368
	rippleDisplayStart  = 14592
	rippleFrameCycles   = 70908
	rippleLineCycles    = 228
	rippleStoreCycles   = 13
	rippleContendedPart = 128
	rippleFitFrames     = 230
	rippleFitSkip       = 20
	rippleFitSlack      = 3
)

var rippleContentionPattern = [8]int{6, 5, 4, 3, 2, 1, 0, 0}

func rippleContention(cycle int) int {
	frameCycle := cycle % rippleFrameCycles
	if frameCycle < rippleDisplayStart || frameCycle >= rippleDisplayEnd {
		return 0
	}
	linePosition := frameCycle % rippleLineCycles
	if linePosition >= rippleContendedPart {
		return 0
	}
	return rippleContentionPattern[linePosition%8]
}

// Whether the ZX frame shows each store of a routine as the routine wrote it: the emulator captures a row of the screen at the
// first instruction that ends after the row's line has started, so a store is seen by the rows whose line starts after the store
// instruction does. The routine starts the given number of cycles after the interrupt
func rippleSeenStores(stores []rippleStore, start int) []bool {
	seen := make([]bool, len(stores))
	cycle := start
	for index, store := range stores {
		cycle += store.gap
		seen[index] = cycle < rippleDisplayStart+rippleLineCycles*store.row
		cycle += rippleStoreCycles + rippleContention(cycle)
	}
	return seen
}

// The start whose stores agree best with what the ZX frames show, as the middle of the plateau around it: the starts of
// a plateau make the same stores visible, give or take a few bytes
func rippleFitStart(stores []rippleStore, parity int, labels *[2][rippleRows][rippleColumns]byte) int {
	scores := make([]int, rippleFrameCycles)
	best := 0
	for start := range scores {
		seen := rippleSeenStores(stores, start)
		for index, store := range stores {
			switch labels[parity][store.row][store.column-rippleFirstColumn] {
			case 'n':
				if seen[index] {
					scores[start]++
				}
			case 'o':
				if !seen[index] {
					scores[start]++
				}
			}
		}
		if scores[start] > scores[best] {
			best = start
		}
	}
	low, high := best, best
	for low > 0 && scores[low-1] >= scores[best]-rippleFitSlack {
		low--
	}
	for high+1 < len(scores) && scores[high+1] >= scores[best]-rippleFitSlack {
		high++
	}
	fmt.Printf("  routine %d starts at %d-%d cycles after the interrupt, %d of %d labelled bytes agree\n", parity+1, low, high, scores[best], rippleLabelled(labels, parity))
	return (low + high) / 2
}

func rippleLabelled(labels *[2][rippleRows][rippleColumns]byte, parity int) int {
	count := 0
	for row := range labels[parity] {
		for _, label := range labels[parity][row] {
			if label == 'n' || label == 'o' {
				count++
			}
		}
	}
	return count
}

// The bytes of a segment's two routines that the ZX frames show as the routine wrote them (true) and as they were before
// (false), from the timing of the routines fitted to the frames in the middle of the segment
func rippleTearOfSegment(data *rippleData, bank []byte, secondRoutine, segment int) (rippleTear, error) {
	var tear rippleTear
	routines, err := parseRippleRoutines(bank, secondRoutine-rippleBankBase)
	if err != nil {
		return tear, err
	}
	first := rippleFirstFrame - 1 + segment*rippleSegmentCalls + rippleFitSkip
	labels := rippleTearLabels(data, first, first+rippleFitFrames)
	for parity, stores := range routines {
		seen := rippleSeenStores(stores, rippleFitStart(stores, parity, &labels))
		for index, store := range stores {
			tear[store.row][store.column-rippleFirstColumn] = seen[index]
		}
	}
	return tear, nil
}

type rippleTear [rippleRows][rippleColumns]bool

func (tear *rippleTear) bytes() []byte {
	out := make([]byte, 0, rippleRows*rippleColumns)
	for row := range tear {
		for _, seen := range tear[row] {
			if seen {
				out = append(out, 1)
			} else {
				out = append(out, 0)
			}
		}
	}
	return out
}

// The labels of runRippleTearMap as a table: 'n' new, 'o' old, 'm' mixed, '.' undecided, per parity, row and column
func rippleTearLabels(data *rippleData, first, last int) (labels [2][rippleRows][rippleColumns]byte) {
	scene := newRippleScene(data)
	var reference rippleReference
	var newCount, oldCount [2][rippleRows][rippleColumns]int
	for scene.call < last-rippleFirstFrame+2 {
		before := *scene
		scene.advance()
		frame := scene.call + rippleFirstFrame - 2
		if frame < first {
			continue
		}
		exitOnRippleError(reference.load(frame))
		parity := (scene.call + 1) % 2
		for row := parity; row < rippleRows; row += 2 {
			for column := 0; column < rippleColumns; column++ {
				matchesNew, matchesOld := true, true
				for bit := 0; bit < 8; bit++ {
					lit := reference.pixels[row][column*8+bit]
					matchesNew = matchesNew && (scene.screen[row][column]>>(7-bit)&1 != 0) == lit
					matchesOld = matchesOld && (before.screen[row][column]>>(7-bit)&1 != 0) == lit
				}
				switch {
				case matchesNew && matchesOld:
				case matchesNew:
					newCount[parity][row][column]++
				case matchesOld:
					oldCount[parity][row][column]++
				}
			}
		}
	}
	for parity := range labels {
		for row := range labels[parity] {
			for column := range labels[parity][row] {
				n, o := newCount[parity][row][column], oldCount[parity][row][column]
				switch {
				case n > 0 && o > 0:
					labels[parity][row][column] = 'm'
				case n > 0:
					labels[parity][row][column] = 'n'
				case o > 0:
					labels[parity][row][column] = 'o'
				default:
					labels[parity][row][column] = '.'
				}
			}
		}
	}
	return labels
}
