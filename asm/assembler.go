package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type Assembler struct {
	config            *Config
	baseDir           string
	symbols           map[string]int    // symbol name -> address
	symbolSegment     map[string]string // symbol name -> segment name
	imports           map[string]bool
	exports           map[string]bool
	segments          map[string]*Segment
	floating          []string // segments not in the config, laid out after DATA in first-use order
	currentSeg        *Segment
	pc                int    // program counter
	lastLabel         string // for local labels
	procDepth         int    // open .proc scopes: their plain labels leave the local label scope alone
	processed         map[string]bool
	assertions        []Assertion         // assertions with their trigger addresses
	flagSetters       []SourceInstruction // every CLC, SEC, CLI and SEI with its source location
	immediateLoads    []SourceInstruction // every LDA, LDX and LDY immediate with its source location
	registerTransfers []SourceInstruction // every TAX, TAY, TXA and TYA with its source location
	immediateCompares []SourceInstruction // every CMP, CPX and CPY immediate with its source location
	branches          []SourceInstruction // every conditional branch with its source location
	files             []string            // list of files to assemble
	inMacro           bool                // tracking if inside a .macro definition
	macroName         string              // upper case name of the macro being defined
	macroBody         []Statement         // statements of the macro being defined
	macros            map[string][]Statement
	expansions        int // macro expansions so far in this pass, numbers their local label scopes
	countdown         *countdownCheck

	scope        []string        // names of the open .proc scopes, outermost first
	defined      map[string]bool // symbols defined so far in this pass, which is what .ifdef and the zero page rule see
	conditions   []condition     // open .ifdef and .ifndef blocks
	inPass2      bool
	aliasSegment map[string]string // the segment of the symbol a constant is defined as, like CIA1_PRB = HARNESS_PRB_SIM

	noCrossProcs []*noCrossProc // procs marked with .align no_cross_page_branch, in source order
	noCrossPhase int
	noCrossIndex int
	noCrossNext  *noCrossProc // the marked proc the next .proc starts
	noCrossOpen  *noCrossProc // the marked proc being assembled
}

type Assertion struct {
	Address        int    `json:"address"`
	MemoryAddr     int    `json:"memory_addr"` // Evaluated address to check
	Type           string `json:"type"`        // "memory", "value", "flag" or "register"
	ExpectedFile   string `json:"expected_file,omitempty"`
	Length         int    `json:"length,omitempty"`
	FileOffset     int    `json:"file_offset,omitempty"`
	ExpectedVal    *int   `json:"expected_value,omitempty"`
	Flag           string `json:"flag,omitempty"`            // for flag assertions: C, Z, I, D, V or N
	Register       string `json:"register,omitempty"`        // for register assertions: A, X or Y
	SourceRegister string `json:"source_register,omitempty"` // for register assertions without a value: the register holding the same value
	CondSymbol     string `json:"cond_symbol,omitempty"`
	CondValue      *int   `json:"cond_value,omitempty"`
}

type SourceInstruction struct {
	Address  int    `json:"address"`
	File     string `json:"file"`
	Line     int    `json:"line"`
	Mnemonic string `json:"mnemonic"`
	Operand  string `json:"operand,omitempty"`
}

type Segment struct {
	Name       string
	Data       []byte
	Start      int // resolved start address
	Pass1PC    int // PC tracking during pass1 (independent of Data.len)
	Pass1Start int // Start address used during pass1 (for size calculation)
	Alignment  int // Required alignment for this segment (0 = no requirement)
}

func NewAssembler(config *Config, baseDir string) *Assembler {
	asm := &Assembler{
		config:        config,
		baseDir:       baseDir,
		symbols:       make(map[string]int),
		symbolSegment: make(map[string]string),
		imports:       make(map[string]bool),
		exports:       make(map[string]bool),
		segments:      make(map[string]*Segment),
		processed:     make(map[string]bool),
	}

	// Create segments from config
	for name := range config.Segments {
		asm.segments[name] = &Segment{
			Name: name,
			Data: []byte{},
		}
	}

	// Default to CODE segment
	asm.currentSeg = asm.segments["CODE"]

	return asm
}

func (a *Assembler) AssembleFile(path string) error {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return err
	}

	data, err := os.ReadFile(absPath)
	if err != nil {
		return err
	}

	// Two-pass assembly
	// Pass 1: Build symbol table and calculate addresses. Procs marked with
	// .align no_cross_page_branch need their branches known to be placed, so
	// pass 1 runs once to measure them and again to pad.
	a.startNoCrossPass(noCrossMeasure)
	if err := a.runPass1(absPath, data); err != nil {
		return fmt.Errorf("pass 1: %w", err)
	}
	if len(a.noCrossProcs) > 0 {
		if err := a.resolveNoCrossBranches(); err != nil {
			return fmt.Errorf("pass 1: %w", err)
		}
		a.startNoCrossPass(noCrossPlace)
		if err := a.runPass1(absPath, data); err != nil {
			return fmt.Errorf("pass 1: %w", err)
		}
	}
	a.startNoCrossPass(noCrossPlace)

	// After pass1, resolve final addresses based on actual segment sizes
	if err := a.resolveSegmentAddresses(); err != nil {
		return err
	}

	// Update symbol addresses to reflect new segment starts
	a.updateSymbolAddresses()

	// Reset PC for pass 2
	if a.currentSeg != nil {
		a.pc = a.currentSeg.Start
	}
	a.lastLabel = ""
	a.procDepth = 0
	a.resetScopes()
	a.inPass2 = true
	a.inMacro = false // Reset macro state for pass 2
	a.expansions = 0
	a.countdown = newCountdownCheck()

	// Reset processed map for pass 2 so we process all files again
	a.processed = make(map[string]bool)

	// Pass 2: Generate code
	if err := a.pass2WithIncludes(absPath, data); err != nil {
		return fmt.Errorf("pass 2: %w", err)
	}

	return nil
}

// runPass1 runs pass 1 from a clean state
func (a *Assembler) runPass1(path string, data []byte) error {
	a.inMacro = false
	a.macros = make(map[string][]Statement)
	a.expansions = 0
	a.lastLabel = ""
	a.procDepth = 0
	a.resetScopes()
	a.inPass2 = false
	a.processed = make(map[string]bool)
	a.symbols = make(map[string]int)
	a.symbolSegment = make(map[string]string)
	a.aliasSegment = make(map[string]string)
	a.currentSeg = a.segments["CODE"]
	a.initSegmentAddresses()
	if a.currentSeg != nil {
		a.pc = a.currentSeg.Pass1PC
	}
	return a.pass1WithIncludes(path, data)
}

// pass1WithIncludes handles .include directives inline
func (a *Assembler) pass1WithIncludes(path string, data []byte) error {
	// Check if already processed (prevent circular includes)
	absPath, _ := filepath.Abs(path)
	if a.processed[absPath] {
		return nil
	}
	a.processed[absPath] = true

	return a.pass1(path, data)
}

// pass2WithIncludes handles .include directives inline
func (a *Assembler) pass2WithIncludes(path string, data []byte) error {
	// Check if already processed (prevent duplicate code emission)
	absPath, _ := filepath.Abs(path)
	if a.processed[absPath] {
		return nil
	}
	a.processed[absPath] = true

	return a.pass2(path, data)
}

// initSegmentAddresses sets initial addresses for pass1 (before sizes are known)
func (a *Assembler) initSegmentAddresses() {
	for name, seg := range a.segments {
		cfg, ok := a.config.Segments[name]
		if !ok {
			continue
		}
		mem, ok := a.config.Memory[cfg.Load]
		if !ok {
			continue
		}
		seg.Start = int(mem.Start)
		// For pass1, each segment tracks its own size independently starting from 0
		seg.Pass1PC = 0
		seg.Pass1Start = 0
		if name == "CODE" {
			seg.Pass1PC = int(mem.Start)
			seg.Pass1Start = int(mem.Start)
		}
		seg.Alignment = 0 // No alignment requirement yet
	}
}

// resolveSegmentAddresses calculates final addresses after pass1 (sizes known)
// Segments in CODE's memory region are laid out sequentially; one that no
// longer fits spills into the next file-backed region above (skipping any gap
// between the regions). Other segments are laid out within their own region.
// Respects alignment requirements from .align directives
func (a *Assembler) resolveSegmentAddresses() error {
	chain := a.spillChain()
	chainIndex := 0
	chainOffset := 0
	if len(chain) > 0 {
		chainOffset = int(a.config.Memory[chain[0]].Start)
	}
	otherOffsets := make(map[string]int)
	var pooled []string

	for _, name := range a.layoutOrder() {
		seg, ok := a.segments[name]
		if !ok {
			continue
		}
		cfg, ok := a.config.Segments[name]
		if !ok {
			continue
		}
		_, ok = a.config.Memory[cfg.Load]
		if !ok {
			continue
		}

		size := seg.Pass1PC - seg.Pass1Start

		if len(chain) > 0 && cfg.Load == chain[0] {
			for {
				region := a.config.Memory[chain[chainIndex]]
				start := alignUp(chainOffset, lcm(cfg.Align, seg.Alignment))
				if start+size <= int(region.Start)+int(region.Size) {
					seg.Start = start
					chainOffset = start + size
					break
				}
				if chainIndex+1 == len(chain) {
					return fmt.Errorf("memory region %s overflows by %d bytes (segment %s ends at $%04X, limit $%04X)",
						chain[chainIndex], start+size-int(region.Start)-int(region.Size), name, start+size, int(region.Start)+int(region.Size))
				}
				chainIndex++
				chainOffset = int(a.config.Memory[chain[chainIndex]].Start)
			}
			continue
		}

		if len(cfg.Pool) > 0 {
			pooled = append(pooled, name)
			continue
		}

		offset, ok := otherOffsets[cfg.Load]
		if !ok {
			offset = int(a.config.Memory[cfg.Load].Start)
		}
		start := alignUp(offset, lcm(cfg.Align, seg.Alignment))
		limit := int(a.config.Memory[cfg.Load].Start) + int(a.config.Memory[cfg.Load].Size)
		if start+size > limit {
			return fmt.Errorf("memory region %s overflows by %d bytes (segment %s ends at $%04X, limit $%04X)",
				cfg.Load, start+size-limit, name, start+size, limit)
		}
		seg.Start = start
		otherOffsets[cfg.Load] = start + size
	}
	if len(chain) > 0 && chainIndex == 0 {
		otherOffsets[chain[0]] = chainOffset
	}
	return a.placePooledSegments(pooled, otherOffsets)
}

// placePooledSegments puts the segments that may go into any of several regions into the gaps the other segments
// leave: the largest first, each into the first region of its pool it fits (first fit decreasing)
func (a *Assembler) placePooledSegments(pooled []string, offsets map[string]int) error {
	size := func(name string) int { return a.segments[name].Pass1PC - a.segments[name].Pass1Start }
	sort.SliceStable(pooled, func(i, j int) bool { return size(pooled[i]) > size(pooled[j]) })
	var unplaced []string
	unplacedBytes := 0
	for _, name := range pooled {
		seg, cfg := a.segments[name], a.config.Segments[name]
		placed := false
		for _, regionName := range cfg.Pool {
			region := a.config.Memory[regionName]
			offset, ok := offsets[regionName]
			if !ok {
				offset = int(region.Start)
			}
			start := alignUp(offset, lcm(cfg.Align, seg.Alignment))
			if start+size(name) <= int(region.Start)+int(region.Size) {
				seg.Start = start
				offsets[regionName] = start + size(name)
				placed = true
				break
			}
		}
		if !placed {
			unplaced = append(unplaced, fmt.Sprintf("%s (%d bytes)", name, size(name)))
			unplacedBytes += size(name)
		}
	}
	if len(unplaced) > 0 {
		var gaps []string
		for _, regionName := range a.config.Segments[pooled[0]].Pool {
			region := a.config.Memory[regionName]
			offset, ok := offsets[regionName]
			if !ok {
				offset = int(region.Start)
			}
			gaps = append(gaps, fmt.Sprintf("%s %d", regionName, int(region.Start)+int(region.Size)-offset))
		}
		return fmt.Errorf("the pooled regions have no room for %d bytes: %s (bytes left in %s)", unplacedBytes, strings.Join(unplaced, ", "), strings.Join(gaps, ", "))
	}
	return nil
}

// spillChain lists CODE's memory region followed by the file-backed regions
// above it, in address order
func (a *Assembler) spillChain() []string {
	codeRegion := a.config.Segments["CODE"].Load
	code, ok := a.config.Memory[codeRegion]
	if !ok {
		return nil
	}
	var above []string
	for name, mem := range a.config.Memory {
		if name != codeRegion && mem.File && mem.Start > code.Start {
			above = append(above, name)
		}
	}
	sort.Slice(above, func(i, j int) bool {
		return a.config.Memory[above[i]].Start < a.config.Memory[above[j]].Start
	})
	return append([]string{codeRegion}, above...)
}

func lcm(a, b int) int {
	if a <= 0 {
		return b
	}
	if b <= 0 {
		return a
	}
	x, y := a, b
	for y != 0 {
		x, y = y, x%y
	}
	return a / x * b
}

func alignUp(offset, align int) int {
	if align <= 0 {
		return offset
	}
	return offset + (align-offset%align)%align
}

// declareFloatingSegment registers a segment the config doesn't list by name: one matching a `PREFIX*` entry gets that
// entry's config, any other is floating. A floating segment is
// placed in CODE's memory region, so its address follows from the sizes of the
// segments before it.
func (a *Assembler) declareFloatingSegment(name string) {
	if _, ok := a.segments[name]; ok {
		return
	}
	if patternConfig, matched := a.config.matchPattern(name); matched {
		a.config.Segments[name] = patternConfig
		a.segments[name] = &Segment{Name: name, Data: []byte{}}
		a.segments[name].Start = int(a.config.Memory[patternConfig.Load].Start)
		return
	}
	codeConfig := a.config.Segments["CODE"]
	a.config.Segments[name] = SegmentConfig{Load: codeConfig.Load, Type: "ro"}
	a.segments[name] = &Segment{Name: name, Data: []byte{}}
	if mem, ok := a.config.Memory[codeConfig.Load]; ok {
		a.segments[name].Start = int(mem.Start)
	}
	a.floating = append(a.floating, name)
}

// layoutOrder lists the segments in address order: the built-in ones, with
// floating segments between DATA and BSS
func (a *Assembler) layoutOrder() []string {
	order := []string{"ZEROPAGE", "LOADADDR", "CODE", "RODATA", "DATA"}
	order = append(order, a.floating...)
	order = append(order, a.configuredSegments(order)...)
	return append(order, "BSS")
}

// configuredSegments lists the used segments the config defines beyond the built-in
// ones, by the address of their region and then by name (the order of the file); each is laid out within its own region
func (a *Assembler) configuredSegments(laidOut []string) []string {
	placed := map[string]bool{"BSS": true}
	for _, name := range laidOut {
		placed[name] = true
	}
	var names []string
	for name := range a.segments {
		if _, configured := a.config.Segments[name]; configured && !placed[name] {
			names = append(names, name)
		}
	}
	sort.Slice(names, func(i, j int) bool {
		startI := a.config.Memory[a.config.Segments[names[i]].Load].Start
		startJ := a.config.Memory[a.config.Segments[names[j]].Load].Start
		if startI != startJ {
			return startI < startJ
		}
		return names[i] < names[j]
	})
	return names
}

// updateSymbolAddresses adjusts symbol addresses after segment relocation
func (a *Assembler) updateSymbolAddresses() {
	// For each symbol, use its tracked segment to adjust its address
	for name, addr := range a.symbols {
		segName, ok := a.symbolSegment[name]
		if !ok {
			// Symbol has no segment tracking (e.g., constants), skip
			continue
		}

		seg, ok := a.segments[segName]
		if !ok {
			continue
		}

		// Calculate offset within segment
		offset := addr - seg.Pass1Start
		// Update to new segment start + offset
		a.symbols[name] = seg.Start + offset
	}
}

// defineSymbol registers a label, proc or constant of pass 1, in which every symbol starts out undefined, and
// fails when the name is taken: a second definition would silently replace the first
func (a *Assembler) defineSymbol(name string, value int) error {
	if previous, taken := a.symbols[name]; taken {
		return fmt.Errorf("symbol %s is defined twice (first as $%04X, again as $%04X)", name, previous, value)
	}
	a.symbols[name] = value
	return nil
}

func (a *Assembler) pass1(path string, data []byte) error {
	lexer := NewLexer(strings.NewReader(string(data)))
	parser := NewParser(lexer)
	return a.pass1Statements(path, parser.NextStatement)
}

func (a *Assembler) pass1Statements(path string, next func() (Statement, error)) error {
	for {
		stmt, err := next()
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		if stmt == nil {
			break
		}

		// Track current file for better error messages
		_ = path

		if !a.inMacro {
			skipped, err := a.conditional(stmt)
			if err != nil {
				return err
			}
			if skipped {
				continue
			}
		}

		// Check if we're inside a macro definition
		if a.inMacro {
			// Only allow .endmacro inside macro definitions
			if dir, ok := stmt.(*DirectiveStmt); ok && dir.Name == ".endmacro" {
				a.inMacro = false
				a.macros[a.macroName] = a.macroBody
				continue
			}
			a.macroBody = append(a.macroBody, stmt)
			continue
		}

		if inst, ok := stmt.(*InstructionStmt); ok && inst.AddressMode == Implied {
			if body, isMacro := a.macros[inst.Mnemonic]; isMacro {
				if err := a.expandMacro(inst.Mnemonic, body, func(next func() (Statement, error)) error {
					return a.pass1Statements(path, next)
				}); err != nil {
					return err
				}
				continue
			}
		}

		switch s := stmt.(type) {
		case *LabelStmt:
			// Register label with current PC
			label, err := a.labelName(s.Name)
			if err != nil {
				return err
			}
			if err := a.defineSymbol(label, a.pc); err != nil {
				return err
			}
			a.defined[label] = true
			// Track which segment this symbol belongs to
			if a.currentSeg != nil {
				a.symbolSegment[label] = a.currentSeg.Name
			}

		case *DirectiveStmt:
			switch s.Name {
			case ".include":
				// Process include inline during pass 1
				if len(s.Args) > 0 {
					includePath := s.Args[0]
					if !filepath.IsAbs(includePath) {
						includePath = filepath.Join(a.baseDir, includePath)
					}
					includeData, err := os.ReadFile(includePath)
					if err != nil {
						return fmt.Errorf("reading include %s: %w", includePath, err)
					}
					if err := a.pass1WithIncludes(includePath, includeData); err != nil {
						return err
					}
				}
			case ".import":
				a.imports[s.Args[0]] = true
			case ".export":
				a.exports[s.Args[0]] = true
			case ".segment":
				segName := s.Args[0]
				a.declareFloatingSegment(segName)
				if seg, ok := a.segments[segName]; ok {
					// Save current segment's PC
					if a.currentSeg != nil {
						a.currentSeg.Pass1PC = a.pc
					}
					// Switch to new segment and restore its PC
					a.currentSeg = seg
					a.pc = seg.Pass1PC
				}
			case ".byte":
				a.pc += len(s.Args)
			case ".word":
				a.pc += len(s.Args) * 2
			case ".res", ".resb":
				// Reserve bytes - first arg is count
				if len(s.Args) > 0 {
					count, err := a.evalExpr(s.Args[0])
					if err != nil {
						return fmt.Errorf("evaluating .res count: %w", err)
					}
					a.pc += count
				}
			case ".align":
				if len(s.Args) > 0 && s.Args[0] == noCrossDirective {
					if err := a.noCrossAlignPass1(); err != nil {
						return err
					}
					break
				}
				// Add padding to align PC within segment
				if len(s.Args) > 0 {
					alignment, err := a.evalExpr(s.Args[0])
					if err != nil {
						return fmt.Errorf("evaluating .align value: %w", err)
					}
					if alignment <= 0 {
						return fmt.Errorf(".align value must be positive, got %d", alignment)
					}
					// Calculate padding needed: (alignment - (pc % alignment)) % alignment
					padding := (alignment - (a.pc % alignment)) % alignment
					a.pc += padding
					if a.currentSeg != nil && a.currentSeg.Pass1Start == 0 {
						a.currentSeg.Alignment = lcm(a.currentSeg.Alignment, alignment)
					}
				}
			case ".proc":
				// .proc creates a label and sets scope for local labels
				if len(s.Args) > 0 {
					procName := a.qualify(s.Args[0])
					if err := a.defineSymbol(procName, a.pc); err != nil {
						return err
					}
					a.defined[procName] = true
					a.lastLabel = procName
					a.scope = append(a.scope, s.Args[0])
					a.procDepth++
					if err := a.noCrossProcStart(a.pc); err != nil {
						return err
					}
					// Track segment
					if a.currentSeg != nil {
						a.symbolSegment[procName] = a.currentSeg.Name
					}
				}
			case ".endproc":
				a.noCrossProcEnd()
				a.procDepth--
				a.scope = a.scope[:len(a.scope)-1]
			case ".macro":
				a.inMacro = true
				a.macroName = strings.ToUpper(s.Args[0])
				a.macroBody = nil
			case ".endmacro":
				// Should be handled by inMacro check above
				return fmt.Errorf(".endmacro without matching .macro")
			default:
				return fmt.Errorf("unknown directive %s (missing implementation?)", s.Name)
			}

		case *ConstStmt:
			// Register constant
			val, err := a.evalExpr(s.Value)
			if err != nil {
				return err
			}
			if err := a.defineSymbol(a.qualify(s.Name), val); err != nil {
				return err
			}
			a.defined[a.qualify(s.Name)] = true
			a.recordAlias(a.qualify(s.Name), s.Value)

		case *InstructionStmt:
			// Estimate instruction size
			size, err := a.instructionSize(s)
			if err != nil {
				return err
			}
			a.noCrossRecordBranch(s)
			a.pc += size

		case *AssertStmt, *AssertFlagStmt, *AssertRegisterStmt:
			// Assertions don't generate code, just note them
			// We'll record them in pass2 with resolved PC
		}
	}

	// Save final PC for current segment
	if a.currentSeg != nil {
		a.currentSeg.Pass1PC = a.pc
	}

	return nil
}

func (a *Assembler) pass2(path string, data []byte) error {
	lexer := NewLexer(strings.NewReader(string(data)))
	parser := NewParser(lexer)
	return a.pass2Statements(path, parser.NextStatement)
}

func (a *Assembler) pass2Statements(path string, next func() (Statement, error)) error {
	for {
		stmt, err := next()
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		if stmt == nil {
			break
		}

		if !a.inMacro {
			skipped, err := a.conditional(stmt)
			if err != nil {
				return err
			}
			if skipped {
				continue
			}
		}

		// Check if we're inside a macro definition
		if a.inMacro {
			// Only allow .endmacro inside macro definitions
			if dir, ok := stmt.(*DirectiveStmt); ok && dir.Name == ".endmacro" {
				a.inMacro = false
				a.macros[a.macroName] = a.macroBody
				continue
			}
			a.macroBody = append(a.macroBody, stmt)
			continue
		}

		if inst, ok := stmt.(*InstructionStmt); ok && inst.AddressMode == Implied {
			if body, isMacro := a.macros[inst.Mnemonic]; isMacro {
				if err := a.expandMacro(inst.Mnemonic, body, func(next func() (Statement, error)) error {
					return a.pass2Statements(path, next)
				}); err != nil {
					return err
				}
				continue
			}
		}

		switch s := stmt.(type) {
		case *LabelStmt:
			label, err := a.labelName(s.Name)
			if err != nil {
				return err
			}
			a.defined[label] = true
			a.countdown.label(label)
			if a.currentSeg != nil && a.emitsBytes(a.currentSeg.Name) {
				here := a.currentSeg.Start + len(a.currentSeg.Data)
				if placed, known := a.symbols[label]; known && placed != here {
					return fmt.Errorf("label %s moved from $%04X to $%04X between the passes: an instruction got shorter, probably a zero page symbol that is defined further down", label, placed, here)
				}
			}
			// Labels don't emit code

		case *DirectiveStmt:
			switch s.Name {
			case ".include":
				// Process include inline during pass 2
				if len(s.Args) > 0 {
					includePath := s.Args[0]
					if !filepath.IsAbs(includePath) {
						includePath = filepath.Join(a.baseDir, includePath)
					}
					includeData, err := os.ReadFile(includePath)
					if err != nil {
						return fmt.Errorf("reading include %s: %w", includePath, err)
					}
					if err := a.pass2WithIncludes(includePath, includeData); err != nil {
						return err
					}
				}

			case ".segment":
				segName := s.Args[0]
				if seg, ok := a.segments[segName]; ok {
					a.currentSeg = seg
					// Set PC to current position in this segment
					a.pc = seg.Start + len(seg.Data)
				}

			case ".byte":
				for _, arg := range s.Args {
					val, err := a.evalExpr(arg)
					if err != nil {
						return err
					}
					a.emitByte(uint8(val))
				}

			case ".word":
				for _, arg := range s.Args {
					val, err := a.evalExpr(arg)
					if err != nil {
						return err
					}
					a.emitWord(uint16(val))
				}

			case ".res", ".resb":
				// Reserve bytes - emit zeros for initialized segments (CODE, DATA, RODATA)
				// Skip emission for uninitialized segments (BSS, ZEROPAGE)
				if len(s.Args) > 0 {
					count, err := a.evalExpr(s.Args[0])
					if err != nil {
						return fmt.Errorf("evaluating .res count: %w", err)
					}

					// Check if current segment is uninitialized (BSS or ZEROPAGE)
					segCfg, ok := a.config.Segments[a.currentSeg.Name]
					isUninit := ok && (segCfg.Type == "bss" || segCfg.Type == "zp")

					if !isUninit {
						// Emit zeros for initialized segments (matches ca65 behavior)
						fillValue := uint8(0)
						if len(s.Args) > 1 {
							val, err := a.evalExpr(s.Args[1])
							if err != nil {
								return fmt.Errorf("evaluating .res fill value: %w", err)
							}
							fillValue = uint8(val)
						}
						for i := 0; i < count; i++ {
							a.emitByte(fillValue)
						}
					}
					// For uninit segments, don't emit (space reserved in pass1)
				}

			case ".align":
				if len(s.Args) > 0 && s.Args[0] == noCrossDirective {
					a.noCrossAlignPass2()
					break
				}
				// Emit padding bytes to align to boundary (only for initialized segments)
				if len(s.Args) > 0 {
					alignment, err := a.evalExpr(s.Args[0])
					if err != nil {
						return fmt.Errorf("evaluating .align value: %w", err)
					}
					if alignment <= 0 {
						return fmt.Errorf(".align value must be positive, got %d", alignment)
					}

					// Check if current segment is uninitialized (BSS or ZEROPAGE)
					segCfg, ok := a.config.Segments[a.currentSeg.Name]
					isUninit := ok && (segCfg.Type == "bss" || segCfg.Type == "zp")

					if !isUninit {
						// Only emit padding for initialized segments
						currentPos := a.currentSeg.Start + len(a.currentSeg.Data)
						padding := (alignment - (currentPos % alignment)) % alignment
						for i := 0; i < padding; i++ {
							a.emitByte(0)
						}
						a.pc += padding
					}
					// For uninit segments, alignment is handled in pass1/segment layout
				}

			case ".proc":
				// .proc creates a label and sets scope for local labels
				if len(s.Args) > 0 {
					procName := a.qualify(s.Args[0])
					a.defined[procName] = true
					a.lastLabel = procName
					a.scope = append(a.scope, s.Args[0])
					a.procDepth++
					if err := a.noCrossProcStart(a.currentSeg.Start + len(a.currentSeg.Data)); err != nil {
						return err
					}
				}
			case ".endproc":
				a.noCrossProcEnd()
				a.procDepth--
				a.scope = a.scope[:len(a.scope)-1]
			case ".import", ".export":
				// Already processed in pass1, ignore in pass2
			case ".macro":
				a.inMacro = true
				a.macroName = strings.ToUpper(s.Args[0])
				a.macroBody = nil
			case ".endmacro":
				// Should be handled by inMacro check above
				return fmt.Errorf(".endmacro without matching .macro")
			default:
				return fmt.Errorf("unknown directive %s (missing implementation?)", s.Name)
			}

		case *ConstStmt:
			// Re-evaluate in pass 2 so that constants referencing labels get the
			// final relocated address, not the pass-1 segment-relative value.
			val, err := a.evalExpr(s.Value)
			if err != nil {
				return err
			}
			a.symbols[a.qualify(s.Name)] = val
			a.defined[a.qualify(s.Name)] = true

		case *InstructionStmt:
			if err := a.checkNoCrossBranch(s); err != nil {
				return err
			}
			target := s.Operand
			if strings.HasPrefix(target, "@") {
				target = a.lastLabel + target
			} else if qualified, ok := a.resolveSymbol(target); ok {
				target = qualified
			}
			if err := a.countdown.instruction(s, target, a.evalExpr); err != nil {
				return err
			}
			if s.Mnemonic == "CLC" || s.Mnemonic == "SEC" || s.Mnemonic == "SEI" || s.Mnemonic == "CLI" {
				a.flagSetters = append(a.flagSetters, a.sourceInstruction(path, s))
			}
			if s.AddressMode == Immediate && (s.Mnemonic == "CMP" || s.Mnemonic == "CPX" || s.Mnemonic == "CPY") {
				a.immediateCompares = append(a.immediateCompares, a.sourceInstruction(path, s))
			}
			if isConditionalBranch(s.Mnemonic) {
				a.branches = append(a.branches, a.sourceInstruction(path, s))
			}
			if s.Mnemonic == "TAX" || s.Mnemonic == "TAY" || s.Mnemonic == "TXA" || s.Mnemonic == "TYA" {
				a.registerTransfers = append(a.registerTransfers, a.sourceInstruction(path, s))
			}
			if s.AddressMode == Immediate && (s.Mnemonic == "LDA" || s.Mnemonic == "LDX" || s.Mnemonic == "LDY") {
				a.immediateLoads = append(a.immediateLoads, a.sourceInstruction(path, s))
			}
			if err := a.emitInstruction(s); err != nil {
				return err
			}

		case *AssertStmt:
			// Record assertion at current PC
			// The assertion will fire BEFORE the next instruction executes
			currentPC := a.currentSeg.Start + len(a.currentSeg.Data)

			// Evaluate symbol expression to get memory address
			memoryAddr, err := a.evalExpr(s.SymbolExpr)
			if err != nil {
				return fmt.Errorf("evaluating assertion symbol expression %s: %w", s.SymbolExpr, err)
			}

			assertion := Assertion{
				Address:    currentPC,
				MemoryAddr: memoryAddr,
				CondSymbol: s.CondSymbol,
				CondValue:  s.CondValue,
			}

			if s.ExpectedFile != "" {
				// Memory assertion
				assertion.Type = "memory"
				assertion.ExpectedFile = s.ExpectedFile
				assertion.Length = s.Length
				assertion.FileOffset = s.FileOffset
			} else {
				// Value assertion
				assertion.Type = "value"
				assertion.ExpectedVal = s.ExpectedVal
			}

			a.assertions = append(a.assertions, assertion)

		case *AssertFlagStmt:
			currentPC := a.currentSeg.Start + len(a.currentSeg.Data)
			value := s.Value
			a.assertions = append(a.assertions, Assertion{Address: currentPC, Type: "flag", Flag: s.Flag, ExpectedVal: &value})

		case *AssertRegisterStmt:
			currentPC := a.currentSeg.Start + len(a.currentSeg.Data)
			if s.SourceRegister != "" {
				a.assertions = append(a.assertions, Assertion{Address: currentPC, Type: "register", Register: s.Register, SourceRegister: s.SourceRegister})
				continue
			}
			value, err := a.evalImmediate(s.Operand)
			if err != nil {
				return fmt.Errorf("assert_reg %s: %w", s.Register, err)
			}
			a.assertions = append(a.assertions, Assertion{Address: currentPC, Type: "register", Register: s.Register, ExpectedVal: &value})
		}
	}

	return nil
}

func isConditionalBranch(mnemonic string) bool {
	switch mnemonic {
	case "BCC", "BCS", "BEQ", "BMI", "BNE", "BPL", "BVC", "BVS":
		return true
	}
	return false
}

func (a *Assembler) evalImmediate(operand string) (int, error) {
	expr := operand
	if !strings.HasPrefix(expr, "#<") && !strings.HasPrefix(expr, "#>") {
		expr = strings.TrimPrefix(expr, "#")
	}
	value, err := a.evalExpr(expr)
	if err != nil {
		return 0, err
	}
	if value < 0 || value > 0xFF {
		return 0, fmt.Errorf("%s does not fit in a byte", operand)
	}
	return value, nil
}

func (a *Assembler) sourceInstruction(path string, inst *InstructionStmt) SourceInstruction {
	return SourceInstruction{
		Address:  a.currentSeg.Start + len(a.currentSeg.Data),
		File:     path,
		Line:     inst.Line,
		Mnemonic: inst.Mnemonic,
		Operand:  inst.Operand,
	}
}

// expandMacro runs the macro body through the current pass. Its local labels
// get a scope of their own per expansion.
func (a *Assembler) expandMacro(name string, body []Statement, run func(func() (Statement, error)) error) error {
	outerLabel := a.lastLabel
	a.expansions++
	a.lastLabel = fmt.Sprintf("%s#%d", name, a.expansions)
	index := 0
	next := func() (Statement, error) {
		if index == len(body) {
			return nil, nil
		}
		index++
		return body[index-1], nil
	}
	err := run(next)
	a.lastLabel = outerLabel
	return err
}

func (a *Assembler) emitByte(b uint8) {
	a.currentSeg.Data = append(a.currentSeg.Data, b)
}

func (a *Assembler) emitWord(w uint16) {
	a.emitByte(uint8(w))
	a.emitByte(uint8(w >> 8))
}

func (a *Assembler) evalExpr(expr string) (int, error) {
	expr = strings.TrimSpace(expr)

	// Handle #< and #> operators (low/high byte) — immediate mode: "#<SYMBOL"
	if strings.HasPrefix(expr, "#<") {
		val, err := a.evalByteOperand(expr, expr[2:])
		if err != nil {
			return 0, err
		}
		return val & 0xFF, nil
	}
	if strings.HasPrefix(expr, "#>") {
		val, err := a.evalByteOperand(expr, expr[2:])
		if err != nil {
			return 0, err
		}
		return (val >> 8) & 0xFF, nil
	}
	// Handle bare < and > operators (low/high byte) — used in .byte directives
	if strings.HasPrefix(expr, "<") {
		val, err := a.evalByteOperand(expr, expr[1:])
		if err != nil {
			return 0, err
		}
		return val & 0xFF, nil
	}
	if strings.HasPrefix(expr, ">") {
		val, err := a.evalByteOperand(expr, expr[1:])
		if err != nil {
			return 0, err
		}
		return (val >> 8) & 0xFF, nil
	}

	// Remove parentheses
	if strings.HasPrefix(expr, "(") && strings.HasSuffix(expr, ")") {
		return a.evalExpr(expr[1 : len(expr)-1])
	}

	// Handle addition (lowest precedence)
	if idx := strings.LastIndex(expr, "+"); idx > 0 {
		left, err := a.evalExpr(strings.TrimSpace(expr[:idx]))
		if err != nil {
			return 0, err
		}
		right, err := a.evalExpr(strings.TrimSpace(expr[idx+1:]))
		if err != nil {
			return 0, err
		}
		return left + right, nil
	}

	// Handle subtraction (but not negative numbers at the start)
	if idx := strings.LastIndex(expr, "-"); idx > 0 {
		left, err := a.evalExpr(strings.TrimSpace(expr[:idx]))
		if err != nil {
			return 0, err
		}
		right, err := a.evalExpr(strings.TrimSpace(expr[idx+1:]))
		if err != nil {
			return 0, err
		}
		return left - right, nil
	}

	// Handle multiplication (higher precedence)
	if idx := strings.Index(expr, "*"); idx > 0 {
		left, err := a.evalExpr(strings.TrimSpace(expr[:idx]))
		if err != nil {
			return 0, err
		}
		right, err := a.evalExpr(strings.TrimSpace(expr[idx+1:]))
		if err != nil {
			return 0, err
		}
		return left * right, nil
	}

	// Handle division
	if idx := strings.Index(expr, "/"); idx > 0 {
		left, err := a.evalExpr(strings.TrimSpace(expr[:idx]))
		if err != nil {
			return 0, err
		}
		right, err := a.evalExpr(strings.TrimSpace(expr[idx+1:]))
		if err != nil {
			return 0, err
		}
		if right == 0 {
			return 0, fmt.Errorf("division by zero")
		}
		return left / right, nil
	}

	// Check for hex/decimal number
	if strings.HasPrefix(expr, "$") || (len(expr) > 0 && expr[0] >= '0' && expr[0] <= '9') {
		return ParseNumber(expr)
	}

	// Resolve local labels
	symbol := expr
	if strings.HasPrefix(symbol, "@") {
		if a.lastLabel == "" {
			return 0, fmt.Errorf("local label %s without preceding global label", symbol)
		}
		symbol = a.lastLabel + symbol
	}

	if symbol == "*" {
		return a.programCounter(), nil
	}

	if qualified, ok := a.resolveSymbol(symbol); ok {
		return a.symbols[qualified], nil
	}

	return 0, fmt.Errorf("undefined symbol or expression: %s", expr)
}

type condition struct {
	active       bool
	parentActive bool
	taken        bool
}

func (a *Assembler) conditional(stmt Statement) (bool, error) {
	directive, isDirective := stmt.(*DirectiveStmt)
	if !isDirective {
		return !a.conditionsActive(), nil
	}
	switch directive.Name {
	case ".ifdef", ".ifndef":
		if len(directive.Args) != 1 {
			return false, fmt.Errorf("%s takes one symbol", directive.Name)
		}
		holds := a.isDefined(directive.Args[0]) == (directive.Name == ".ifdef")
		parentActive := a.conditionsActive()
		a.conditions = append(a.conditions, condition{active: parentActive && holds, parentActive: parentActive, taken: holds})
		return true, nil
	case ".else":
		if len(a.conditions) == 0 {
			return false, fmt.Errorf(".else without .ifdef or .ifndef")
		}
		top := &a.conditions[len(a.conditions)-1]
		top.active = top.parentActive && !top.taken
		top.taken = true
		return true, nil
	case ".endif":
		if len(a.conditions) == 0 {
			return false, fmt.Errorf(".endif without .ifdef or .ifndef")
		}
		a.conditions = a.conditions[:len(a.conditions)-1]
		return true, nil
	}
	return !a.conditionsActive(), nil
}

func (a *Assembler) conditionsActive() bool {
	return len(a.conditions) == 0 || a.conditions[len(a.conditions)-1].active
}

func (a *Assembler) isDefined(name string) bool {
	for depth := len(a.scope); depth >= 0; depth-- {
		candidate := name
		if depth > 0 {
			candidate = strings.Join(a.scope[:depth], "::") + "::" + name
		}
		if a.defined[candidate] {
			return true
		}
	}
	return false
}

func (a *Assembler) recordAlias(name, expression string) {
	if segment, aliases := a.segmentOfFirstSymbol(expression); aliases {
		a.aliasSegment[name] = segment
	}
}

func (a *Assembler) segmentOfFirstSymbol(expression string) (string, bool) {
	name := strings.TrimLeft(strings.TrimSpace(expression), "#<> (")
	if end := strings.IndexAny(name, "+-*/) "); end >= 0 {
		name = name[:end]
	}
	qualified, known := a.resolveSymbol(name)
	if !known {
		return "", false
	}
	if segment, ok := a.symbolSegment[qualified]; ok {
		return segment, true
	}
	segment, ok := a.aliasSegment[qualified]
	return segment, ok
}

func (a *Assembler) programCounter() int {
	if a.inPass2 {
		return a.currentSeg.Start + len(a.currentSeg.Data)
	}
	return a.pc
}

func (a *Assembler) resetScopes() {
	a.scope = nil
	a.defined = make(map[string]bool)
	a.conditions = nil
}

func (a *Assembler) qualify(name string) string {
	if len(a.scope) == 0 {
		return name
	}
	return strings.Join(a.scope, "::") + "::" + name
}

func (a *Assembler) labelName(name string) (string, error) {
	if strings.HasPrefix(name, "@") {
		if a.lastLabel == "" {
			return "", fmt.Errorf("local label %s without preceding global label", name)
		}
		return a.lastLabel + name, nil
	}
	label := a.qualify(name)
	a.lastLabel = label
	return label, nil
}

func (a *Assembler) resolveSymbol(name string) (string, bool) {
	for depth := len(a.scope); depth >= 0; depth-- {
		candidate := name
		if depth > 0 {
			candidate = strings.Join(a.scope[:depth], "::") + "::" + name
		}
		if _, ok := a.symbols[candidate]; ok {
			return candidate, true
		}
	}
	return "", false
}

// emitsBytes tells whether the segment's bytes end up in Data, which the segments of reserved
// memory (zero page, BSS) do not
func (a *Assembler) emitsBytes(name string) bool {
	if name == "ZEROPAGE" || name == "BSS" {
		return false
	}
	cfg, configured := a.config.Segments[name]
	return !configured || (cfg.Type != "bss" && cfg.Type != "zp")
}

func (a *Assembler) WritePRG(path string) error {
	// Find the load address (typically from LOADADDR segment or first CODE byte)
	loadAddr := uint16(0x0801)
	if loadSeg, ok := a.segments["LOADADDR"]; ok && len(loadSeg.Data) >= 2 {
		loadAddr = uint16(loadSeg.Data[0]) | uint16(loadSeg.Data[1])<<8
	}

	// PRG header (load address)
	image := []byte{uint8(loadAddr), uint8(loadAddr >> 8)}

	// Write segments in address order, zero-filling the gaps left by reserved ranges
	order := a.layoutOrder()
	sort.SliceStable(order, func(i, j int) bool {
		first, second := a.segments[order[i]], a.segments[order[j]]
		return first != nil && second != nil && first.Start < second.Start
	})
	for _, name := range order {
		seg, ok := a.segments[name]
		if !ok || len(seg.Data) == 0 {
			continue
		}
		// Skip LOADADDR as it's just metadata for the load address
		if name == "LOADADDR" {
			continue
		}
		// Skip BSS and ZEROPAGE segments - they're uninitialized data allocated at runtime
		if cfg, ok := a.config.Segments[name]; ok && (cfg.Type == "bss" || cfg.Type == "zp") {
			continue
		}
		next := int(loadAddr) + len(image) - 2
		if seg.Start < next {
			return fmt.Errorf("segment %s at $%04X overlaps earlier output ending at $%04X", name, seg.Start, next)
		}
		image = append(image, make([]byte, seg.Start-next)...)
		image = append(image, seg.Data...)
	}

	return os.WriteFile(path, image, 0644)
}

func (a *Assembler) WriteMeta(path string) error {

	// Group assertions by address
	assertionsByAddr := make(map[string][]Assertion)
	for _, assertion := range a.assertions {
		addr := fmt.Sprintf("0x%04X", assertion.Address)
		assertionsByAddr[addr] = append(assertionsByAddr[addr], assertion)
	}

	// Create metadata structure
	meta := map[string]interface{}{
		"assertions":         assertionsByAddr,
		"flag_setters":       a.flagSetters,
		"immediate_loads":    a.immediateLoads,
		"register_transfers": a.registerTransfers,
		"immediate_compares": a.immediateCompares,
		"branches":           a.branches,
		"symbols":            a.symbols,
	}

	data, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}

	return os.WriteFile(path, data, 0644)
}

// evalByteOperand evaluates the operand of a low or high byte operator, which covers the
// whole rest of the expression. An operand with an operator of its own is rejected: `>A + 1`
// and `>A + >B` would otherwise silently mean `>(A + 1)` and `>(A + >B)`.
func (a *Assembler) evalByteOperand(expr, operand string) (int, error) {
	depth := 0
	for i, r := range strings.TrimSpace(operand) {
		switch {
		case r == '(':
			depth++
		case r == ')':
			depth--
		case depth == 0 && i > 0 && strings.ContainsRune("+-*/<>", r):
			return 0, fmt.Errorf("ambiguous byte operator in %q: parenthesize its operand or use a constant", expr)
		}
	}
	return a.evalExpr(operand)
}
