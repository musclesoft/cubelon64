package main

import (
	"fmt"
	"strings"
)

// Statement types
type Statement interface {
	statement()
}

type LabelStmt struct {
	Name string
}

func (*LabelStmt) statement() {}

type DirectiveStmt struct {
	Name string
	Args []string
}

func (*DirectiveStmt) statement() {}

type InstructionStmt struct {
	Mnemonic    string
	AddressMode AddressingMode
	Operand     string
	Line        int
}

func (*InstructionStmt) statement() {}

type ConstStmt struct {
	Name  string
	Value string
}

func (*ConstStmt) statement() {}

type AssertStmt struct {
	SymbolExpr   string // expression like "SYMBOL + 512"
	ExpectedFile string // for memory assertions
	Length       int    // for memory assertions
	FileOffset   int    // offset in expected file (parsed from "file" + offset)
	ExpectedVal  *int   // for value assertions (nil = memory assertion)
	CondSymbol   string // conditional check: only fire if this symbol...
	CondValue    *int   // ...equals this value
}

func (*AssertStmt) statement() {}

type AssertFlagStmt struct {
	Flag  string // one of C Z I D V N
	Value int    // 0 or 1
}

func (*AssertFlagStmt) statement() {}

type AssertRegisterStmt struct {
	Register       string // one of A X Y
	Operand        string // the immediate operand: #value, #<value or #>value
	SourceRegister string // instead of Operand: the register A, X or Y holding the same value
}

func (*AssertRegisterStmt) statement() {}

type AddressingMode int

const (
	Implied AddressingMode = iota
	Accumulator
	Immediate
	ZeroPage
	ZeroPageX
	ZeroPageY
	Absolute
	AbsoluteX
	AbsoluteY
	Indirect
	IndirectX
	IndirectY
	Relative
)

type Parser struct {
	lexer   *Lexer
	current *Token
	peek    *Token
}

func NewParser(lexer *Lexer) *Parser {
	p := &Parser{lexer: lexer}
	// Read two tokens to initialize current and peek
	p.nextToken()
	p.nextToken()
	return p
}

func (p *Parser) nextToken() error {
	var err error
	p.current = p.peek
	p.peek, err = p.lexer.NextToken()
	return err
}

func (p *Parser) NextStatement() (Statement, error) {
	// Skip empty lines and comments (but check for assertion comments first)
	for p.current != nil && (p.current.Type == NEWLINE || p.current.Type == COMMENT) {
		// Check if this is an assertion comment: ; @assert or ; @assert_if
		if p.current.Type == COMMENT {
			trimmed := strings.TrimSpace(p.current.Value)
			if strings.HasPrefix(trimmed, "; @assert_if") || strings.HasPrefix(trimmed, "; @assert") {
				// Parse as assertion
				return p.parseAssertionComment(p.current.Value)
			}
		}
		if err := p.nextToken(); err != nil {
			return nil, err
		}
	}

	if p.current == nil || p.current.Type == EOF {
		return nil, nil
	}

	var stmt Statement
	var err error

	switch p.current.Type {
	case DIRECTIVE:
		stmt, err = p.parseDirective()
	case IDENT:
		// Check for assertion macros first
		if p.current.Value == "assert_if" {
			stmt, err = p.parseAssertMacro(true)
		} else if p.current.Value == "assert" {
			stmt, err = p.parseAssertMacro(false)
		} else if p.current.Value == "assert_flag" {
			stmt, err = p.parseAssertFlag()
		} else if p.current.Value == noCrossDirective {
			p.nextToken()
			stmt = &DirectiveStmt{Name: ".align", Args: []string{noCrossDirective}}
		} else if p.current.Value == "assert_reg" {
			stmt, err = p.parseAssertRegister()
		} else if p.peek != nil && p.peek.Type == COLON {
			stmt, err = p.parseLabel()
		} else if p.peek != nil && p.peek.Type == EQUALS {
			stmt, err = p.parseConst()
		} else {
			stmt, err = p.parseInstruction()
		}
	case COLON:
		// Handle ::label: (cheap local label in ca65)
		// Skip first colon
		p.nextToken()
		if p.current != nil && p.current.Type == COLON {
			// Skip second colon
			p.nextToken()
		}
		if p.current != nil && p.current.Type == IDENT {
			stmt, err = p.parseLabel()
		} else {
			return nil, fmt.Errorf("unexpected token after :: at line %d", p.current.Line)
		}
	default:
		return nil, fmt.Errorf("unexpected token %v at line %d", p.current.Type, p.current.Line)
	}

	// Consume trailing newline
	if p.current != nil && p.current.Type == NEWLINE {
		p.nextToken()
	}

	return stmt, err
}

func (p *Parser) parseLabel() (*LabelStmt, error) {
	name := p.current.Value
	p.nextToken() // consume identifier
	p.nextToken() // consume colon
	return &LabelStmt{Name: name}, nil
}

func (p *Parser) parseConst() (*ConstStmt, error) {
	name := p.current.Value
	p.nextToken() // consume identifier
	p.nextToken() // consume equals

	// Read the entire expression (until newline/EOF/comment)
	value := p.parseOperand()

	return &ConstStmt{Name: name, Value: value}, nil
}

func (p *Parser) parseDirective() (Statement, error) {
	name := p.current.Value
	p.nextToken()

	// Special handling for .assert and .assert_if
	if name == ".assert" {
		return p.parseAssert(false)
	}
	if name == ".assert_if" {
		return p.parseAssert(true)
	}

	var args []string

	// Parse arguments - for directives, read entire expressions as single arguments
	for p.current != nil && p.current.Type != NEWLINE && p.current.Type != EOF && p.current.Type != COMMENT {
		switch p.current.Type {
		case STRING:
			args = append(args, p.current.Value)
			p.nextToken()
		case IDENT, NUMBER, LOBYTE, HIBYTE:
			// Start of an expression - read until comma or end
			exprParts := []string{p.current.Value}
			p.nextToken()
			// Continue reading expression tokens
			for p.current != nil && p.current.Type != NEWLINE && p.current.Type != EOF &&
				p.current.Type != COMMENT && p.current.Type != COMMA && p.current.Type != COLON {
				switch p.current.Type {
				case STAR:
					exprParts = append(exprParts, "*")
				case PLUS:
					exprParts = append(exprParts, "+")
				case MINUS:
					exprParts = append(exprParts, "-")
				case SLASH:
					exprParts = append(exprParts, "/")
				case LPAREN:
					exprParts = append(exprParts, "(")
				case RPAREN:
					exprParts = append(exprParts, ")")
				case IDENT, NUMBER, LOBYTE, HIBYTE:
					exprParts = append(exprParts, p.current.Value)
				default:
					return nil, fmt.Errorf("unexpected token in directive expression at line %d: type=%v", p.current.Line, p.current.Type)
				}
				p.nextToken()
			}
			args = append(args, strings.Join(exprParts, " "))
		case COMMA:
			p.nextToken() // skip commas
		case COLON:
			// Handle ".import symbol: absolute"
			p.nextToken()
			if p.current.Type == IDENT {
				p.nextToken() // skip "absolute"
			}
		default:
			return nil, fmt.Errorf("unexpected token in directive at line %d: type=%v value=%q", p.current.Line, p.current.Type, p.current.Value)
		}
	}

	return &DirectiveStmt{Name: name, Args: args}, nil
}

func (p *Parser) parseAssertionComment(comment string) (*AssertStmt, error) {
	// Parse assertion from comment: ; @assert_if COND VAL SYMBOL "FILE" LEN OFFSET
	trimmed := strings.TrimSpace(comment)
	if !strings.HasPrefix(trimmed, "; @assert") {
		return nil, fmt.Errorf("not an assertion comment")
	}

	// Remove "; @" prefix
	content := strings.TrimPrefix(trimmed, "; @")

	// Split into fields
	fields := strings.Fields(content)
	if len(fields) < 3 {
		return nil, fmt.Errorf("invalid assertion comment: too few fields")
	}

	hasCondition := fields[0] == "assert_if"
	fieldIdx := 1

	var condSymbol string
	var condValue *int

	if hasCondition {
		if len(fields) < 5 {
			return nil, fmt.Errorf("invalid assert_if comment: too few fields")
		}
		condSymbol = fields[fieldIdx]
		fieldIdx++

		val, err := ParseNumber(fields[fieldIdx])
		if err != nil {
			return nil, fmt.Errorf("invalid condition value: %w", err)
		}
		condValue = &val
		fieldIdx++
	}

	// Symbol expression (may include offset like "SYMBOL + 512")
	// Collect tokens until we hit a quoted string
	symbolTokens := []string{}
	for fieldIdx < len(fields) && !strings.HasPrefix(fields[fieldIdx], "\"") {
		symbolTokens = append(symbolTokens, fields[fieldIdx])
		fieldIdx++
	}
	symbolExpr := strings.Join(symbolTokens, " ")

	// Second arg - need to handle quoted strings
	// Reconstruct the original line to properly parse quoted strings
	remaining := strings.TrimSpace(strings.TrimPrefix(content, strings.Join(fields[:fieldIdx], " ")))

	// Check if it starts with a quote (file path)
	if strings.HasPrefix(remaining, "\"") {
		// Extract quoted string
		endQuote := strings.Index(remaining[1:], "\"")
		if endQuote == -1 {
			return nil, fmt.Errorf("unterminated string in assertion comment")
		}
		file := remaining[1 : endQuote+1]
		remaining = strings.TrimSpace(remaining[endQuote+2:])

		// Check for "+ offset" after the filename
		fileOffset := 0
		if strings.HasPrefix(remaining, "+") {
			remaining = strings.TrimSpace(remaining[1:])
			parts := strings.Fields(remaining)
			if len(parts) > 0 {
				offset, err := ParseNumber(parts[0])
				if err != nil {
					return nil, fmt.Errorf("invalid file offset: %w", err)
				}
				fileOffset = offset
				remaining = strings.TrimSpace(strings.Join(parts[1:], " "))
			}
		}

		// Parse length
		parts := strings.Fields(remaining)
		if len(parts) < 1 {
			return nil, fmt.Errorf("expected length after file in assertion")
		}

		length, err := ParseNumber(parts[0])
		if err != nil {
			return nil, fmt.Errorf("invalid length: %w", err)
		}

		// Advance past this statement
		p.nextToken()

		return &AssertStmt{
			SymbolExpr:   symbolExpr,
			ExpectedFile: file,
			Length:       length,
			FileOffset:   fileOffset,
			CondSymbol:   condSymbol,
			CondValue:    condValue,
		}, nil
	}

	// Value assertion - collect remaining tokens as expression
	valExpr := strings.Join(fields[fieldIdx:], " ")
	val, err := ParseNumber(valExpr)
	if err != nil {
		return nil, fmt.Errorf("invalid value: %w", err)
	}

	// Advance past this statement
	p.nextToken()

	return &AssertStmt{
		SymbolExpr:  symbolExpr,
		ExpectedVal: &val,
		CondSymbol:  condSymbol,
		CondValue:   condValue,
	}, nil
}

// parseAssertFlag parses `assert_flag FLAG, VALUE`: the next instruction must run with the
// status flag FLAG (C, Z, I, D, V or N) equal to VALUE (0 or 1).
func (p *Parser) parseAssertFlag() (*AssertFlagStmt, error) {
	if err := p.nextToken(); err != nil {
		return nil, err
	}
	if p.current == nil || p.current.Type != IDENT || !strings.Contains("CZIDVN", p.current.Value) || len(p.current.Value) != 1 {
		return nil, fmt.Errorf("assert_flag needs a flag name: C, Z, I, D, V or N")
	}
	flag := p.current.Value
	if err := p.nextToken(); err != nil {
		return nil, err
	}
	if p.current == nil || p.current.Type != COMMA {
		return nil, fmt.Errorf("assert_flag needs a comma after the flag name")
	}
	if err := p.nextToken(); err != nil {
		return nil, err
	}
	if p.current == nil || p.current.Type != NUMBER {
		return nil, fmt.Errorf("assert_flag needs the value 0 or 1")
	}
	value, err := ParseNumber(p.current.Value)
	if err != nil || (value != 0 && value != 1) {
		return nil, fmt.Errorf("assert_flag value must be 0 or 1, got %s", p.current.Value)
	}
	if err := p.nextToken(); err != nil {
		return nil, err
	}
	if p.current != nil && p.current.Type != NEWLINE && p.current.Type != EOF && p.current.Type != COMMENT {
		return nil, fmt.Errorf("assert_flag takes a flag name and a value only")
	}
	return &AssertFlagStmt{Flag: flag, Value: value}, nil
}

// parseAssertRegister parses `assert_reg REGISTER, #VALUE` or `assert_reg REGISTER, REGISTER`: the
// next instruction must run with the register A, X or Y holding the immediate value, written as in
// LDA, LDX and LDY, or the same value as another register.
func (p *Parser) parseAssertRegister() (*AssertRegisterStmt, error) {
	if err := p.nextToken(); err != nil {
		return nil, err
	}
	if p.current == nil || p.current.Type != IDENT || (p.current.Value != "A" && p.current.Value != "X" && p.current.Value != "Y") {
		return nil, fmt.Errorf("assert_reg needs a register name: A, X or Y")
	}
	register := p.current.Value
	if err := p.nextToken(); err != nil {
		return nil, err
	}
	if p.current == nil || p.current.Type != COMMA {
		return nil, fmt.Errorf("assert_reg needs a comma after the register name")
	}
	if err := p.nextToken(); err != nil {
		return nil, err
	}
	if p.current != nil && p.current.Type == IDENT && (p.current.Value == "A" || p.current.Value == "X" || p.current.Value == "Y") {
		sourceRegister := p.current.Value
		if err := p.nextToken(); err != nil {
			return nil, err
		}
		if p.current != nil && p.current.Type != NEWLINE && p.current.Type != EOF && p.current.Type != COMMENT {
			return nil, fmt.Errorf("assert_reg takes a register name and a value or register only")
		}
		return &AssertRegisterStmt{Register: register, SourceRegister: sourceRegister}, nil
	}
	if p.current == nil || p.current.Type != HASH {
		return nil, fmt.Errorf("assert_reg needs an immediate value (#value, #<value or #>value) or a register")
	}
	hashValue := p.current.Value
	if err := p.nextToken(); err != nil {
		return nil, err
	}
	if p.current == nil || (p.current.Type != NUMBER && p.current.Type != IDENT) {
		return nil, fmt.Errorf("assert_reg needs a number or identifier after %s", hashValue)
	}
	operand := hashValue + p.parseOperand()
	if p.current != nil && p.current.Type != NEWLINE && p.current.Type != EOF && p.current.Type != COMMENT {
		return nil, fmt.Errorf("assert_reg takes a register name and an immediate value only")
	}
	return &AssertRegisterStmt{Register: register, Operand: operand}, nil
}

func (p *Parser) parseAssertMacro(hasCondition bool) (*AssertStmt, error) {
	// assert_if COND, VAL, SYMBOL_EXPR, "FILE" + OFFSET, LENGTH
	// assert SYMBOL_EXPR, "FILE" + OFFSET, LENGTH
	// Parse comma-separated arguments (collect tokens between commas)
	p.nextToken() // skip "assert_if" or "assert"

	type Arg struct {
		tokens    []string
		hasString bool // true if any token in this arg was a STRING
	}

	var args []Arg
	currentArg := Arg{}

	for p.current != nil && p.current.Type != NEWLINE && p.current.Type != EOF {
		if p.current.Type == COMMA {
			// End of current argument
			if len(currentArg.tokens) > 0 {
				args = append(args, currentArg)
				currentArg = Arg{}
			}
			p.nextToken()
			continue
		}

		switch p.current.Type {
		case STRING:
			currentArg.tokens = append(currentArg.tokens, p.current.Value)
			currentArg.hasString = true
			p.nextToken()
		case IDENT, NUMBER:
			currentArg.tokens = append(currentArg.tokens, p.current.Value)
			p.nextToken()
		default:
			// Include operators and other tokens
			currentArg.tokens = append(currentArg.tokens, p.current.Value)
			p.nextToken()
		}
	}

	// Add final argument
	if len(currentArg.tokens) > 0 {
		args = append(args, currentArg)
	}

	// Parse based on hasCondition
	var condSymbol string
	var condValue *int
	argIdx := 0

	if hasCondition {
		if len(args) < 4 {
			return nil, fmt.Errorf("assert_if requires at least 4 arguments")
		}
		condSymbol = strings.Join(args[argIdx].tokens, " ")
		argIdx++

		val, err := ParseNumber(strings.Join(args[argIdx].tokens, " "))
		if err != nil {
			return nil, fmt.Errorf("invalid condition value: %w", err)
		}
		condValue = &val
		argIdx++
	}

	if argIdx >= len(args) {
		return nil, fmt.Errorf("missing symbol argument")
	}
	symbolExpr := strings.Join(args[argIdx].tokens, " ")
	argIdx++

	// Check if next arg is a file (string) or value (number)
	if argIdx >= len(args) {
		return nil, fmt.Errorf("missing expected file or value")
	}

	// If it contains a STRING token, it's a file path
	fileArg := args[argIdx]
	if fileArg.hasString {
		// Memory assertion - parse "file" + offset
		file := ""
		fileOffset := 0

		// Find the string token (file path)
		for _, token := range fileArg.tokens {
			// The file path is the token that looks like a path
			if strings.Contains(token, "/") || strings.Contains(token, ".") {
				file = token
				break
			}
		}

		// Look for "+ offset" pattern in tokens
		for i, token := range fileArg.tokens {
			if token == "+" && i+1 < len(fileArg.tokens) {
				offset, err := ParseNumber(fileArg.tokens[i+1])
				if err != nil {
					return nil, fmt.Errorf("invalid file offset in expression: %w", err)
				}
				fileOffset = offset
				break
			}
		}

		argIdx++

		if argIdx >= len(args) {
			return nil, fmt.Errorf("missing length argument")
		}
		length, err := ParseNumber(strings.Join(args[argIdx].tokens, " "))
		if err != nil {
			return nil, fmt.Errorf("invalid length: %w", err)
		}

		return &AssertStmt{
			SymbolExpr:   symbolExpr,
			ExpectedFile: file,
			Length:       length,
			FileOffset:   fileOffset,
			CondSymbol:   condSymbol,
			CondValue:    condValue,
		}, nil
	}

	// Value assertion
	val, err := ParseNumber(strings.Join(fileArg.tokens, " "))
	if err != nil {
		return nil, fmt.Errorf("invalid value: %w", err)
	}

	return &AssertStmt{
		SymbolExpr:  symbolExpr,
		ExpectedVal: &val,
		CondSymbol:  condSymbol,
		CondValue:   condValue,
	}, nil
}

func (p *Parser) parseAssert(hasCondition bool) (*AssertStmt, error) {
	// .assert_if COND_SYMBOL COND_VALUE SYMBOL FILE LENGTH [OFFSET]  (conditional memory assertion)
	// .assert_if COND_SYMBOL COND_VALUE SYMBOL VALUE                  (conditional value assertion)
	// .assert SYMBOL FILE LENGTH [OFFSET]                             (memory assertion)
	// .assert SYMBOL VALUE                                             (value assertion)

	var condSymbol string
	var condValue *int

	// Parse condition if present
	if hasCondition {
		if p.current == nil || (p.current.Type != IDENT && p.current.Type != NUMBER) {
			return nil, fmt.Errorf("expected condition symbol after .assert_if at line %d", p.current.Line)
		}
		condSymbol = p.current.Value
		p.nextToken()

		if p.current == nil || p.current.Type != NUMBER {
			return nil, fmt.Errorf("expected condition value after symbol in .assert_if at line %d", p.current.Line)
		}
		val, err := ParseNumber(p.current.Value)
		if err != nil {
			return nil, fmt.Errorf("invalid condition value in .assert_if: %w", err)
		}
		condValue = &val
		p.nextToken()
	}

	if p.current == nil || (p.current.Type != IDENT && p.current.Type != NUMBER) {
		return nil, fmt.Errorf("expected symbol after .assert at line %d", p.current.Line)
	}

	symbol := p.current.Value
	p.nextToken()

	// Check second argument
	if p.current == nil || (p.current.Type != STRING && p.current.Type != NUMBER && p.current.Type != IDENT) {
		return nil, fmt.Errorf("expected file or value after symbol in .assert at line %d", p.current.Line)
	}

	// If it's a string, it's a file path (memory assertion)
	if p.current.Type == STRING {
		file := p.current.Value
		p.nextToken()

		// Expect length
		if p.current == nil || p.current.Type != NUMBER {
			return nil, fmt.Errorf("expected length after file in .assert at line %d", p.current.Line)
		}

		length, err := ParseNumber(p.current.Value)
		if err != nil {
			return nil, fmt.Errorf("invalid length in .assert: %w", err)
		}
		p.nextToken()

		// Optional file offset
		fileOffset := 0
		if p.current != nil && p.current.Type == NUMBER {
			fileOffset, err = ParseNumber(p.current.Value)
			if err != nil {
				return nil, fmt.Errorf("invalid file offset in .assert: %w", err)
			}
			p.nextToken()
		}

		return &AssertStmt{
			SymbolExpr:   symbol,
			ExpectedFile: file,
			Length:       length,
			FileOffset:   fileOffset,
			CondSymbol:   condSymbol,
			CondValue:    condValue,
		}, nil
	}

	// Otherwise it's a value assertion
	valueStr := p.current.Value
	p.nextToken()

	// Try to parse as number (will be resolved later if it's a symbol)
	value, err := ParseNumber(valueStr)
	if err != nil {
		// Might be a symbol reference, store as string for now
		// For simplicity, we'll require numeric literals in assertions for now
		return nil, fmt.Errorf("expected numeric value in .assert at line %d (got %q)", p.current.Line, valueStr)
	}

	return &AssertStmt{
		SymbolExpr:  symbol,
		ExpectedVal: &value,
		CondSymbol:  condSymbol,
		CondValue:   condValue,
	}, nil
}

func (p *Parser) parseInstruction() (*InstructionStmt, error) {
	mnemonic := strings.ToUpper(p.current.Value)
	line := p.current.Line
	p.nextToken()

	inst := &InstructionStmt{
		Line:     line,
		Mnemonic: mnemonic,
	}

	// Parse addressing mode based on next tokens
	if p.current == nil || p.current.Type == NEWLINE || p.current.Type == EOF || p.current.Type == COMMENT {
		// Implied or accumulator - some instructions use accumulator mode when no operand
		// ASL, LSR, ROL, ROR without operand means operate on accumulator
		if mnemonic == "ASL" || mnemonic == "LSR" || mnemonic == "ROL" || mnemonic == "ROR" {
			inst.AddressMode = Accumulator
		} else {
			inst.AddressMode = Implied
		}
		return inst, nil
	}

	// Immediate: #value or #<value or #>value
	if p.current.Type == HASH {
		hashValue := p.current.Value // Could be "#", "#<", or "#>"
		if err := p.nextToken(); err != nil {
			return nil, fmt.Errorf("error reading token after # in instruction %s: %w", mnemonic, err)
		}
		if p.current == nil || (p.current.Type != NUMBER && p.current.Type != IDENT) {
			if p.current == nil {
				return nil, fmt.Errorf("unexpected end of file after # in instruction %s", mnemonic)
			} else {
				return nil, fmt.Errorf("expected number or identifier after # in instruction %s, got %v", mnemonic, p.current.Type)
			}
		}
		inst.AddressMode = Immediate
		// Parse the full expression after #
		operandExpr := p.parseOperand()
		inst.Operand = hashValue + operandExpr
		return inst, nil
	}

	// Indirect: (value) or (value,X) or (value),Y
	if p.current.Type == LPAREN {
		p.nextToken()
		if p.current == nil {
			return nil, fmt.Errorf("unexpected end of file after ( in instruction %s", mnemonic)
		}
		operand := p.current.Value
		p.nextToken()

		if p.current != nil && p.current.Type == COMMA {
			// (value,X) - indexed indirect
			p.nextToken()
			if p.current.Type == IDENT && strings.ToUpper(p.current.Value) == "X" {
				inst.AddressMode = IndirectX
				inst.Operand = operand
				p.nextToken() // consume X
				p.nextToken() // consume )
				return inst, nil
			}
		} else if p.current.Type == RPAREN {
			p.nextToken()
			if p.current.Type == COMMA {
				// (value),Y - indirect indexed
				p.nextToken()
				if p.current.Type == IDENT && strings.ToUpper(p.current.Value) == "Y" {
					inst.AddressMode = IndirectY
					inst.Operand = operand
					p.nextToken()
					return inst, nil
				}
			} else {
				// (value) - indirect
				inst.AddressMode = Indirect
				inst.Operand = operand
				return inst, nil
			}
		}
	}

	// Absolute or zero page: value or value,X or value,Y
	operand := p.parseOperand()
	inst.Operand = operand

	// Check for indexed
	if p.current != nil && p.current.Type == COMMA {
		p.nextToken()
		if p.current.Type == IDENT {
			index := strings.ToUpper(p.current.Value)
			p.nextToken()

			// Determine if zero page or absolute
			// We'll decide in code generation based on operand value
			if index == "X" {
				inst.AddressMode = AbsoluteX // or ZeroPageX, decided later
			} else if index == "Y" {
				inst.AddressMode = AbsoluteY // or ZeroPageY, decided later
			}
		}
	} else {
		// Non-indexed
		inst.AddressMode = Absolute // or ZeroPage, decided later
	}

	return inst, nil
}

func (p *Parser) parseOperand() string {
	var parts []string

	for p.current != nil && p.current.Type != NEWLINE && p.current.Type != EOF &&
		p.current.Type != COMMENT && p.current.Type != COMMA {
		val := p.current.Value
		// For operators, use their symbol
		switch p.current.Type {
		case PLUS:
			val = "+"
		case MINUS:
			val = "-"
		case STAR:
			val = "*"
		case SLASH:
			val = "/"
		case LPAREN:
			val = "("
		case RPAREN:
			val = ")"
		}
		parts = append(parts, val)
		if err := p.nextToken(); err != nil {
			break
		}
	}

	return strings.Join(parts, " ")
}
