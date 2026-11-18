package main

import (
	"bytes"
	"testing"
)

func assembledCode(t *testing.T, source string) []byte {
	t.Helper()
	assembler, err := assembleSourceKept(t, source)
	if err != nil {
		t.Fatal(err)
	}
	return assembler.segments["CODE"].Data
}

func TestConstantsDefinedEarlierAddressZeroPageLikeCa65(t *testing.T) {
	got := assembledCode(t, ".segment \"CODE\"\nNEAR = $10\n    sta NEAR\n    sta FAR\n    sta LATER\n    lda $20\nFAR = $1234\nLATER = $11\n")
	want := []byte{0x85, 0x10, 0x8D, 0x34, 0x12, 0x8D, 0x11, 0x00, 0xA5, 0x20}
	if !bytes.Equal(got, want) {
		t.Fatalf("got % X, want % X", got, want)
	}
}

func TestProcLabelsAreScopedToTheirProc(t *testing.T) {
	source := `.segment "CODE"
.proc first
again:
    bne again
.endproc
.proc second
again:
    bne again
    jmp first::again
.endproc
`
	got := assembledCode(t, source)
	want := []byte{0xD0, 0xFE, 0xD0, 0xFE, 0x4C, 0x01, 0x08}
	if !bytes.Equal(got, want) {
		t.Fatalf("got % X, want % X", got, want)
	}
}

func TestProcLabelsAreHiddenFromOutsideTheProc(t *testing.T) {
	err := assembleSource(t, ".segment \"CODE\"\n.proc first\ninner:\n    rts\n.endproc\n    jmp inner\n")
	if err == nil {
		t.Fatal("a label inside a proc resolved outside of it")
	}
}

func TestConditionalAssemblyFollowsDefinitionsInSourceOrder(t *testing.T) {
	source := `.segment "CODE"
.ifndef GUARD
GUARD = 1
    lda #1
.endif
.ifndef GUARD
    lda #2
.else
    lda #3
.endif
.ifdef NEVER
    lda #4
.endif
`
	got := assembledCode(t, source)
	want := []byte{0xA9, 0x01, 0xA9, 0x03}
	if !bytes.Equal(got, want) {
		t.Fatalf("got % X, want % X", got, want)
	}
}

func TestStarIsTheAddressOfTheInstruction(t *testing.T) {
	got := assembledCode(t, ".segment \"CODE\"\n    bvc *+3\n    lda $FFA5\n")
	want := []byte{0x50, 0x01, 0xAD, 0xA5, 0xFF}
	if !bytes.Equal(got, want) {
		t.Fatalf("got % X, want % X", got, want)
	}
}
