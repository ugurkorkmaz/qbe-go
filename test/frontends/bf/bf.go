// Package bf is a small Brainfuck-to-QBE frontend used by the test harness.
//
// It is intentionally test-only: it demonstrates that QBE-Go can compile IR
// produced by an unrelated language frontend, exercising loops, phis, memory
// access, calls, and libc interoperability.
package bf

import (
	"fmt"
	"strings"
)

// DefaultTapeSize is the number of one-byte cells allocated for a program.
const DefaultTapeSize = 30000

// Kind identifies a normalized Brainfuck operation.
type Kind uint8

const (
	// Add adds a constant to the current cell.
	Add Kind = iota
	// Move adds a byte offset to the tape pointer.
	Move
	// Output writes the current cell with putchar.
	Output
	// Input reads a byte with getchar; EOF is stored as zero.
	Input
	// Clear stores zero in the current cell.
	Clear
	// Loop executes Body while the current cell is nonzero.
	Loop
)

// Op is one normalized Brainfuck operation.
type Op struct {
	Kind Kind
	Arg  int
	Body []Op
}

// Options controls code generation.
type Options struct {
	// TapeSize is the number of one-byte cells. Zero means DefaultTapeSize.
	TapeSize int
}

// Compile translates source into a QBE function named $main.
//
// The generated function allocates a zeroed tape, implements Brainfuck's
// loops with phi-carried pointer values, and links against libc's getchar,
// putchar, and memset.
func Compile(source []byte) ([]byte, error) {
	return CompileWithOptions(source, Options{})
}

// CompileWithOptions is Compile with an explicit tape size.
func CompileWithOptions(source []byte, opts Options) ([]byte, error) {
	ops, err := Parse(source)
	if err != nil {
		return nil, err
	}

	tapeSize := opts.TapeSize
	if tapeSize <= 0 {
		tapeSize = DefaultTapeSize
	}

	g := newGenerator(tapeSize)
	g.compile(ops)
	return g.render(), nil
}

// Parse parses and normalizes Brainfuck source. Non-command bytes are ignored
// (they are comments), adjacent +/- and >/< operations are merged, and simple
// clear loops become Clear. Empty loops are preserved because [] is an
// infinite loop while the current cell is nonzero.
func Parse(source []byte) ([]Op, error) {
	p := parser{src: source}
	ops, closed, err := p.parse()
	if err != nil {
		return nil, err
	}
	if closed {
		return nil, fmt.Errorf("unmatched ']' at byte %d", p.pos-1)
	}
	return optimize(ops), nil
}

type parser struct {
	src []byte
	pos int
}

func (p *parser) parse() ([]Op, bool, error) {
	var out []Op
	for p.pos < len(p.src) {
		switch p.src[p.pos] {
		case '+', '-':
			delta := 0
			for p.pos < len(p.src) && (p.src[p.pos] == '+' || p.src[p.pos] == '-') {
				if p.src[p.pos] == '+' {
					delta++
				} else {
					delta--
				}
				p.pos++
			}
			if delta != 0 {
				out = append(out, Op{Kind: Add, Arg: delta})
			}
		case '>', '<':
			delta := 0
			for p.pos < len(p.src) && (p.src[p.pos] == '>' || p.src[p.pos] == '<') {
				if p.src[p.pos] == '>' {
					delta++
				} else {
					delta--
				}
				p.pos++
			}
			if delta != 0 {
				out = append(out, Op{Kind: Move, Arg: delta})
			}
		case '.':
			out = append(out, Op{Kind: Output})
			p.pos++
		case ',':
			out = append(out, Op{Kind: Input})
			p.pos++
		case '[':
			open := p.pos
			p.pos++
			body, closed, err := p.parse()
			if err != nil {
				return nil, false, err
			}
			if !closed {
				return nil, false, fmt.Errorf("unmatched '[' at byte %d", open)
			}
			// An empty loop is not a no-op: [] repeats forever while the
			// current cell is nonzero. Keep it so codegen preserves that
			// behavior.
			out = append(out, Op{Kind: Loop, Body: body})
		case ']':
			p.pos++
			return out, true, nil
		default:
			p.pos++
		}
	}
	return out, false, nil
}

func optimize(ops []Op) []Op {
	out := make([]Op, 0, len(ops))
	for _, op := range ops {
		switch op.Kind {
		case Add, Move:
			if op.Arg == 0 {
				continue
			}
		case Loop:
			op.Body = optimize(op.Body)
			if len(op.Body) == 1 && op.Body[0].Kind == Add {
				delta := op.Body[0].Arg
				if delta == 1 || delta == -1 {
					op = Op{Kind: Clear}
				}
			}
		case Clear:
			if len(out) > 0 && out[len(out)-1].Kind == Clear {
				continue
			}
		}
		out = append(out, op)
	}
	return out
}

type block struct {
	name  string
	lines []string
}

type generator struct {
	blocks    []*block
	cur       *block
	nextBlock int
	nextTmp   int
	ptr       string
	tapeSize  int
}

func newGenerator(tapeSize int) *generator {
	g := &generator{tapeSize: tapeSize}
	g.cur = g.newBlock("start")
	return g
}

func (g *generator) newBlock(name string) *block {
	b := &block{name: name}
	g.blocks = append(g.blocks, b)
	g.cur = b
	return b
}

func (g *generator) emit(format string, args ...any) {
	g.cur.lines = append(g.cur.lines, fmt.Sprintf(format, args...))
}

func (g *generator) tmp(prefix string) string {
	t := fmt.Sprintf("%%%s%d", prefix, g.nextTmp)
	g.nextTmp++
	return t
}

func (g *generator) blockID() int {
	id := g.nextBlock
	g.nextBlock++
	return id
}

// compile emits the prologue and operation body.
func (g *generator) compile(ops []Op) {
	tape := g.tmp("tape")
	g.emit("%s =l alloc8 %d", tape, g.tapeSize)

	// alloc8 does not guarantee zeroed memory, so clear the tape explicitly.
	g.emit("%s =l call $memset(l %s, l 0, l %d)",
		g.tmp("ignored"), tape, g.tapeSize)

	g.ptr = tape
	g.gen(ops)
	g.emit("ret 0")
}

func (g *generator) render() []byte {
	var b strings.Builder
	b.WriteString("export function w $main() {\n")
	for _, blk := range g.blocks {
		fmt.Fprintf(&b, "@%s\n", blk.name)
		for _, line := range blk.lines {
			fmt.Fprintf(&b, "\t%s\n", line)
		}
	}
	b.WriteString("}\n")
	return []byte(b.String())
}

func (g *generator) gen(ops []Op) {
	for _, op := range ops {
		switch op.Kind {
		case Add:
			if op.Arg == 0 {
				continue
			}
			v := g.tmp("v")
			g.emit("%s =w loadub %s", v, g.ptr)
			v2 := g.tmp("v")
			g.emit("%s =w add %s, %d", v2, v, op.Arg)
			g.emit("storeb %s, %s", v2, g.ptr)
		case Move:
			if op.Arg == 0 {
				continue
			}
			p := g.tmp("p")
			g.emit("%s =l add %s, %d", p, g.ptr, op.Arg)
			g.ptr = p
		case Clear:
			g.emit("storeb 0, %s", g.ptr)
		case Output:
			v := g.tmp("v")
			g.emit("%s =w loadub %s", v, g.ptr)
			g.emit("call $putchar(w %s)", v)
		case Input:
			ch := g.tmp("ch")
			g.emit("%s =w call $getchar()", ch)
			eof := g.tmp("eof")
			g.emit("%s =w ceqw %s, -1", eof, ch)
			mask := g.tmp("mask")
			g.emit("%s =w xor %s, 1", mask, eof)
			val := g.tmp("val")
			g.emit("%s =w mul %s, %s", val, ch, mask)
			g.emit("storeb %s, %s", val, g.ptr)
		case Loop:
			g.genLoop(op.Body)
		}
	}
}

func (g *generator) genLoop(body []Op) {
	incomingBlock := g.cur.name
	incomingPtr := g.ptr
	id := g.blockID()
	headerName := fmt.Sprintf("loop%d", id)
	bodyName := fmt.Sprintf("body%d", id)
	doneName := fmt.Sprintf("done%d", id)

	g.emit("jmp @%s", headerName)
	header := g.newBlock(headerName)
	ptr := g.tmp("ptr")
	phiLine := len(header.lines)
	header.lines = append(header.lines, "")

	cell := g.tmp("cell")
	g.emit("%s =w loadub %s", cell, ptr)
	g.emit("jnz %s, @%s, @%s", cell, bodyName, doneName)

	g.newBlock(bodyName)
	g.ptr = ptr
	g.gen(body)
	endBlock := g.cur.name
	endPtr := g.ptr
	g.emit("jmp @%s", headerName)

	header.lines[phiLine] = fmt.Sprintf("%s =l phi @%s %s, @%s %s",
		ptr, incomingBlock, incomingPtr, endBlock, endPtr)

	g.cur = g.newBlock(doneName)
	g.ptr = ptr
}
