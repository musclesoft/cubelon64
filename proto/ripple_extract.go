package main

import (
	"fmt"
	"os"
)

const (
	rippleInitialMemory     = "memory_frame3990.bin"
	rippleTableBank         = "memory_frame4003_bank6.bin"
	rippleBankBase          = 0xC000
	rippleScriptStart       = 0x91C5
	rippleScriptEnd         = 0x924F
	rippleInitialPage       = 0x9400
	rippleStoreOpcode       = 0x32
	rippleProloguePrefix    = 0xED
	rippleSavedSPOpcode     = 0x73
	rippleLoadSPOpcode      = 0x31
	rippleCopySPToHL        = 0xF9
	ripplePopHL             = 0xE1
	rippleLoadAFromL        = 0x7D
	rippleAddImmediate      = 0xC6
	rippleLoadLFromA        = 0x6F
	rippleLoadAFromHL       = 0x7E
	rippleIncrementL        = 0x2C
	rippleScreenBase        = 0x4000
	rippleSaveSPCycles      = 20
	rippleLoadSPCycles      = 6
	rippleLoadFromHLCycles  = 7
	ripplePopCycles         = 10
	rippleAddSequenceCycles = 15
	rippleIncrementCycles   = 4
	rippleFirstColumn       = 4
	rippleTablePageCount    = 18
	rippleTablePagesPath    = "golden/ripple_tables.bin"
	rippleMapPathFormat     = "golden/ripple_map_%d.bin"
	rippleTearPathFormat    = "golden/ripple_tear_%d.bin"
	rippleScriptPath        = "golden/ripple_script.bin"
	rippleInitialPagePath   = "golden/ripple_initial_page.bin"
)

// The generated code of each segment: the dump of the bank that holds it (the segments alternate between bank 0 and bank 4,
// the next one is unpacked into the other while a segment runs) and where its second routine starts
var rippleSegmentCodes = [rippleSegmentCount]struct {
	dump          string
	secondRoutine int
}{
	{"memory_frame4003_bank0.bin", 0xDCC4},
	{"memory_frame4450_bank4.bin", 0xDD05},
	{"memory_frame4640_bank0.bin", 0xDD03},
	{"memory_frame4960_bank4.bin", 0xDCE5},
}

type rippleStore struct {
	column, gap, offset, row int
}

// Extracts what the ZX scene runs on from the memory dumps of the emulator
// (go run -C emulator run_cubelon.go assertions.go motion_analyzer.go --no-frames --no-audio
// --dump-memory=3990,4003,4450,4640,4960 --stop-at=4961): the table pages, the class map of each
// segment (from its generated routines), the timed script and the page the first call reads
// before anything has been copied to it
func runRippleExtract(dump string) {
	tableBank, err := os.ReadFile(dump + "/" + rippleTableBank)
	exitOnRippleError(err)
	memory, err := os.ReadFile(dump + "/" + rippleInitialMemory)
	exitOnRippleError(err)
	exitOnRippleError(checkUniformPointers(memory))

	exitOnRippleError(os.WriteFile(rippleTablePagesPath, tableBank[:rippleTablePageCount*ripplePageSize], 0644))
	exitOnRippleError(os.WriteFile(rippleScriptPath, memory[rippleScriptStart:rippleScriptEnd], 0644))
	exitOnRippleError(os.WriteFile(rippleInitialPagePath, memory[rippleInitialPage:rippleInitialPage+ripplePageSize], 0644))
	for segment, code := range rippleSegmentCodes {
		bank, err := os.ReadFile(dump + "/" + code.dump)
		exitOnRippleError(err)
		classes, err := rippleMapOfCode(bank, code.secondRoutine)
		exitOnRippleError(err)
		exitOnRippleError(os.WriteFile(fmt.Sprintf(rippleMapPathFormat, segment), classes.bytes(), 0644))
		fmt.Printf("Segment %d: %d distinct classes\n", segment+1, classes.classCount())
	}
	data, err := loadRippleSource()
	exitOnRippleError(err)
	for segment, code := range rippleSegmentCodes {
		bank, err := os.ReadFile(dump + "/" + code.dump)
		exitOnRippleError(err)
		fmt.Printf("Segment %d:\n", segment+1)
		tear, err := rippleTearOfSegment(data, bank, code.secondRoutine, segment)
		exitOnRippleError(err)
		exitOnRippleError(os.WriteFile(fmt.Sprintf(rippleTearPathFormat, segment), tear.bytes(), 0644))
	}
	fmt.Printf("Exported %d table pages, the script (%d bytes) and the initial page\n", rippleTablePageCount, rippleScriptEnd-rippleScriptStart)
}

func exitOnRippleError(err error) {
	if err != nil {
		fmt.Println("Error:", err)
		os.Exit(1)
	}
}

// Every pop of a routine returns the same pointer, so a store's source depends only on its offset
func checkUniformPointers(memory []byte) error {
	const pointerTable = 0x9600
	for index := 2; index < 64; index += 2 {
		if memory[pointerTable+index] != memory[pointerTable] || memory[pointerTable+index+1] != memory[pointerTable+1] {
			return fmt.Errorf("the pointer table differs at entry %d", index/2)
		}
	}
	return nil
}

func rippleMapOfCode(code []byte, secondRoutine int) (rippleMap, error) {
	var classes rippleMap
	routines, err := parseRippleRoutines(code, secondRoutine-rippleBankBase)
	if err != nil {
		return classes, err
	}
	var seen [rippleRows][rippleColumns]bool
	for routine, stores := range routines {
		for _, store := range stores {
			column := store.column - rippleFirstColumn
			if column < 0 || column >= rippleColumns {
				return classes, fmt.Errorf("a store lies in column %d", store.column)
			}
			if store.row%2 != routine {
				return classes, fmt.Errorf("routine %d stores to row %d", routine, store.row)
			}
			if seen[store.row][column] {
				return classes, fmt.Errorf("row %d column %d is stored twice", store.row, store.column)
			}
			seen[store.row][column] = true
			classes[store.row][column] = uint8(store.offset)
		}
	}
	for row := range seen {
		for column := range seen[row] {
			if !seen[row][column] {
				return classes, fmt.Errorf("row %d column %d is never stored", row, column+rippleFirstColumn)
			}
		}
	}
	return classes, nil
}

// The two routines follow each other: each saves SP, points SP at the pointer table, pops a pointer for each group of
// loads and ends with the load of the saved SP. A group reads the table at the pointer plus the offsets that the
// adds and increments of L reach; every load is stored to some screen bytes
func parseRippleRoutines(code []byte, secondRoutine int) (routines [2][]rippleStore, err error) {
	position := 0
	for routine := range routines {
		routines[routine], position, err = parseRippleRoutine(code, position)
		if err != nil {
			return routines, fmt.Errorf("routine %d: %w", routine, err)
		}
		if routine == 0 && position != secondRoutine {
			return routines, fmt.Errorf("the first routine ends at $%04X, not at $%04X", rippleBankBase+position, rippleBankBase+secondRoutine)
		}
	}
	return routines, nil
}

func parseRippleRoutine(code []byte, position int) ([]rippleStore, int, error) {
	if code[position] != rippleProloguePrefix || code[position+1] != rippleSavedSPOpcode {
		return nil, position, fmt.Errorf("no prologue at $%04X", rippleBankBase+position)
	}
	position += 4
	var stores []rippleStore
	offset := 0
	gap := rippleSaveSPCycles
	for {
		switch code[position] {
		case rippleCopySPToHL:
			gap += rippleLoadSPCycles
			position++
		case rippleLoadAFromHL:
			gap += rippleLoadFromHLCycles
			position++
		case ripplePopHL:
			offset = 0
			gap += ripplePopCycles
			position++
		case rippleLoadAFromL:
			if code[position+1] != rippleAddImmediate || code[position+3] != rippleLoadLFromA {
				return nil, position, fmt.Errorf("unexpected add sequence at $%04X", rippleBankBase+position)
			}
			offset += int(code[position+2])
			gap += rippleAddSequenceCycles
			position += 4
		case rippleIncrementL:
			offset++
			gap += rippleIncrementCycles
			position++
		case rippleStoreOpcode:
			address := int(code[position+1]) | int(code[position+2])<<8
			column, row := rippleScreenPosition(address)
			stores = append(stores, rippleStore{column: column, gap: gap, offset: offset, row: row})
			gap = 0
			position += 3
		case rippleLoadSPOpcode:
			return stores, position + 4, nil
		default:
			return nil, position, fmt.Errorf("unknown opcode $%02X at $%04X", code[position], rippleBankBase+position)
		}
	}
}

func rippleScreenPosition(address int) (column, row int) {
	relative := address - rippleScreenBase
	return relative & 31, (relative>>11)<<6 | ((relative>>5)&7)<<3 | (relative>>8)&7
}
