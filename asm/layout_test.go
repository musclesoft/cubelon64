package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestConfiguredSegmentsFollowTheirRegionsAddresses(t *testing.T) {
	config := &Config{
		Memory: map[string]MemoryRegion{
			"LOW":  {Start: 0x4400},
			"MID":  {Start: 0x5000},
			"HIGH": {Start: 0x8000},
		},
		Segments: map[string]SegmentConfig{
			"AFTER":  {Load: "HIGH"},
			"BEFORE": {Load: "LOW"},
			"MIDDLE": {Load: "MID"},
			"TIE":    {Load: "MID"},
			"ZZZ":    {Load: "LOW"},
		},
	}
	assembler := NewAssembler(config, ".")
	for name := range config.Segments {
		assembler.segments[name] = &Segment{Name: name}
	}
	got := assembler.configuredSegments(nil)
	want := []string{"BEFORE", "ZZZ", "MIDDLE", "TIE", "AFTER"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("segment order %v, want %v", got, want)
	}
}

func assembleSource(t *testing.T, source string) error {
	t.Helper()
	_, err := assembleSourceKept(t, source)
	return err
}

func assembleSourceKept(t *testing.T, source string) (*Assembler, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "source.s")
	if err := os.WriteFile(path, []byte(source), 0644); err != nil {
		t.Fatal(err)
	}
	config, err := LoadConfig("../c64port/c64.cfg")
	if err != nil {
		t.Fatal(err)
	}
	assembler := NewAssembler(config, filepath.Dir(path))
	return assembler, assembler.AssembleFile(path)
}

func TestSymbolsMayNotBeDefinedTwice(t *testing.T) {
	for name, source := range map[string]string{
		"constants":          "VALUE = 1\nVALUE = 2\n",
		"equal constants":    "VALUE = 1\nVALUE = 1\n",
		"labels":             ".segment \"CODE\"\nagain:\n    rts\nagain:\n    rts\n",
		"proc and constant":  ".segment \"CODE\"\n.proc same\n    rts\n.endproc\nsame = 3\n",
		"label and constant": ".segment \"CODE\"\nsame = 3\nsame:\n    rts\n",
	} {
		err := assembleSource(t, source)
		if err == nil || !strings.Contains(err.Error(), "defined twice") {
			t.Errorf("%s: error %v, want one about a symbol defined twice", name, err)
		}
	}
}

func TestLocalLabelsOfDifferentProcsAreNotDuplicates(t *testing.T) {
	source := ".segment \"CODE\"\n.proc first\n@done:\n    rts\n.endproc\n.proc second\n@done:\n    rts\n.endproc\n"
	if err := assembleSource(t, source); err != nil {
		t.Fatal(err)
	}
}

func TestBplCountdownFromAboveTheNegativeLimitFails(t *testing.T) {
	for name, source := range map[string]string{
		"x": ".segment \"CODE\"\nstart:\n    ldx #143\n@byte:\n    lda $2000,x\n    sta $3000,x\n    dex\n    bpl @byte\n    rts\n",
		"y": ".segment \"CODE\"\nstart:\n    ldy #255\n@byte:\n    sta $3000,y\n    dey\n    bpl @byte\n    rts\n",
	} {
		err := assembleSource(t, source)
		if err == nil || !strings.Contains(err.Error(), "negative flag") {
			t.Errorf("%s: error %v, want one about the negative flag", name, err)
		}
	}
}

func TestBplCountdownThatWorksIsAccepted(t *testing.T) {
	for name, source := range map[string]string{
		"largest count": ".segment \"CODE\"\nstart:\n    ldx #128\n@byte:\n    sta $3000,x\n    dex\n    bpl @byte\n    rts\n",
		"small count":   ".segment \"CODE\"\nstart:\n    ldx #23\n@byte:\n    sta $3000,x\n    dex\n    bpl @byte\n    rts\n",
		"loaded again":  ".segment \"CODE\"\nstart:\n    ldx #200\n@byte:\n    ldx #5\n    dex\n    bpl @byte\n    rts\n",
		"counted up":    ".segment \"CODE\"\nstart:\n    ldx #200\n@byte:\n    sta $3000,x\n    inx\n    bpl @byte\n    rts\n",
		"count to zero": ".segment \"CODE\"\nstart:\n    ldx #143\n@byte:\n    sta $3000,x\n    dex\n    bne @byte\n    rts\n",
	} {
		if err := assembleSource(t, source); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestPooledSegmentsFillTheGapsOfSeveralRegions(t *testing.T) {
	config := &Config{
		Memory: map[string]MemoryRegion{
			"FIRST":  {Start: 0x4400, Size: 10},
			"SECOND": {Start: 0x5000, Size: 10},
		},
		Segments: map[string]SegmentConfig{
			"A": {Load: "FIRST", Pool: []string{"FIRST", "SECOND"}},
			"B": {Load: "FIRST", Pool: []string{"FIRST", "SECOND"}},
			"C": {Load: "FIRST", Pool: []string{"FIRST", "SECOND"}},
			"D": {Load: "FIRST", Pool: []string{"FIRST", "SECOND"}},
		},
	}
	assembler := NewAssembler(config, ".")
	for name, size := range map[string]int{"A": 6, "B": 6, "C": 4, "D": 4} {
		assembler.segments[name] = &Segment{Name: name, Pass1PC: size}
	}
	if err := assembler.resolveSegmentAddresses(); err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	for name, segment := range assembler.segments {
		got[name] = segment.Start
	}
	want := map[string]int{"A": 0x4400, "B": 0x5000, "C": 0x4406, "D": 0x5006}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("segment starts %v, want %v", got, want)
	}
}

func TestSegmentsMatchingAWildcardEntryShareItsConfig(t *testing.T) {
	config := &Config{
		Memory: map[string]MemoryRegion{
			"FIRST":  {Start: 0x4400, Size: 10},
			"SECOND": {Start: 0x5000, Size: 10},
		},
		Patterns: map[string]SegmentConfig{
			"PIECE": {Load: "FIRST", Pool: []string{"FIRST", "SECOND"}, Type: "ro"},
		},
		Segments: map[string]SegmentConfig{
			"PIECEOFDATA": {Load: "SECOND", Type: "ro"},
		},
	}
	assembler := NewAssembler(config, ".")
	assembler.declareFloatingSegment("PIECE07")
	assembler.declareFloatingSegment("PIECEOFDATA")
	assembler.declareFloatingSegment("OTHER")

	if got := config.Segments["PIECE07"].Pool; !reflect.DeepEqual(got, []string{"FIRST", "SECOND"}) {
		t.Errorf("PIECE07 pool %v, want the wildcard entry's", got)
	}
	if got := config.Segments["PIECEOFDATA"].Load; got != "SECOND" {
		t.Errorf("PIECEOFDATA loads into %s, want its own entry's SECOND", got)
	}
	if len(assembler.floating) != 1 || assembler.floating[0] != "OTHER" {
		t.Errorf("floating segments %v, want only OTHER", assembler.floating)
	}
}
