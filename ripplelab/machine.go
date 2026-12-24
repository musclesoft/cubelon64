package main

import (
	"cubelon-emu/c64"
	"cubelon-emu/m6502"
)

const (
	cyclesPerFrame = 19656
	linesPerFrame  = 312
	returnAddress  = 0x0200
	stepLimit      = 50_000_000
)

type keyboard struct {
	memory  *c64.Memory
	pressed [8]byte
	column  byte
}

func (board *keyboard) Read(address uint16) byte {
	if address == 0xDC01 && board.memory.ProcessorPort&4 != 0 {
		value := byte(0xFF)
		for column := 0; column < 8; column++ {
			if board.column>>uint(column)&1 == 0 {
				value &^= board.pressed[column]
			}
		}
		return value
	}
	return board.memory.Read(address)
}

func (board *keyboard) Write(address uint16, value byte) {
	if address == 0xDC00 {
		board.column = value
	}
	board.memory.Write(address, value)
}

type machine struct {
	cpu      *m6502.CPU
	keyboard *keyboard
	memory   *c64.Memory
	vic      *c64.VIC
}

func newMachine() *machine {
	memory := c64.NewMemory()
	memory.ProcessorPort = 0x35
	vic := c64.NewVIC(memory)
	memory.VIC = vic
	board := &keyboard{memory: memory}
	return &machine{cpu: m6502.New(board), keyboard: board, memory: memory, vic: vic}
}

func (m *machine) load(address int, data []byte) {
	copy(m.memory.RAM[address:], data)
}

func (m *machine) step() uint64 {
	opcode := m.memory.Read(m.cpu.PC)
	before := m.cpu.Cycles
	m.memory.CIA1.AdvanceTo(before)
	snapshot := *m.cpu
	m.vic.TimedRead = false
	m.cpu.Step()
	nominal := m.cpu.Cycles - before
	end := m.vic.Retire(before, int(nominal), opcode)
	if m.vic.TimedRead {
		*m.cpu = snapshot
		m.cpu.Step()
	}
	m.cpu.Cycles = end
	if m.vic.RasterIRQ {
		start := m.cpu.Cycles
		m.cpu.IRQ()
		if m.cpu.Cycles != start {
			m.cpu.Cycles = m.vic.Retire(start, int(m.cpu.Cycles-start), c64.InterruptOpcode)
		}
	}
	return nominal
}
