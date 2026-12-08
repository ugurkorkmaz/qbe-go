package parser

import (
	"fmt"
	"unicode"
	"unicode/utf8"
)

// TokenKind identifies the lexical class of one token.
type TokenKind int

const (
	TokEOF TokenKind = iota
	TokError

	TokIdent  // Identifier
	TokGlobal // $name
	TokLocal  // %name
	TokBlock  // @name
	TokNumber // 123
	TokString // "abc"

	TokEqual  // =
	TokComma  // ,
	TokLParen // (
	TokRParen // )
	TokLBrace // {
	TokRBrace // }
	TokColon  // :
	TokPlus   // +

	// Keywords
	TokExport
	TokFunction
	TokType
	TokData
	TokSection
	TokRet
)

// Token is one lexed item. Val is the text without the sigil for
// $global/%local/@block tokens, the decoded bytes for strings, and the raw
// spelling for numbers.
type Token struct {
	Kind TokenKind // lexical class
	Val  string    // text payload, with sigils removed where applicable
	Line int       // 1-based source line
}

// Lexer is a small hand-written scanner. It ignores whitespace and # comments.
type Lexer struct {
	input string
	pos   int
	line  int
}

// NewLexer creates a lexer for the complete input text.
func NewLexer(input string) *Lexer {
	return &Lexer{input: input, line: 1}
}

// next consumes and returns one rune, or -1 at end of input. QBE syntax is
// overwhelmingly ASCII, so take a byte fast path before decoding UTF-8.
func (l *Lexer) next() rune {
	if l.pos >= len(l.input) {
		return -1
	}
	b := l.input[l.pos]
	if b < utf8.RuneSelf {
		l.pos++
		if b == '\n' {
			l.line++
		}
		return rune(b)
	}
	r, size := utf8.DecodeRuneInString(l.input[l.pos:])
	l.pos += size
	if r == '\n' {
		l.line++
	}
	return r
}

// peek returns the next rune without consuming it.
func (l *Lexer) peek() rune {
	if l.pos >= len(l.input) {
		return -1
	}
	b := l.input[l.pos]
	if b < utf8.RuneSelf {
		return rune(b)
	}
	r, _ := utf8.DecodeRuneInString(l.input[l.pos:])
	return r
}

// Lex returns the next token. It recognizes QBE sigils ($, %, @), keywords,
// punctuation, decimal/hex numbers, and quoted strings.
func (l *Lexer) Lex() Token {
	l.skipWhitespace()

	r := l.next()
	if r == -1 {
		return Token{Kind: TokEOF, Line: l.line}
	}

	switch r {
	case '=':
		return Token{Kind: TokEqual, Val: "=", Line: l.line}
	case ',':
		return Token{Kind: TokComma, Val: ",", Line: l.line}
	case '(':
		return Token{Kind: TokLParen, Val: "(", Line: l.line}
	case ')':
		return Token{Kind: TokRParen, Val: ")", Line: l.line}
	case '{':
		return Token{Kind: TokLBrace, Val: "{", Line: l.line}
	case '}':
		return Token{Kind: TokRBrace, Val: "}", Line: l.line}
	case ':':
		return Token{Kind: TokColon, Val: ":", Line: l.line}
	case '+':
		return Token{Kind: TokPlus, Val: "+", Line: l.line}
	case '$':
		if l.peek() == '"' {
			l.next()
			tok := l.lexString()
			tok.Kind = TokGlobal
			return tok
		}
		return l.lexIdent(TokGlobal)
	case '%':
		return l.lexIdent(TokLocal)
	case '@':
		return l.lexIdent(TokBlock)
	case '"':
		return l.lexString()
	}

	if isDigitRune(r) || r == '-' {
		return l.lexNumber(r)
	}

	if isIdentStart(r) {
		return l.lexWord(r)
	}

	return Token{Kind: TokError, Val: fmt.Sprintf("unexpected character %q", r), Line: l.line}
}

// skipWhitespace consumes spaces, newlines, and # comments. The common path
// scans bytes directly; non-ASCII whitespace falls back to the rune helpers.
func (l *Lexer) skipWhitespace() {
	for l.pos < len(l.input) {
		b := l.input[l.pos]
		switch b {
		case ' ', '\t', '\r', '\v', '\f':
			l.pos++
		case '\n':
			l.pos++
			l.line++
		case '#':
			for l.pos < len(l.input) && l.input[l.pos] != '\n' {
				l.pos++
			}
		default:
			if b < utf8.RuneSelf {
				return
			}
			r := l.peek()
			if !unicode.IsSpace(r) {
				return
			}
			l.next()
		}
	}
}

// lexIdent reads the name following a $, %, or @ sigil.
func (l *Lexer) lexIdent(kind TokenKind) Token {
	start := l.pos
	for isIdentChar(l.peek()) {
		l.next()
	}
	return Token{Kind: kind, Val: l.input[start:l.pos], Line: l.line}
}

// lexWord reads an identifier and upgrades known words to keyword tokens.
func (l *Lexer) lexWord(first rune) Token {
	start := l.pos - utf8.RuneLen(first)
	for isIdentChar(l.peek()) {
		l.next()
	}
	val := l.input[start:l.pos]

	switch val {
	case "export":
		return Token{Kind: TokExport, Val: val, Line: l.line}
	case "function":
		return Token{Kind: TokFunction, Val: val, Line: l.line}
	case "type":
		return Token{Kind: TokType, Val: val, Line: l.line}
	case "data":
		return Token{Kind: TokData, Val: val, Line: l.line}
	case "section":
		return Token{Kind: TokSection, Val: val, Line: l.line}
	case "ret":
		return Token{Kind: TokRet, Val: val, Line: l.line}
	}

	return Token{Kind: TokIdent, Val: val, Line: l.line}
}

// lexNumber reads a decimal or 0x-prefixed hexadecimal integer.
func (l *Lexer) lexNumber(first rune) Token {
	start := l.pos - utf8.RuneLen(first)
	if first == '0' && (l.peek() == 'x' || l.peek() == 'X') {
		l.next()
		for isHexDigit(l.peek()) {
			l.next()
		}
		return Token{Kind: TokNumber, Val: l.input[start:l.pos], Line: l.line}
	}
	for isDigitRune(l.peek()) {
		l.next()
	}
	return Token{Kind: TokNumber, Val: l.input[start:l.pos], Line: l.line}
}

// lexString reads a quoted string and decodes C escapes
// (\n, \t, \r, octal \ooo, \\, \", \xNN).
func (l *Lexer) lexString() Token {
	var out []byte
	for {
		r := l.next()
		if r == '"' {
			return Token{Kind: TokString, Val: string(out), Line: l.line}
		}
		if r == -1 {
			return Token{Kind: TokError, Val: "unterminated string", Line: l.line}
		}
		if r != '\\' {
			out = utf8.AppendRune(out, r)
			continue
		}

		esc := l.next()
		switch esc {
		case 'n':
			out = append(out, '\n')
		case 't':
			out = append(out, '\t')
		case 'r':
			out = append(out, '\r')
		case '0', '1', '2', '3', '4', '5', '6', '7':
			val := int(esc - '0')
			for i := 0; i < 2; i++ {
				d := l.peek()
				if d < '0' || d > '7' {
					break
				}
				l.next()
				val = val*8 + int(d-'0')
			}
			out = append(out, byte(val))
		case '\\':
			out = append(out, '\\')
		case '"':
			out = append(out, '"')
		case 'x':
			hi, lo := l.next(), l.next()
			if !isHexDigit(hi) || !isHexDigit(lo) {
				return Token{Kind: TokError, Val: "invalid hex escape", Line: l.line}
			}
			out = append(out, byte(hexVal(hi)<<4|hexVal(lo)))
		default:
			out = append(out, string(esc)...)
		}
	}
}

func isHexDigit(r rune) bool {
	return (r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')
}

func hexVal(r rune) int {
	switch {
	case r >= '0' && r <= '9':
		return int(r - '0')
	case r >= 'a' && r <= 'f':
		return int(r-'a') + 10
	default:
		return int(r-'A') + 10
	}
}

// isIdentStart allows letters, '_', and '.'; QBE labels often contain dots.
func isDigitRune(r rune) bool {
	return r >= '0' && r <= '9'
}

func isIdentStart(r rune) bool {
	if r < utf8.RuneSelf {
		return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r == '_' || r == '.'
	}
	return unicode.IsLetter(r) || r == '_' || r == '.'
}

// isIdentChar additionally allows digits, '-' and '$' inside identifiers.
func isIdentChar(r rune) bool {
	if r < utf8.RuneSelf {
		return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') || r == '_' || r == '.' || r == '-' || r == '$'
	}
	return isIdentStart(r) || unicode.IsDigit(r) || r == '-' || r == '$'
}
