package main

import "fmt"

const (
	lz4LongSkip = 16
	lz4Minimum  = 4
	lz4Window   = 65535
)

type lz4Step struct {
	cost, length, offset int
}

func lz4Compress(data []byte) []byte {
	return lz4CompressSkipping(data, make([]bool, len(data)))
}

func lz4CompressSkipping(data []byte, skip []bool) []byte {
	size := len(data)
	limit := size - 5
	skipped := make([]int, size+1)
	for position := size - 1; position >= 0; position-- {
		if skip[position] {
			skipped[position] = skipped[position+1] + 1
		}
	}
	reach := make([]int, size+1)
	for position, next := size-1, size; position >= 0; position-- {
		if skipped[position] >= lz4LongSkip {
			next = position
		}
		reach[position] = next - position
	}
	heads := map[uint32][]int{}
	key := func(position int) uint32 {
		return uint32(data[position]) | uint32(data[position+1])<<8 | uint32(data[position+2])<<16 | uint32(data[position+3])<<24
	}
	best := make([]lz4Step, size+1)
	for index := range best {
		best[index].cost = 1 << 30
	}
	best[size].cost = 0
	type candidate struct{ length, offset int }
	options := make([][]candidate, size)
	for position := 0; position+lz4Minimum <= limit; position++ {
		for _, earlier := range heads[key(position)] {
			if position-earlier > lz4Window {
				continue
			}
			length := 0
			for position+length < limit && length < reach[position] && !skip[earlier+length%(position-earlier)] && data[earlier+length] == data[position+length] {
				length++
			}
			if length >= lz4Minimum {
				options[position] = append(options[position], candidate{length, position - earlier})
			}
		}
		if len(options[position]) > 24 {
			sortedByLength := options[position]
			for first := 0; first < 24; first++ {
				for second := first + 1; second < len(sortedByLength); second++ {
					if sortedByLength[second].length > sortedByLength[first].length {
						sortedByLength[first], sortedByLength[second] = sortedByLength[second], sortedByLength[first]
					}
				}
			}
			options[position] = sortedByLength[:24]
		}
		heads[key(position)] = append(heads[key(position)], position)
	}
	for position := size - 1; position >= 0; position-- {
		if run := skipped[position]; run >= lz4LongSkip {
			best[position] = lz4Step{best[position+run].cost + 3 + (run-lz4Minimum+240)/255, run, 0}
			continue
		}
		if best[position+1].cost+1 < best[position].cost {
			best[position] = lz4Step{best[position+1].cost + 1, 0, 0}
		}
		for _, option := range options[position] {
			for length := lz4Minimum; length <= option.length; length++ {
				cost := best[position+length].cost + 3
				if length-lz4Minimum >= 15 {
					cost += 1 + (length-lz4Minimum-15)/255
				}
				if cost < best[position].cost {
					best[position] = lz4Step{cost, length, option.offset}
				}
			}
		}
	}
	var output []byte
	literalStart, position := 0, 0
	for position < size {
		step := best[position]
		if step.length == 0 {
			position++
			continue
		}
		output = lz4Sequence(output, data[literalStart:position], step.offset, step.length, false)
		position += step.length
		literalStart = position
	}
	return lz4Sequence(output, data[literalStart:], 0, 0, true)
}

func lz4Sequence(output []byte, literals []byte, offset, length int, last bool) []byte {
	token := byte(min(len(literals), 15)) << 4
	matchLength := length - lz4Minimum
	if !last {
		token |= byte(min(matchLength, 15))
	}
	output = append(output, token)
	output = lz4Extension(output, len(literals))
	output = append(output, literals...)
	if last {
		return output
	}
	output = append(output, byte(offset), byte(offset>>8))
	return lz4Extension(output, matchLength)
}

func lz4Extension(output []byte, value int) []byte {
	if value < 15 {
		return output
	}
	remaining := value - 15
	for remaining >= 255 {
		output = append(output, 255)
		remaining -= 255
	}
	return append(output, byte(remaining))
}

func lz4Decompress(packed []byte, size int) []byte {
	output := make([]byte, 0, size)
	position := 0
	readLength := func(base int) int {
		if base != 15 {
			return base
		}
		for {
			extra := int(packed[position])
			position++
			base += extra
			if extra != 255 {
				return base
			}
		}
	}
	for position < len(packed) {
		token := packed[position]
		position++
		literals := readLength(int(token >> 4))
		output = append(output, packed[position:position+literals]...)
		position += literals
		if position >= len(packed) {
			break
		}
		offset := int(packed[position]) | int(packed[position+1])<<8
		position += 2
		length := readLength(int(token&15)) + lz4Minimum
		for index := 0; index < length; index++ {
			if offset == 0 {
				output = append(output, 0)
				continue
			}
			output = append(output, output[len(output)-offset])
		}
	}
	if len(output) != size {
		panic(fmt.Sprintf("lz4 round trip produced %d bytes, wanted %d", len(output), size))
	}
	return output
}
