package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"cubelon-emu/c64"
	"cubelon-emu/m6502"
)

var errConditionNotMet = errors.New("condition not met")

// MetaAssertion represents an assertion from the .meta.json file
type MetaAssertion struct {
	Address        int    `json:"address"`
	MemoryAddr     int    `json:"memory_addr"`
	Type           string `json:"type"` // "memory", "value", "flag" or "register"
	ExpectedFile   string `json:"expected_file,omitempty"`
	Length         int    `json:"length,omitempty"`
	FileOffset     int    `json:"file_offset,omitempty"`
	ExpectedVal    *int   `json:"expected_value,omitempty"`
	Flag           string `json:"flag,omitempty"`
	Register       string `json:"register,omitempty"`
	SourceRegister string `json:"source_register,omitempty"`
	CondSymbol     string `json:"cond_symbol,omitempty"`
	CondValue      *int   `json:"cond_value,omitempty"`
}

// Metadata holds assertion and symbol data from .meta.json
type Metadata struct {
	Assertions        map[uint16][]MetaAssertion // Indexed by PC for fast lookup
	FlagSetters       []SourceInstruction
	ImmediateLoads    []SourceInstruction
	RegisterTransfers []SourceInstruction
	ImmediateCompares []SourceInstruction
	Branches          []SourceInstruction
	Symbols           map[string]int `json:"symbols"`
}

// AssertionChecker manages runtime assertion checking
type AssertionChecker struct {
	Meta           *Metadata
	BaseDir        string
	PassCount      int
	CheckedAsserts map[string]bool              // Track which assertions (PC+condition) we've checked
	ReachedSeen    map[reachedAssertionKey]bool // flag and register assertions reached at least once
}

// LoadMetadata loads a .meta.json file
func LoadMetadata(prgPath string) (*Metadata, error) {
	metaPath := prgPath + ".meta.json"

	// Check if metadata file exists
	if _, err := os.Stat(metaPath); os.IsNotExist(err) {
		return nil, nil // No metadata file, not an error
	}

	data, err := os.ReadFile(metaPath)
	if err != nil {
		return nil, fmt.Errorf("reading metadata: %w", err)
	}

	// Parse JSON with string keys first
	var rawMeta struct {
		Assertions        map[string][]MetaAssertion `json:"assertions"`
		FlagSetters       []SourceInstruction        `json:"flag_setters"`
		ImmediateLoads    []SourceInstruction        `json:"immediate_loads"`
		RegisterTransfers []SourceInstruction        `json:"register_transfers"`
		ImmediateCompares []SourceInstruction        `json:"immediate_compares"`
		Branches          []SourceInstruction        `json:"branches"`
		Symbols           map[string]int             `json:"symbols"`
	}
	if err := json.Unmarshal(data, &rawMeta); err != nil {
		return nil, fmt.Errorf("parsing metadata: %w", err)
	}

	// Convert assertion keys from hex strings to uint16 for fast lookup
	meta := &Metadata{
		Assertions:        make(map[uint16][]MetaAssertion),
		FlagSetters:       rawMeta.FlagSetters,
		ImmediateLoads:    rawMeta.ImmediateLoads,
		RegisterTransfers: rawMeta.RegisterTransfers,
		ImmediateCompares: rawMeta.ImmediateCompares,
		Branches:          rawMeta.Branches,
		Symbols:           rawMeta.Symbols,
	}

	for addrStr, assertions := range rawMeta.Assertions {
		// Parse hex address (format: "0x1B2D")
		var pc uint16
		if _, err := fmt.Sscanf(addrStr, "0x%X", &pc); err != nil {
			return nil, fmt.Errorf("parsing address %s: %w", addrStr, err)
		}
		meta.Assertions[pc] = assertions
	}

	return meta, nil
}

// NewAssertionChecker creates a new assertion checker
func NewAssertionChecker(meta *Metadata, prgDir string) *AssertionChecker {
	return &AssertionChecker{
		Meta:           meta,
		BaseDir:        prgDir,
		CheckedAsserts: make(map[string]bool),
		ReachedSeen:    make(map[reachedAssertionKey]bool),
	}
}

// Total is the number of assertions in the metadata
func (ac *AssertionChecker) Total() int {
	total := 0
	for _, assertions := range ac.Meta.Assertions {
		total += len(assertions)
	}
	return total
}

// AllPassed reports whether every assertion has been reached and has passed
func (ac *AssertionChecker) AllPassed() bool {
	return ac.PassCount == ac.Total()
}

// Check runs assertions for the current PC
func (ac *AssertionChecker) Check(cpu *m6502.CPU, mem *c64.Memory) {
	pc := cpu.PC
	if ac.Meta == nil {
		return
	}

	// Look up assertions for this PC (direct uint16 lookup, no string allocation)
	assertions, ok := ac.Meta.Assertions[pc]
	if !ok {
		return
	}

	// Check each assertion, tracking which ones we've already checked
	anyChecked := false
	for i, assertion := range assertions {
		if assertion.Type == "flag" {
			ac.checkFlag(pc, i, &assertion, cpu.P)
			continue
		}
		if assertion.Type == "register" {
			ac.checkRegister(pc, i, &assertion, cpu)
			continue
		}

		// Build unique key for this assertion (PC + index + condition)
		// Must include index so multiple assertions at same PC with same condition are distinct
		assertKey := fmt.Sprintf("%04X:%d", pc, i)
		if assertion.CondSymbol != "" && assertion.CondValue != nil {
			assertKey = fmt.Sprintf("%04X:%d:%s=%d", pc, i, assertion.CondSymbol, *assertion.CondValue)
		}

		// Skip if we've already checked this specific assertion
		if ac.CheckedAsserts[assertKey] {
			continue
		}

		// Run the assertion
		result := ac.runAssertion(&assertion, mem)
		if result == errConditionNotMet {
			// Condition not met, skip silently (don't mark as checked)
			continue
		}

		// Mark this specific assertion as checked
		ac.CheckedAsserts[assertKey] = true

		// Print header on first assertion checked at this PC
		if !anyChecked {
			fmt.Printf("\n🔍 Checking assertions at PC=$%04X\n", pc)
			anyChecked = true
		}

		// Report result
		if result != nil {
			panic(fmt.Sprintf("assertion failed at PC=$%04X: %v", pc, result))
		} else {
			fmt.Printf("  ✓ PASS: %s\n", ac.formatAssertion(&assertion))
			ac.PassCount++
		}
	}
}

var statusFlagMasks = map[string]byte{
	"C": m6502.FlagC,
	"D": m6502.FlagD,
	"I": m6502.FlagI,
	"N": m6502.FlagN,
	"V": m6502.FlagV,
	"Z": m6502.FlagZ,
}

// checkFlag panics whenever the instruction at pc is about to run with the asserted status flag
// at the wrong value. It runs on every execution, and counts as passed once the instruction has
// been reached.
func (ac *AssertionChecker) checkFlag(pc uint16, index int, assertion *MetaAssertion, status byte) {
	if assertion.ExpectedVal == nil {
		panic(fmt.Sprintf("flag assertion at PC=$%04X is missing its value", pc))
	}
	expected := *assertion.ExpectedVal
	actual := 0
	if status&statusFlagMasks[assertion.Flag] != 0 {
		actual = 1
	}
	if actual != expected {
		panic(fmt.Sprintf("assertion failed at PC=$%04X: executed with flag %s = %d, expected %d", pc, assertion.Flag, actual, expected))
	}
	ac.markReached(pc, index)
}

// checkRegister panics whenever the instruction at pc is about to run with the asserted register
// holding another value than expected: the immediate value, or the value of the source register.
// Like checkFlag it runs on every execution.
func (ac *AssertionChecker) checkRegister(pc uint16, index int, assertion *MetaAssertion, cpu *m6502.CPU) {
	actual := registerValue(pc, assertion.Register, cpu)
	if assertion.SourceRegister != "" {
		expected := registerValue(pc, assertion.SourceRegister, cpu)
		if actual != expected {
			panic(fmt.Sprintf("assertion failed at PC=$%04X: executed with register %s = $%02X, expected the value $%02X of register %s", pc, assertion.Register, actual, expected, assertion.SourceRegister))
		}
		ac.markReached(pc, index)
		return
	}
	if assertion.ExpectedVal == nil {
		panic(fmt.Sprintf("register assertion at PC=$%04X is missing its value", pc))
	}
	if int(actual) != *assertion.ExpectedVal {
		panic(fmt.Sprintf("assertion failed at PC=$%04X: executed with register %s = $%02X, expected $%02X", pc, assertion.Register, actual, *assertion.ExpectedVal))
	}
	ac.markReached(pc, index)
}

func registerValue(pc uint16, name string, cpu *m6502.CPU) byte {
	switch name {
	case "A":
		return cpu.A
	case "X":
		return cpu.X
	case "Y":
		return cpu.Y
	}
	panic(fmt.Sprintf("register assertion at PC=$%04X has the unknown register %q", pc, name))
}

func (ac *AssertionChecker) markReached(pc uint16, index int) {
	key := reachedAssertionKey{pc, index}
	if !ac.ReachedSeen[key] {
		ac.ReachedSeen[key] = true
		ac.PassCount++
	}
}

type reachedAssertionKey struct {
	pc    uint16
	index int
}

func (ac *AssertionChecker) runAssertion(assertion *MetaAssertion, mem *c64.Memory) error {
	// Check condition first (if present)
	if assertion.CondSymbol != "" && assertion.CondValue != nil {
		condAddr, err := ac.resolveSymbol(assertion.CondSymbol)
		if err != nil {
			return fmt.Errorf("resolving condition symbol %s: %w", assertion.CondSymbol, err)
		}

		condActual := mem.Read(uint16(condAddr))
		condExpected := uint8(*assertion.CondValue)

		if condActual != condExpected {
			// Condition not met, skip silently
			return errConditionNotMet
		}
	}

	switch assertion.Type {
	case "memory":
		return ac.checkMemory(assertion.MemoryAddr, assertion, mem)
	case "value":
		return ac.checkValue(assertion.MemoryAddr, assertion, mem)
	default:
		return fmt.Errorf("unknown assertion type: %s", assertion.Type)
	}
}

func (ac *AssertionChecker) checkMemory(addr int, assertion *MetaAssertion, mem *c64.Memory) error {
	// Load expected data from file
	expectedPath := filepath.Join(ac.BaseDir, assertion.ExpectedFile)
	expected, err := os.ReadFile(expectedPath)
	if err != nil {
		return fmt.Errorf("loading expected file %s: %w", assertion.ExpectedFile, err)
	}

	// Check file has enough data at offset
	fileOffset := assertion.FileOffset
	if len(expected) < fileOffset+assertion.Length {
		return fmt.Errorf("expected file too small: need %d bytes at offset %d, file has %d bytes",
			assertion.Length, fileOffset, len(expected))
	}

	// Read actual memory (addr already includes any offset from symbol expression)
	actual := make([]byte, assertion.Length)
	for i := 0; i < assertion.Length; i++ {
		actual[i] = mem.Read(uint16(addr + i))
	}

	// Compare with data at file offset
	expectedSlice := expected[fileOffset : fileOffset+assertion.Length]
	if !bytes.Equal(actual, expectedSlice) {
		firstDiff := 0
		differing := 0
		for i := range actual {
			if actual[i] != expectedSlice[i] {
				if differing == 0 {
					firstDiff = i
				}
				differing++
			}
		}
		return fmt.Errorf("memory mismatch at $%04X (file offset %d, %d bytes): %d bytes differ, first at +%d (expected $%02X, got $%02X)",
			addr, fileOffset, assertion.Length, differing, firstDiff, expectedSlice[firstDiff], actual[firstDiff])
	}

	return nil
}

func (ac *AssertionChecker) checkValue(addr int, assertion *MetaAssertion, mem *c64.Memory) error {
	if assertion.ExpectedVal == nil {
		return fmt.Errorf("value assertion missing expected_value")
	}

	actual := mem.Read(uint16(addr))
	expected := uint8(*assertion.ExpectedVal)

	if actual != expected {
		return fmt.Errorf("value mismatch at $%04X: expected $%02X, got $%02X", addr, expected, actual)
	}

	return nil
}

func (ac *AssertionChecker) resolveSymbol(symbol string) (int, error) {
	// Try direct hex address
	if strings.HasPrefix(symbol, "$") {
		addr, err := strconv.ParseInt(symbol[1:], 16, 32)
		if err == nil {
			return int(addr), nil
		}
	}

	// Try symbol table
	if addr, ok := ac.Meta.Symbols[symbol]; ok {
		return addr, nil
	}

	return 0, fmt.Errorf("unknown symbol: %s", symbol)
}

func (ac *AssertionChecker) formatAssertion(assertion *MetaAssertion) string {
	switch assertion.Type {
	case "memory":
		return fmt.Sprintf("$%04X matches %s (%d bytes)", assertion.MemoryAddr, assertion.ExpectedFile, assertion.Length)
	case "value":
		if assertion.ExpectedVal != nil {
			return fmt.Sprintf("$%04X == %d", assertion.MemoryAddr, *assertion.ExpectedVal)
		}
		return fmt.Sprintf("$%04X == ???", assertion.MemoryAddr)
	default:
		return fmt.Sprintf("unknown type: %s", assertion.Type)
	}
}

// Summary prints assertion results
func (ac *AssertionChecker) Summary() {
	fmt.Printf("\nAssertion Summary: %d of %d assertions passed\n", ac.PassCount, ac.Total())
}

// OptimizationAnalyzer watches the instructions of a validate run and suggests source changes.
type OptimizationAnalyzer interface {
	// Observe is called before the instruction at cpu.PC runs.
	Observe(cpu *m6502.CPU, opcode byte)
	// Suggestions lists the source changes the observed run supports.
	Suggestions() []string
}

// ReportOptimizationSuggestions prints the suggestions of all analyzers.
func ReportOptimizationSuggestions(analyzers []OptimizationAnalyzer) {
	var suggestions []string
	for _, analyzer := range analyzers {
		suggestions = append(suggestions, analyzer.Suggestions()...)
	}
	if len(suggestions) == 0 {
		fmt.Printf("\nOptimization suggestions: none\n")
		return
	}
	fmt.Printf("\nOptimization suggestions: %d\n", len(suggestions))
	for _, suggestion := range suggestions {
		fmt.Printf("  %s\n", suggestion)
	}
}

// InterruptObserver is implemented by analyzers that need to know when the CPU takes an interrupt.
type InterruptObserver interface {
	Interrupted()
}

// SourceInstruction is an instruction of the program with its source location, from the .meta.json file.
type SourceInstruction struct {
	Address  uint16 `json:"address"`
	File     string `json:"file"`
	Line     int    `json:"line"`
	Mnemonic string `json:"mnemonic"`
	Operand  string `json:"operand"`
}

func (instruction SourceInstruction) location() string {
	return fmt.Sprintf("%s:%d $%04X", filepath.Base(instruction.File), instruction.Line, instruction.Address)
}

func indexByAddress(instructions []SourceInstruction) map[uint16]SourceInstruction {
	byAddress := make(map[uint16]SourceInstruction, len(instructions))
	for _, instruction := range instructions {
		byAddress[instruction.Address] = instruction
	}
	return byAddress
}

func sortedAddresses[Stats any](stats map[uint16]*Stats, selected func(*Stats) bool) []uint16 {
	var addresses []uint16
	for pc, entry := range stats {
		if selected(entry) {
			addresses = append(addresses, pc)
		}
	}
	sort.Slice(addresses, func(i, j int) bool { return addresses[i] < addresses[j] })
	return addresses
}

type flagSetterEffect struct {
	flagMask byte
	flagName string
	value    int
}

var flagSetterEffects = map[byte]flagSetterEffect{
	0x18: {m6502.FlagC, "C", 0},
	0x38: {m6502.FlagC, "C", 1},
	0x58: {m6502.FlagI, "I", 0},
	0x78: {m6502.FlagI, "I", 1},
}

type flagSetterStats struct {
	effect     flagSetterEffect
	executions int
	redundant  int
}

// FlagSetterAnalyzer counts for every executed CLC, SEC, CLI and SEI how often it found its flag
// already in the state it sets, and suggests assert_flag for those that never changed it.
type FlagSetterAnalyzer struct {
	setters map[uint16]SourceInstruction
	stats   map[uint16]*flagSetterStats
}

func NewFlagSetterAnalyzer(setters []SourceInstruction) *FlagSetterAnalyzer {
	return &FlagSetterAnalyzer{
		setters: indexByAddress(setters),
		stats:   make(map[uint16]*flagSetterStats),
	}
}

func (a *FlagSetterAnalyzer) Observe(cpu *m6502.CPU, opcode byte) {
	effect, isSetter := flagSetterEffects[opcode]
	if !isSetter {
		return
	}
	stats, ok := a.stats[cpu.PC]
	if !ok {
		stats = &flagSetterStats{effect: effect}
		a.stats[cpu.PC] = stats
	}
	stats.executions++
	flagSet := cpu.P&effect.flagMask != 0
	if flagSet == (effect.value == 1) {
		stats.redundant++
	}
}

func (a *FlagSetterAnalyzer) Suggestions() []string {
	addresses := sortedAddresses(a.stats, func(stats *flagSetterStats) bool { return stats.redundant == stats.executions })
	suggestions := make([]string, len(addresses))
	for i, pc := range addresses {
		suggestions[i] = a.suggestion(pc)
	}
	return suggestions
}

func (a *FlagSetterAnalyzer) suggestion(pc uint16) string {
	stats := a.stats[pc]
	setter, known := a.setters[pc]
	if !known {
		return fmt.Sprintf("$%04X: CLC/SEC/CLI/SEI without a source location in the metadata never changed its flag (%d executions)", pc, stats.executions)
	}
	effect := stats.effect
	return fmt.Sprintf("%s: replace %s with assert_flag %s, %d (never changed the %s flag in %d executions)", setter.location(), setter.Mnemonic, effect.flagName, effect.value, effect.flagName, stats.executions)
}

type immediateLoadStats struct {
	executions   int
	redundant    int
	flagsChanged int
}

// ImmediateLoadAnalyzer counts for every executed LDA, LDX and LDY immediate how often the register
// already held the value, and suggests replacing those that always did with assert_reg. A load that runs before
// anything has written its register is never redundant: the emulator's start value is not a value
// the program put there.
type ImmediateLoadAnalyzer struct {
	loads    map[uint16]SourceInstruction
	stats    map[uint16]*immediateLoadStats
	assigned [registerCount]bool
}

const (
	registerNone = iota
	registerA
	registerX
	registerY
	registerCount
)

var registerWrittenBy = [256]int{
	0x01: registerA, 0x05: registerA, 0x09: registerA, 0x0A: registerA, 0x0D: registerA,
	0x11: registerA, 0x15: registerA, 0x19: registerA, 0x1D: registerA,
	0x21: registerA, 0x25: registerA, 0x29: registerA, 0x2A: registerA, 0x2D: registerA,
	0x31: registerA, 0x35: registerA, 0x39: registerA, 0x3D: registerA,
	0x41: registerA, 0x45: registerA, 0x49: registerA, 0x4A: registerA, 0x4D: registerA,
	0x51: registerA, 0x55: registerA, 0x59: registerA, 0x5D: registerA,
	0x61: registerA, 0x65: registerA, 0x68: registerA, 0x69: registerA, 0x6A: registerA, 0x6D: registerA,
	0x71: registerA, 0x75: registerA, 0x79: registerA, 0x7D: registerA,
	0x88: registerY, 0x8A: registerA, 0x98: registerA,
	0xA0: registerY, 0xA1: registerA, 0xA2: registerX, 0xA4: registerY, 0xA5: registerA, 0xA6: registerX,
	0xA8: registerY, 0xA9: registerA, 0xAA: registerX, 0xAC: registerY, 0xAD: registerA, 0xAE: registerX,
	0xB1: registerA, 0xB4: registerY, 0xB5: registerA, 0xB6: registerX, 0xB9: registerA, 0xBA: registerX,
	0xBC: registerY, 0xBD: registerA, 0xBE: registerX,
	0xC8: registerY, 0xCA: registerX,
	0xE1: registerA, 0xE5: registerA, 0xE8: registerX, 0xE9: registerA, 0xED: registerA,
	0xF1: registerA, 0xF5: registerA, 0xF9: registerA, 0xFD: registerA,
}

func NewImmediateLoadAnalyzer(loads []SourceInstruction) *ImmediateLoadAnalyzer {
	return &ImmediateLoadAnalyzer{
		loads: indexByAddress(loads),
		stats: make(map[uint16]*immediateLoadStats),
	}
}

func (a *ImmediateLoadAnalyzer) Observe(cpu *m6502.CPU, opcode byte) {
	written := registerWrittenBy[opcode]
	if written == registerNone {
		return
	}
	defer func() { a.assigned[written] = true }()
	var register byte
	switch opcode {
	case 0xA9:
		register = cpu.A
	case 0xA2:
		register = cpu.X
	case 0xA0:
		register = cpu.Y
	default:
		return
	}
	stats, ok := a.stats[cpu.PC]
	if !ok {
		stats = &immediateLoadStats{}
		a.stats[cpu.PC] = stats
	}
	stats.executions++
	value := cpu.Mem.Read(cpu.PC + 1)
	if register != value || !a.assigned[written] {
		return
	}
	stats.redundant++
	if cpu.P&(m6502.FlagN|m6502.FlagZ) != loadFlags(value) {
		stats.flagsChanged++
	}
}

type registerTransferEffect struct {
	source int
	target int
}

var registerTransferEffects = map[byte]registerTransferEffect{
	0x8A: {registerX, registerA},
	0x98: {registerY, registerA},
	0xA8: {registerA, registerY},
	0xAA: {registerA, registerX},
}

var registerNames = [registerCount]string{registerA: "A", registerX: "X", registerY: "Y"}

func registerOf(cpu *m6502.CPU, register int) byte {
	switch register {
	case registerA:
		return cpu.A
	case registerX:
		return cpu.X
	}
	return cpu.Y
}

type registerTransferStats struct {
	effect       registerTransferEffect
	executions   int
	redundant    int
	flagsChanged int
}

// RegisterTransferAnalyzer counts for every executed TAX, TAY, TXA and TYA how often the target
// already held the value, and suggests replacing those that always did with assert_reg. A transfer
// into a register nothing has written yet is never redundant, as for ImmediateLoadAnalyzer.
type RegisterTransferAnalyzer struct {
	transfers map[uint16]SourceInstruction
	stats     map[uint16]*registerTransferStats
	assigned  [registerCount]bool
}

func NewRegisterTransferAnalyzer(transfers []SourceInstruction) *RegisterTransferAnalyzer {
	return &RegisterTransferAnalyzer{
		transfers: indexByAddress(transfers),
		stats:     make(map[uint16]*registerTransferStats),
	}
}

func (a *RegisterTransferAnalyzer) Observe(cpu *m6502.CPU, opcode byte) {
	written := registerWrittenBy[opcode]
	if written == registerNone {
		return
	}
	defer func() { a.assigned[written] = true }()
	effect, isTransfer := registerTransferEffects[opcode]
	if !isTransfer {
		return
	}
	stats, ok := a.stats[cpu.PC]
	if !ok {
		stats = &registerTransferStats{effect: effect}
		a.stats[cpu.PC] = stats
	}
	stats.executions++
	value := registerOf(cpu, effect.source)
	if registerOf(cpu, effect.target) != value || !a.assigned[effect.target] {
		return
	}
	stats.redundant++
	if cpu.P&(m6502.FlagN|m6502.FlagZ) != loadFlags(value) {
		stats.flagsChanged++
	}
}

func (a *RegisterTransferAnalyzer) Suggestions() []string {
	addresses := sortedAddresses(a.stats, func(stats *registerTransferStats) bool { return stats.redundant == stats.executions })
	suggestions := make([]string, len(addresses))
	for i, pc := range addresses {
		suggestions[i] = a.suggestion(pc)
	}
	return suggestions
}

func (a *RegisterTransferAnalyzer) suggestion(pc uint16) string {
	stats := a.stats[pc]
	transfer, known := a.transfers[pc]
	if !known {
		return fmt.Sprintf("$%04X: register transfer without a source location in the metadata never changed its register (%d executions)", pc, stats.executions)
	}
	flags := "N and Z unchanged too"
	if stats.flagsChanged > 0 {
		flags = fmt.Sprintf("N or Z differed in %d executions: keep the transfer if they are read", stats.flagsChanged)
	}
	target, source := registerNames[stats.effect.target], registerNames[stats.effect.source]
	return fmt.Sprintf("%s: replace %s with assert_reg %s, %s (the registers held the same value in all %d executions; %s)", transfer.location(), transfer.Mnemonic, target, source, stats.executions, flags)
}

var immediateCompareRegisters = map[byte]int{
	0xC0: registerY,
	0xC9: registerA,
	0xE0: registerX,
}

const (
	allCompareFlags     = m6502.FlagN | m6502.FlagZ | m6502.FlagC
	rtiOpcode           = 0x40
	maxCompareLookahead = 64
)

var compareFlags = [...]byte{m6502.FlagN, m6502.FlagZ, m6502.FlagC}

var compareFlagNames = [...]string{"N", "Z", "C"}

// flagAccess returns the flags among N, Z and C that the instruction reads and the ones it writes.
func flagAccess(opcode byte) (reads, writes byte) {
	switch opcode {
	case 0x00, 0x08:
		return allCompareFlags, 0
	case 0x18, 0x38:
		return 0, m6502.FlagC
	case 0x28, rtiOpcode:
		return 0, allCompareFlags
	case 0x88, 0x8A, 0x98, 0xA8, 0xAA, 0xBA, 0xC8, 0xCA, 0xE8, 0x68:
		return 0, m6502.FlagN | m6502.FlagZ
	case 0x9A, 0xEA:
		return 0, 0
	}
	group, mode, operation := opcode&3, opcode>>2&7, opcode>>5
	switch {
	case opcode&0x1F == 0x10:
		switch operation {
		case 0:
			return m6502.FlagN, 0
		case 1:
			return m6502.FlagN, 0
		case 4, 5:
			return m6502.FlagC, 0
		case 6, 7:
			return m6502.FlagZ, 0
		}
		return 0, 0
	case group == 1:
		switch operation {
		case 3, 7:
			return m6502.FlagC, allCompareFlags
		case 4:
			return 0, 0
		case 6:
			return 0, allCompareFlags
		}
		return 0, m6502.FlagN | m6502.FlagZ
	case group == 2:
		switch operation {
		case 0, 2:
			return 0, allCompareFlags
		case 1, 3:
			return m6502.FlagC, allCompareFlags
		case 5, 6, 7:
			return 0, m6502.FlagN | m6502.FlagZ
		}
		return 0, 0
	case group == 0:
		switch {
		case operation == 1 && (mode == 1 || mode == 3):
			return 0, m6502.FlagN | m6502.FlagZ
		case operation == 5:
			return 0, m6502.FlagN | m6502.FlagZ
		case operation == 6 || operation == 7:
			return 0, allCompareFlags
		}
	}
	return 0, 0
}

type immediateCompareStats struct {
	executions int
	read       [len(compareFlags)]int
	wrong      [len(compareFlags)]int
	seen       [len(compareFlags)]byte
}

type pendingCompare struct {
	stats      *immediateCompareStats
	before     byte
	result     byte
	unresolved byte
	lookahead  int
}

// ImmediateCompareAnalyzer follows every executed CMP, CPX and CPY immediate to the instructions that
// read the flags it set, and suggests removing those whose flags that are read already held its
// result in all executions. A compare whose read flags never varied is left out: a branch that always
// goes one way is not a redundant compare. Interrupt handlers are followed apart from the code they
// interrupt.
type ImmediateCompareAnalyzer struct {
	compares map[uint16]SourceInstruction
	stats    map[uint16]*immediateCompareStats
	pending  *pendingCompare
	saved    []*pendingCompare
}

func NewImmediateCompareAnalyzer(compares []SourceInstruction) *ImmediateCompareAnalyzer {
	return &ImmediateCompareAnalyzer{
		compares: indexByAddress(compares),
		stats:    make(map[uint16]*immediateCompareStats),
	}
}

// Interrupted is called when the CPU takes an interrupt.
func (a *ImmediateCompareAnalyzer) Interrupted() {
	a.saved = append(a.saved, a.pending)
	a.pending = nil
}

func (a *ImmediateCompareAnalyzer) Observe(cpu *m6502.CPU, opcode byte) {
	reads, writes := flagAccess(opcode)
	a.follow(reads, writes)
	if opcode == rtiOpcode && len(a.saved) > 0 {
		a.pending = a.saved[len(a.saved)-1]
		a.saved = a.saved[:len(a.saved)-1]
		return
	}
	if register, isCompare := immediateCompareRegisters[opcode]; isCompare {
		a.start(cpu, register)
	}
}

func (a *ImmediateCompareAnalyzer) follow(reads, writes byte) {
	pending := a.pending
	if pending == nil {
		return
	}
	pending.lookahead++
	if pending.lookahead > maxCompareLookahead {
		reads = pending.unresolved
		writes = pending.unresolved
	}
	for i, flag := range compareFlags {
		if pending.unresolved&flag == 0 || reads&flag == 0 {
			continue
		}
		result := pending.result & flag
		pending.stats.read[i]++
		if pending.before&flag != result {
			pending.stats.wrong[i]++
		}
		pending.stats.seen[i] |= 1 << min(result, 1)
	}
	pending.unresolved &^= reads | writes
	if pending.unresolved == 0 {
		a.pending = nil
	}
}

func (a *ImmediateCompareAnalyzer) start(cpu *m6502.CPU, register int) {
	stats, ok := a.stats[cpu.PC]
	if !ok {
		stats = &immediateCompareStats{}
		a.stats[cpu.PC] = stats
	}
	stats.executions++
	value := cpu.Mem.Read(cpu.PC + 1)
	registerValue := registerOf(cpu, register)
	difference := registerValue - value
	result := difference & m6502.FlagN
	if difference == 0 {
		result |= m6502.FlagZ
	}
	if registerValue >= value {
		result |= m6502.FlagC
	}
	a.pending = &pendingCompare{
		stats:      stats,
		before:     cpu.P & allCompareFlags,
		result:     result,
		unresolved: allCompareFlags,
	}
}

func (a *ImmediateCompareAnalyzer) Suggestions() []string {
	addresses := sortedAddresses(a.stats, func(stats *immediateCompareStats) bool { return stats.removable() })
	suggestions := make([]string, len(addresses))
	for i, pc := range addresses {
		suggestions[i] = a.suggestion(pc)
	}
	return suggestions
}

func (stats *immediateCompareStats) removable() bool {
	informative := false
	for i := range compareFlags {
		if stats.wrong[i] > 0 {
			return false
		}
		informative = informative || stats.seen[i] == 3
	}
	return informative || stats.readFlags() == ""
}

func (stats *immediateCompareStats) readFlags() string {
	var names []string
	for i, name := range compareFlagNames {
		if stats.read[i] > 0 {
			names = append(names, name)
		}
	}
	return strings.Join(names, "")
}

func (a *ImmediateCompareAnalyzer) suggestion(pc uint16) string {
	stats := a.stats[pc]
	compare, known := a.compares[pc]
	if !known {
		return fmt.Sprintf("$%04X: immediate compare without a source location in the metadata never changed the flags it sets (%d executions)", pc, stats.executions)
	}
	read := "no flag is read afterwards"
	if flags := stats.readFlags(); flags != "" {
		read = fmt.Sprintf("the flags read afterwards (%s) already held its result", flags)
	}
	return fmt.Sprintf("%s: remove %s %s (%s in all %d executions)", compare.location(), compare.Mnemonic, compare.Operand, read, stats.executions)
}

type branchStats struct {
	executions int
	taken      int
}

// BranchAnalyzer counts for every executed conditional branch how often it was taken, and suggests
// removing those that never were.
type BranchAnalyzer struct {
	branches map[uint16]SourceInstruction
	stats    map[uint16]*branchStats
}

func NewBranchAnalyzer(branches []SourceInstruction) *BranchAnalyzer {
	return &BranchAnalyzer{
		branches: indexByAddress(branches),
		stats:    make(map[uint16]*branchStats),
	}
}

func (a *BranchAnalyzer) Observe(cpu *m6502.CPU, opcode byte) {
	if opcode&0x1F != 0x10 {
		return
	}
	stats, ok := a.stats[cpu.PC]
	if !ok {
		stats = &branchStats{}
		a.stats[cpu.PC] = stats
	}
	stats.executions++
	if branchTaken(cpu.P, opcode) {
		stats.taken++
	}
}

func branchTaken(status, opcode byte) bool {
	flags := [...]byte{m6502.FlagN, m6502.FlagV, m6502.FlagC, m6502.FlagZ}
	flagSet := status&flags[opcode>>6] != 0
	branchesWhenSet := opcode&0x20 != 0
	return flagSet == branchesWhenSet
}

func (a *BranchAnalyzer) Suggestions() []string {
	addresses := sortedAddresses(a.stats, func(stats *branchStats) bool { return stats.taken == 0 })
	suggestions := make([]string, len(addresses))
	for i, pc := range addresses {
		suggestions[i] = a.suggestion(pc)
	}
	return suggestions
}

func (a *BranchAnalyzer) suggestion(pc uint16) string {
	executions := a.stats[pc].executions
	branch, known := a.branches[pc]
	if !known {
		return fmt.Sprintf("$%04X: branch without a source location in the metadata was never taken (%d executions)", pc, executions)
	}
	return fmt.Sprintf("%s: remove %s %s (never taken in %d executions)", branch.location(), branch.Mnemonic, branch.Operand, executions)
}

func loadFlags(value byte) byte {
	flags := value & m6502.FlagN
	if value == 0 {
		flags |= m6502.FlagZ
	}
	return flags
}

func (a *ImmediateLoadAnalyzer) Suggestions() []string {
	addresses := sortedAddresses(a.stats, func(stats *immediateLoadStats) bool { return stats.redundant == stats.executions })
	suggestions := make([]string, len(addresses))
	for i, pc := range addresses {
		suggestions[i] = a.suggestion(pc)
	}
	return suggestions
}

func (a *ImmediateLoadAnalyzer) suggestion(pc uint16) string {
	stats := a.stats[pc]
	load, known := a.loads[pc]
	if !known {
		return fmt.Sprintf("$%04X: immediate load without a source location in the metadata never changed its register (%d executions)", pc, stats.executions)
	}
	flags := "N and Z unchanged too"
	if stats.flagsChanged > 0 {
		flags = fmt.Sprintf("N or Z differed in %d executions: keep the load if they are read", stats.flagsChanged)
	}
	register := strings.TrimPrefix(load.Mnemonic, "LD")
	return fmt.Sprintf("%s: replace %s %s with assert_reg %s, %s (register held the value in all %d executions; %s)", load.location(), load.Mnemonic, load.Operand, register, load.Operand, stats.executions, flags)
}
