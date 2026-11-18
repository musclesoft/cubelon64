package main

import "testing"

func TestAssertRegisterRecordsTheRegisterAndTheValue(t *testing.T) {
	assembler, err := assembleSourceKept(t, `.segment "CODE"
LIMIT = $12
    assert_reg A, #LIMIT
    nop
    assert_reg X, #<target
    nop
    assert_reg Y, #>target
    nop
target:
    rts
`)
	if err != nil {
		t.Fatal(err)
	}
	want := []struct {
		register string
		value    int
	}{{"A", 0x12}, {"X", 0x0804 & 0xFF}, {"Y", 0x0804 >> 8}}
	if len(assembler.assertions) != len(want) {
		t.Fatalf("%d assertions, want %d", len(assembler.assertions), len(want))
	}
	for i, assertion := range assembler.assertions {
		if assertion.Type != "register" || assertion.Register != want[i].register || *assertion.ExpectedVal != want[i].value {
			t.Errorf("assertion %d is %s %s %d, want register %s %d", i, assertion.Type, assertion.Register, *assertion.ExpectedVal, want[i].register, want[i].value)
		}
		if assertion.Address != 0x0801+i {
			t.Errorf("assertion %d at $%04X, want $%04X", i, assertion.Address, 0x0801+i)
		}
	}
}

func TestAssertRegisterRejectsABadRegister(t *testing.T) {
	if err := assembleSource(t, ".segment \"CODE\"\n    assert_reg S, #1\n    rts\n"); err == nil {
		t.Fatal("assert_reg S was accepted")
	}
}

func TestAssertRegisterRejectsAValueThatIsNotImmediate(t *testing.T) {
	if err := assembleSource(t, ".segment \"CODE\"\n    assert_reg A, 1\n    rts\n"); err == nil {
		t.Fatal("assert_reg without # was accepted")
	}
}

func TestAssertRegisterRejectsAValueBeyondAByte(t *testing.T) {
	if err := assembleSource(t, ".segment \"CODE\"\n    assert_reg A, #$100\n    rts\n"); err == nil {
		t.Fatal("assert_reg #$100 was accepted")
	}
}
