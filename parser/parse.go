package parser

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/ugurkorkmaz/qbe-go/builder"
	"github.com/ugurkorkmaz/qbe-go/ir"
)

// parseError is the recoverable error type used inside the parser.
// Parse catches it and stores it in Parser.err.
type parseError struct {
	line int
	msg  string
}

func (e parseError) Error() string {
	return fmt.Sprintf("line %d: %s", e.line, e.msg)
}

// Parser turns QBE text into IR.
//
// globals maps symbol names to indexes in the globals list. locals maps the
// textual names %x to IR references for the current function. types is the
// module type table; typeNames maps :name to its index.
type Parser struct {
	lexer *Lexer
	tok   Token

	// Module-level state.
	globals   map[string]uint32
	data      []*ir.Data
	types     []ir.Type
	typeNames map[string]uint32

	// State for the function currently being parsed.
	builder    *builder.Builder
	locals     map[string]ir.Ref
	blocks     map[string]*ir.Block
	params     []pendingParam
	paramsDone bool
	retCls     ir.Class
	retTy      int // type index for an aggregate return, or -1
	retVoid    bool

	// Debug metadata for the current function.
	debugFiles  []string
	debugFile   uint32
	debugLine   uint32
	debugColumn uint32
	hasDebugLoc bool

	err error
}

// pendingParam stores a function parameter until the entry block exists.
// typ >= 0 means an aggregate parameter; env means a QBE environment value.
type pendingParam struct {
	cls  ir.Class
	typ  int
	env  bool
	name string
}

// NewParser prepares a parser over the complete input string.
func NewParser(input string) *Parser {
	p := &Parser{
		lexer:     NewLexer(input),
		globals:   make(map[string]uint32),
		typeNames: make(map[string]uint32),
		locals:    make(map[string]ir.Ref),
		blocks:    make(map[string]*ir.Block),
	}
	p.tok = p.lexer.Lex()
	return p
}

// Err returns the first parse error encountered by Parse.
func (p *Parser) Err() error {
	return p.err
}

// failf aborts the current parse with a source line number. Parse recovers
// this panic and exposes it through Err.
func (p *Parser) failf(format string, args ...any) {
	panic(parseError{line: p.tok.Line, msg: fmt.Sprintf(format, args...)})
}

// expect consumes a token of the required kind or reports a syntax error.
func (p *Parser) expect(kind TokenKind) Token {
	tok := p.tok
	if tok.Kind != kind {
		p.failf("expected %v, got %v (%q)", kind, tok.Kind, tok.Val)
	}
	p.next()
	return tok
}

// next reads the next token and reports lexer errors immediately.
func (p *Parser) next() {
	p.tok = p.lexer.Lex()
	if p.tok.Kind == TokError {
		p.failf("%s", p.tok.Val)
	}
}

// Parse reads the complete input and returns all functions.
//
// It supports export markers, functions, data, type definitions, and
// optional thread/local data. Parse errors are recovered into Err; callers
// must check Err even when functions were returned.
func (p *Parser) Parse() (funcs []*ir.Function) {
	defer func() {
		if r := recover(); r != nil {
			if e, ok := r.(parseError); ok {
				p.err = e
				return
			}
			panic(r)
		}
	}()

	var exported, thread, common bool
	var section, sectionFlags string
	reset := func() {
		exported, thread, common = false, false, false
		section, sectionFlags = "", ""
	}
	for p.tok.Kind != TokEOF {
		switch p.tok.Kind {
		case TokExport:
			exported = true
			p.next()
		case TokFunction:
			if thread || common {
				p.failf("only data may have thread/common linkage")
			}
			f := p.parseFunction(exported)
			f.Section, f.SectionFlags = section, sectionFlags
			funcs = append(funcs, f)
			reset()
		case TokData:
			p.parseData(exported, thread, common)
			d := p.data[len(p.data)-1]
			d.Section, d.SectionFlags = section, sectionFlags
			reset()
		case TokType:
			if exported || thread || common || section != "" {
				p.failf("type definition cannot have linkage")
			}
			p.parseTypeDef()
		case TokSection:
			p.next()
			name := p.tok
			p.expect(TokString)
			section = name.Val
			if p.tok.Kind == TokString {
				sectionFlags = p.tok.Val
				p.next()
			}
		case TokIdent:
			switch p.tok.Val {
			case "thread":
				thread = true
				p.next()
			case "dbgfile":
				p.next()
				name := p.tok
				p.expect(TokString)
				p.addDebugFile(name.Val)
			case "common":
				common = true
				p.next()
			default:
				p.failf("unexpected top-level token %v (%q)", p.tok.Kind, p.tok.Val)
			}
		default:
			p.failf("unexpected top-level token %v (%q)", p.tok.Kind, p.tok.Val)
		}
	}
	for _, f := range funcs {
		f.Types = append([]ir.Type(nil), p.types...)
	}
	return funcs
}

// addDebugFile interns a dbgfile path and makes it the current debug file.
func (p *Parser) addDebugFile(name string) {
	for i, path := range p.debugFiles {
		if path == name {
			p.debugFile = uint32(i + 1)
			return
		}
	}
	p.debugFiles = append(p.debugFiles, name)
	p.debugFile = uint32(len(p.debugFiles))
}

func (p *Parser) debugLoc() ir.DebugLoc {
	return ir.DebugLoc{File: p.debugFile, Line: p.debugLine, Column: p.debugColumn}
}

// GetGlobals returns symbol names ordered by their RSym index.
func (p *Parser) GetGlobals() []string {
	names := make([]string, len(p.globals))
	for name, idx := range p.globals {
		names[idx] = name
	}
	return names
}

// GetData returns the data definitions parsed so far.
func (p *Parser) GetData() []*ir.Data {
	return p.data
}

// registerGlobal assigns a stable index to a symbol name if it is new.
func (p *Parser) registerGlobal(name string) {
	if _, ok := p.globals[name]; !ok {
		p.globals[name] = uint32(len(p.globals))
	}
}

// getGlobal returns an RSym reference, registering the name on first use.
func (p *Parser) getGlobal(name string) ir.Ref {
	p.registerGlobal(name)
	return ir.Ref{Kind: ir.RSym, Val: p.globals[name]}
}

// parseFunction parses a signature and body.
//
// Return class syntax is optional:
//
//	function w $f(...)       // scalar return
//	function :type $f(...)   // aggregate return through a pointer
//	function $f(...)         // void return
//
// A trailing "..." marks a variadic function definition.
func (p *Parser) parseFunction(exported bool) *ir.Function {
	p.expect(TokFunction)

	retCls := ir.Kx
	retTy := -1
	if p.tok.Kind == TokColon {
		retTy = p.parseTypeRef()
	} else if p.tok.Kind == TokIdent && isClass(p.tok.Val) {
		retCls = p.parseClass()
	}

	nameTok := p.tok
	p.expect(TokGlobal)

	p.builder = builder.NewBuilder(nameTok.Val)
	p.builder.Func.RetCls = retCls
	p.builder.Func.RetTy = retTy
	p.builder.Func.RetVoid = retCls == ir.Kx && retTy < 0
	p.locals = make(map[string]ir.Ref)
	p.blocks = make(map[string]*ir.Block)
	p.params = nil
	p.paramsDone = false
	p.retCls = retCls
	p.retTy = retTy
	p.retVoid = retCls == ir.Kx && retTy < 0

	variadic := false
	p.expect(TokLParen)
	for p.tok.Kind != TokRParen {
		if p.tok.Kind == TokIdent && p.tok.Val == "..." {
			p.next()
			variadic = true
			break
		}
		pp := pendingParam{typ: -1}
		if p.tok.Kind == TokIdent && p.tok.Val == "env" {
			p.next()
			pp.env = true
			pp.cls = ir.Kl
		} else if p.tok.Kind == TokColon {
			pp.typ = p.parseTypeRef()
			pp.cls = ir.Kl
		} else {
			pp.cls = p.parseClass()
		}
		pp.name = p.tok.Val
		p.expect(TokLocal)
		p.params = append(p.params, pp)
		if p.tok.Kind == TokComma {
			p.next()
		}
	}
	p.expect(TokRParen)

	p.expect(TokLBrace)
	for p.tok.Kind != TokRBrace {
		switch p.tok.Kind {
		case TokBlock:
			p.parseBlock()
		case TokEOF:
			p.failf("unexpected end of file in function %s", nameTok.Val)
		default:
			p.parseInstruction()
		}
	}
	p.expect(TokRBrace)

	if len(p.builder.Func.Blocks) == 0 {
		p.failf("function %s has no blocks", nameTok.Val)
	}

	f := p.builder.Build()
	f.Exported = exported
	f.RetCls = retCls
	f.RetTy = retTy
	f.RetVoid = retCls == ir.Kx && retTy < 0
	f.Variadic = variadic
	f.DebugFiles = append([]string(nil), p.debugFiles...)
	return f
}

// isClass reports whether name is a scalar QBE class letter.
func isClass(name string) bool {
	switch name {
	case "w", "l", "s", "d", "b", "h", "sb", "ub", "sh", "uh":
		return true
	}
	return false
}

// parseClass consumes and returns a scalar class (w/l/s/d/b/h and QBE 1.3
// sub-word types). Sub-word parameters and returns are word-based values with
// only their low bits defined, so they use the word class at the ABI boundary.
func (p *Parser) parseClass() ir.Class {
	name := p.tok.Val
	p.expect(TokIdent)
	switch name {
	case "w", "sb", "ub", "sh", "uh":
		return ir.Kw
	case "l":
		return ir.Kl
	case "s":
		return ir.Ks
	case "d":
		return ir.Kd
	case "b":
		return ir.Kb
	case "h":
		return ir.Kh
	}
	p.failf("unknown class %q", name)
	return ir.Kw
}

// parseBlock starts a new basic block.
//
// QBE allows an empty block to fall through to the next label, so if the
// previous block has no terminator we connect it with an unconditional jump.
// Parameters are created only once, in the first block.
func (p *Parser) parseBlock() {
	name := p.tok.Val
	p.expect(TokBlock)
	blk := p.getOrCreateBlock(name)

	// QBE allows falling through from a block that has no explicit
	// terminator into the next block.
	if cur := p.builder.CurBlock(); cur != nil && cur != blk && cur.Jmp.Type == ir.Jxxx {
		cur.Jmp = ir.Jump{Type: ir.Jjmp, Arg: ir.Undef}
		cur.S1 = blk
		cur.S2 = nil
	}

	p.builder.SetBlock(blk)

	if !p.paramsDone {
		for _, pp := range p.params {
			var ref ir.Ref
			if pp.env {
				ref = p.builder.Tmp(pp.name, ir.Kl)
				p.builder.Ins(ir.Opare, ir.Kl, ref, ir.Undef, ir.Undef, ir.Undef)
			} else if pp.typ >= 0 {
				ref = p.builder.Tmp(pp.name, ir.Kl)
				p.builder.Ins(ir.Oparc, ir.Kl, ref,
					ir.Ref{Kind: ir.RType, Val: uint32(pp.typ)}, ir.Undef, ir.Undef)
			} else {
				ref = p.builder.Param(pp.cls, pp.name)
			}
			p.locals[pp.name] = ref
		}
		p.paramsDone = true
	}
}

// currentBlock returns the block receiving instructions, or reports an
// error when an instruction appears before the first @label.
func (p *Parser) currentBlock() *ir.Block {
	if p.builder.CurBlock() == nil {
		p.failf("instruction outside of a basic block")
	}
	return p.builder.CurBlock()
}

// localOrCreate returns the stable IR reference for a textual %name.
// QBE text is normally SSA, but a forward reference (for example a phi
// argument defined later) creates the reference early. The class is filled in
// when the definition is parsed; conflicting classes are an error.
func (p *Parser) localOrCreate(name string, cls ir.Class) ir.Ref {
	if ref, ok := p.locals[name]; ok {
		if ref.IsTmp() {
			f := p.builder.Func
			if int(ref.Val) < len(f.Temps) {
				if f.Temps[ref.Val].Cls == ir.Kx {
					f.Temps[ref.Val].Cls = cls
				} else if cls != ir.Kx && f.Temps[ref.Val].Cls != cls {
					p.failf("temporary %%%s used with conflicting classes %s and %s", name, f.Temps[ref.Val].Cls, cls)
				}
			}
		}
		return ref
	}
	ref := p.builder.Tmp(name, cls)
	p.locals[name] = ref
	return ref
}

// parseInstruction parses one assignment or statement.
//
// Assignment:
//
//	%dst =w add %a, %b
//	%dst =:type call $f(...)
//
// Statements:
//
//	storew %v, %p
//	blit %src, %dst, 11
//	vastart %vp
//	call $f(...)
//	ret %v | ret
//	jmp @target
//	jnz %cond, @true, @false
func (p *Parser) parseInstruction() {
	line := p.tok.Line
	block := p.builder.CurBlock()
	start := 0
	if block != nil {
		start = len(block.Ins)
	}
	defer func() {
		if block == nil {
			return
		}
		for i := start; i < len(block.Ins); i++ {
			if block.Ins[i].Line == 0 {
				block.Ins[i].Line = uint32(line)
			}
			if p.hasDebugLoc {
				block.Ins[i].Debug = p.debugLoc()
			}
		}
		if p.hasDebugLoc && block.Jmp.Type != ir.Jxxx {
			block.Jmp.Debug = p.debugLoc()
		}
	}()

	if p.tok.Kind == TokLocal {
		targetName := p.tok.Val
		p.next()
		p.expect(TokEqual)

		cls := ir.Kx
		aggTy := -1
		if p.tok.Kind == TokColon {
			aggTy = p.parseTypeRef()
			cls = ir.Kl
		} else {
			cls = p.parseClass()
		}

		opName := p.tok.Val
		p.expect(TokIdent)

		switch opName {
		case "phi":
			if aggTy >= 0 {
				p.failf("phi cannot produce an aggregate")
			}
			p.parsePhi(targetName, cls)
			return
		case "call":
			p.parseCall(targetName, cls, aggTy)
			return
		}
		if aggTy >= 0 {
			p.failf("aggregate result is only valid for call")
		}

		op, ok := lookupOp(opName)
		if !ok {
			p.failf("unknown instruction %q", opName)
		}

		result := p.localOrCreate(targetName, cls)
		args := p.parseArgs()
		p.currentBlock()
		insCls := cls
		if operandCls, ok := comparisonOperandClass(op); ok {
			insCls = operandCls
		}
		p.builder.Ins(op, insCls, result, argAt(args, 0), argAt(args, 1), argAt(args, 2))
		p.locals[targetName] = result
		return
	}

	if p.tok.Kind == TokRet {
		p.next()
		if p.retTy >= 0 {
			if p.tok.Kind != TokLocal && p.tok.Kind != TokGlobal && p.tok.Kind != TokNumber &&
				!(p.tok.Kind == TokIdent && p.tok.Val == "undef") {
				p.failf("aggregate function must return a pointer")
			}
			ref := p.parseRef()
			p.currentBlock()
			p.builder.RetAgg(ref)
			return
		}
		if p.tok.Kind == TokLocal || p.tok.Kind == TokGlobal || p.tok.Kind == TokNumber ||
			(p.tok.Kind == TokIdent && (p.tok.Val == "undef" || p.tok.Val == "thread")) {
			if p.retVoid {
				p.failf("void function cannot return a value")
			}
			ref := p.parseRef()
			p.currentBlock()
			p.builder.Ret(p.retCls, ref)
			return
		}
		if !p.retVoid {
			// Frontends may leave an unreachable join block with a bare
			// "ret" in a value-returning function. Keep it as a void return;
			// reachability cleanup removes such blocks before code emission.
		}
		p.currentBlock()
		p.builder.RetVoid()
		return
	}

	if p.tok.Kind != TokIdent {
		p.failf("expected instruction, got %v (%q)", p.tok.Kind, p.tok.Val)
	}

	opName := p.tok.Val
	switch opName {
	case "call":
		p.next()
		p.parseCall("", ir.Kx, -1)
		return
	case "jmp":
		p.next()
		name := p.tok.Val
		p.expect(TokBlock)
		p.currentBlock()
		p.builder.Jmp(p.getOrCreateBlock(name))
		return
	case "jnz":
		p.next()
		arg := p.parseRef()
		p.expect(TokComma)
		tname := p.tok.Val
		p.expect(TokBlock)
		p.expect(TokComma)
		fname := p.tok.Val
		p.expect(TokBlock)
		p.currentBlock()
		p.builder.Jnz(arg, p.getOrCreateBlock(tname), p.getOrCreateBlock(fname))
		return
	case "store", "storeb", "storeh", "storew", "storel", "stores", "stored":
		p.next()
		op, _ := lookupOp(opName)
		args := p.parseArgs()
		if len(args) != 2 {
			p.failf("%s expects 2 arguments", opName)
		}
		p.currentBlock()
		p.builder.Ins(op, ir.Kx, ir.Undef, args[0], args[1], ir.Undef)
		return
	case "blit":
		p.next()
		args := p.parseArgs()
		if len(args) != 3 {
			p.failf("blit expects 3 arguments")
		}
		p.currentBlock()
		p.builder.Ins(ir.Oblit, ir.Kx, ir.Undef, args[0], args[1], args[2])
		return
	case "vastart":
		p.next()
		args := p.parseArgs()
		if len(args) != 1 {
			p.failf("vastart expects 1 argument")
		}
		p.currentBlock()
		p.builder.Ins(ir.Ovastart, ir.Kx, ir.Undef, args[0], ir.Undef, ir.Undef)
		return
	case "hlt":
		p.next()
		p.currentBlock()
		p.currentBlock().Jmp = ir.Jump{Type: ir.Jhlt}
		return
	case "dbgloc":
		p.next()
		p.debugLine = uint32(p.parseUint())
		p.debugColumn = 0
		if p.tok.Kind == TokComma {
			p.next()
			p.debugColumn = uint32(p.parseUint())
		}
		p.hasDebugLoc = true
		return
	}

	p.failf("unknown statement %q", opName)
}

// argAt returns the n-th parsed argument, or Undef when it is absent.
func argAt(args []ir.Ref, n int) ir.Ref {
	if n < len(args) {
		return args[n]
	}
	return ir.Undef
}

// parsePhi parses "%x =w phi @a %v1, @b %v2".
//
// The result name is registered before arguments are parsed, so a phi can
// refer to values defined later in the function (common in loop headers).
// A comma is required before the next @block; without it, the @block is the
// next basic block, not another phi argument.
func (p *Parser) parsePhi(targetName string, cls ir.Class) {
	result := p.localOrCreate(targetName, cls)
	// Register the destination before parsing arguments so self-references
	// and forward references resolve to the same temporary.
	p.locals[targetName] = result

	var args []ir.Ref
	var blks []*ir.Block
	for p.tok.Kind == TokBlock {
		name := p.tok.Val
		p.expect(TokBlock)
		arg := p.parseRef()
		args = append(args, arg)
		blks = append(blks, p.getOrCreateBlock(name))
		if p.tok.Kind != TokComma {
			break
		}
		p.next()
		if p.tok.Kind != TokBlock {
			p.failf("expected a phi block after ','")
		}
	}
	if len(args) == 0 {
		p.failf("phi requires at least one argument")
	}
	p.currentBlock()
	p.currentBlock().Phis = append(p.currentBlock().Phis, &ir.Phi{
		To:   result,
		Cls:  cls,
		Args: args,
		Blks: blks,
	})
}

// parseCall parses a call and its arguments.
//
// Supported argument forms:
//
//	w %x        scalar, typed
//	:type %p    aggregate, passed as a pointer to the value
//	env %e      QBE environment argument (x9)
//	...         marker: the following arguments are variadic
//
// An aggregate result is represented by a pointer temp; the ABI allocates a
// frame blob and fills it with the returned value.
func (p *Parser) parseCall(targetName string, cls ir.Class, aggTy int) {
	p.currentBlock()
	target := p.parseRef()
	p.expect(TokLParen)

	for p.tok.Kind != TokRParen {
		if p.tok.Kind == TokIdent && p.tok.Val == "..." {
			p.next()
			p.builder.Ins(ir.Oargv, ir.Kx, ir.Undef, ir.Undef, ir.Undef, ir.Undef)
			if p.tok.Kind == TokComma {
				p.next()
			}
			continue
		}
		if p.tok.Kind == TokIdent && p.tok.Val == "env" {
			p.next()
			arg := p.parseRef()
			p.builder.Ins(ir.Oarge, ir.Kl, ir.Undef, arg, ir.Undef, ir.Undef)
			if p.tok.Kind == TokComma {
				p.next()
			} else if p.tok.Kind != TokRParen {
				p.failf("expected ',' or ')' in call arguments")
			}
			continue
		}
		if p.tok.Kind == TokColon {
			ty := p.parseTypeRef()
			arg := p.parseRef()
			p.builder.Ins(ir.Oargc, ir.Kl, ir.Undef,
				ir.Ref{Kind: ir.RType, Val: uint32(ty)}, arg, ir.Undef)
			if p.tok.Kind == TokComma {
				p.next()
			} else if p.tok.Kind != TokRParen {
				p.failf("expected ',' or ')' in call arguments")
			}
			continue
		}

		argCls := ir.Kx
		if p.tok.Kind == TokIdent && isClass(p.tok.Val) {
			argCls = p.parseClass()
		}
		arg := p.parseRef()
		if argCls == ir.Kx {
			argCls = p.refClass(arg)
		}
		p.builder.Ins(ir.Oarg, argCls, ir.Undef, arg, ir.Undef, ir.Undef)
		if p.tok.Kind == TokComma {
			p.next()
		} else if p.tok.Kind != TokRParen {
			p.failf("expected ',' or ')' in call arguments")
		}
	}
	p.expect(TokRParen)

	p.currentBlock()
	aggArg := ir.Undef
	if aggTy >= 0 {
		aggArg = ir.Ref{Kind: ir.RType, Val: uint32(aggTy)}
		cls = ir.Kl
	}
	if targetName != "" {
		result := p.localOrCreate(targetName, cls)
		p.builder.Ins(ir.Ocall, cls, result, target, aggArg, ir.Undef)
		p.locals[targetName] = result
	} else {
		p.builder.Ins(ir.Ocall, ir.Kx, ir.Undef, target, aggArg, ir.Undef)
	}
}

// comparisonOperandClass returns the class of the values being compared.
// The result is always a word; "%c =w ceql %a, %b" compares two longs even
// though the assignment class is w. This distinction is required by the
// backend.
func comparisonOperandClass(op ir.Opcode) (ir.Class, bool) {
	switch op {
	case ir.Oceqw, ir.Ocnew, ir.Ocsltw, ir.Ocslew, ir.Ocsgtw, ir.Ocsgew,
		ir.Ocugew, ir.Ocugtw, ir.Oculew, ir.Ocultw:
		return ir.Kw, true
	case ir.Oceql, ir.Ocnel, ir.Ocsltl, ir.Ocslel, ir.Ocsgtl, ir.Ocsgel,
		ir.Ocugel, ir.Ocugtl, ir.Oculel, ir.Ocultl:
		return ir.Kl, true
	case ir.Oceqs, ir.Ocnes, ir.Oclts, ir.Ocles, ir.Ocgts, ir.Ocges, ir.Ocos, ir.Ocuos:
		return ir.Ks, true
	case ir.Oceqd, ir.Ocned, ir.Ocltd, ir.Ocled, ir.Ocgtd, ir.Ocged, ir.Ocod, ir.Ocuod:
		return ir.Kd, true
	}
	return ir.Kx, false
}

// refClass infers a class for untyped call arguments. Typed arguments should
// always be preferred; constants have no intrinsic integer/float class.
func (p *Parser) refClass(ref ir.Ref) ir.Class {
	switch ref.Kind {
	case ir.RTmp:
		if int(ref.Val) < len(p.builder.Func.Temps) {
			return p.builder.Func.Temps[ref.Val].Cls
		}
	case ir.RCon, ir.RInt:
		return ir.Kw
	case ir.RSym:
		return ir.Kl
	}
	return ir.Kw
}

// parseArgs reads a comma-separated list of references.
func (p *Parser) parseArgs() []ir.Ref {
	var args []ir.Ref
	for {
		args = append(args, p.parseRef())
		if p.tok.Kind != TokComma {
			break
		}
		p.next()
	}
	return args
}

// parseRef parses one value:
//
//	%local       stable local reference
//	$global      symbol reference
//	123 / 0x10   constant table reference
//	d_1.5 / s_2  float/double literal bits
//	undef        no value
//	thread $x    thread-local address lookup
func (p *Parser) parseRef() ir.Ref {
	switch p.tok.Kind {
	case TokLocal:
		name := p.tok.Val
		p.next()
		if ref, ok := p.locals[name]; ok {
			return ref
		}
		// Forward reference (common in phi arguments): create the stable
		// name -> temporary mapping now and fill in its class later.
		ref := p.builder.Tmp(name, ir.Kx)
		p.locals[name] = ref
		return ref
	case TokGlobal:
		name := p.tok.Val
		p.next()
		return p.getGlobal(name)
	case TokNumber:
		val, err := parseBits(p.tok.Val)
		if err != nil {
			p.failf("invalid number %q", p.tok.Val)
		}
		p.next()
		return p.builder.Con(val)
	case TokIdent:
		val := p.tok.Val
		if val == "extern" {
			// QBE permits an "extern" qualifier before a global symbol. The
			// target already treats symbols without a local definition as
			// external, so the qualifier does not need a separate IR flag.
			p.next()
			return p.parseRef()
		}
		if val == "thread" {
			p.next()
			if p.tok.Kind == TokIdent && p.tok.Val == "extern" {
				p.next()
			}
			nameTok := p.tok
			p.expect(TokGlobal)
			sym := p.getGlobal(nameTok.Val)
			tmp := p.builder.Tmp("tls", ir.Kl)
			p.builder.Ins(ir.Otlsaddr, ir.Kl, tmp, sym, ir.Undef, ir.Undef)
			return tmp
		}
		if val == "undef" {
			p.next()
			return ir.Undef
		}
		if strings.HasPrefix(val, "d_") {
			f, err := strconv.ParseFloat(strings.TrimPrefix(val, "d_"), 64)
			if err != nil {
				p.failf("invalid double literal %q", val)
			}
			p.next()
			return p.builder.Con(math.Float64bits(f))
		}
		if strings.HasPrefix(val, "s_") {
			f, err := strconv.ParseFloat(strings.TrimPrefix(val, "s_"), 32)
			if err != nil {
				p.failf("invalid float literal %q", val)
			}
			p.next()
			return p.builder.Con(uint64(math.Float32bits(float32(f))))
		}
	}
	p.failf("expected value, got %v (%q)", p.tok.Kind, p.tok.Val)
	return ir.Undef
}

// getOrCreateBlock returns a block by name, creating it without changing the
// current insertion block. This is important for forward jumps: parsing
// "jmp @later" must not start emitting into @later.
func (p *Parser) getOrCreateBlock(name string) *ir.Block {
	if b, ok := p.blocks[name]; ok {
		return b
	}
	f := p.builder.Func
	b := &ir.Block{Name: name, Id: f.NBlk}
	f.NBlk++
	f.Blocks = append(f.Blocks, b)
	if f.Start == nil {
		f.Start = b
	}
	p.blocks[name] = b
	return b
}

// parseTypeDef parses a named QBE type:
//
//	type :point = align 8 { w, w }
//
// The type is appended to Parser.types and registered in typeNames.
func (p *Parser) parseTypeDef() {
	p.expect(TokType)
	p.expect(TokColon)
	name := p.tok.Val
	p.expect(TokIdent)
	p.expect(TokEqual)

	var explicitAlign uint
	if p.tok.Kind == TokIdent && p.tok.Val == "align" {
		p.next()
		explicitAlign = uint(p.parseUint())
	}

	ty := ir.Type{Name: name, Align: explicitAlign}
	p.parseTypeBody(&ty)

	idx := len(p.types)
	p.types = append(p.types, ty)
	p.typeNames[name] = uint32(idx)
	p.layoutType(idx)
}

// parseTypeRef consumes a ":name" type reference and returns its index.
func (p *Parser) parseTypeRef() int {
	p.expect(TokColon)
	name := p.tok.Val
	p.expect(TokIdent)
	idx, ok := p.typeNames[name]
	if !ok {
		p.failf("unknown type :%s", name)
	}
	return int(idx)
}

// parseTypeBody reads the fields between { and }.
//
// Field forms:
//
//	w, w 3          primitive and array fields
//	:other, :other 4 nested type and array of nested types
//	{ w, w }        anonymous nested aggregate
//	0               opaque/dark type marker
//
// Counts are stored in Field.Count; layout is computed later.
func (p *Parser) parseTypeBody(ty *ir.Type) {
	p.expect(TokLBrace)
	for p.tok.Kind != TokRBrace {
		if p.tok.Kind == TokEOF {
			p.failf("unexpected end of file in type definition")
		}

		var f ir.Field
		switch p.tok.Kind {
		case TokLBrace:
			f.Type = ir.FTyp
			f.Len = uint64(p.parseAnonType())
			f.Count = p.parseOptionalCount()
		case TokColon:
			f.Type = ir.FTyp
			f.Len = uint64(p.parseTypeRef())
			f.Count = p.parseOptionalCount()
		case TokIdent:
			name := p.tok.Val
			p.next()
			var kind ir.FieldKind
			switch name {
			case "b":
				kind = ir.Fb
			case "h":
				kind = ir.Fh
			case "w":
				kind = ir.Fw
			case "l":
				kind = ir.Fl
			case "s":
				kind = ir.Fs
			case "d":
				kind = ir.Fd
			default:
				p.failf("unknown field type %q", name)
			}
			f.Type = kind
			f.Count = p.parseOptionalCount()
			f.Len = f.Count
		case TokNumber:
			// QBE uses "{ N }" as an opaque/dark type marker with N bytes.
			ty.IsDark = true
			ty.Size = p.parseUint()
			if p.tok.Kind == TokComma {
				p.next()
			}
			continue
		default:
			p.failf("unexpected token in type body: %v (%q)", p.tok.Kind, p.tok.Val)
		}
		if f.Count == 0 {
			f.Count = 1
		}
		ty.Fields = append(ty.Fields, f)
		if p.tok.Kind == TokComma {
			p.next()
		}
	}
	p.expect(TokRBrace)
}

// parseAnonType parses an unnamed aggregate field and returns its type index.
func (p *Parser) parseAnonType() int {
	idx := len(p.types)
	p.types = append(p.types, ir.Type{})
	var ty ir.Type
	p.parseTypeBody(&ty)
	p.types[idx] = ty
	p.layoutType(idx)
	return idx
}

// parseOptionalCount reads a field repeat count. Missing count means 1.
func (p *Parser) parseOptionalCount() uint64 {
	if p.tok.Kind == TokNumber {
		return p.parseUint()
	}
	return 1
}

// parseUint parses an unsigned decimal/hex token and consumes it.
func (p *Parser) parseUint() uint64 {
	val, err := strconv.ParseUint(p.tok.Val, 0, 64)
	if err != nil {
		p.failf("invalid number %q", p.tok.Val)
	}
	p.next()
	return val
}

// fieldSizeAlign returns the size and alignment of one field element.
func fieldSizeAlign(f *ir.Field, types []ir.Type) (uint64, uint) {
	switch f.Type {
	case ir.Fb:
		return 1, 1
	case ir.Fh:
		return 2, 2
	case ir.Fw, ir.Fs:
		return 4, 4
	case ir.Fl, ir.Fd:
		return 8, 8
	case ir.FTyp:
		if int(f.Len) < len(types) {
			t := &types[f.Len]
			return t.Size, t.Align
		}
	}
	return 0, 1
}

// layoutType computes field offsets and the final size/alignment.
//
// Example:
//
//	{ b, s }         offset 0: byte, offset 4: float, size 8
//	{ l, b, w }      offset 0: long, offset 8: byte, offset 12: word
//	                 size 16, align 8
//
// The layout follows normal C-like alignment: each field starts at a multiple
// of its alignment, and the total size is rounded up to the type alignment.
func (p *Parser) layoutType(idx int) {
	ty := &p.types[idx]
	if ty.IsDark {
		if ty.Align == 0 {
			ty.Align = 1
		}
		return
	}

	align := ty.Align
	if align == 0 {
		align = 1
	}
	var off uint64
	for i := range ty.Fields {
		f := &ty.Fields[i]
		sz, fa := fieldSizeAlign(f, p.types)
		if fa > align {
			align = fa
		}
		off = (off + uint64(fa) - 1) &^ (uint64(fa) - 1)
		f.Offset = off
		off += sz * f.Count
	}
	ty.Align = align
	ty.Size = (off + uint64(align) - 1) &^ (uint64(align) - 1)
}

// parseData parses a data definition. thread=true marks it as TLS.
//
// Examples:
//
//	data $s = { b "hello", b 0 }
//	thread data $counter = align 4 { w 0 }
func (p *Parser) parseData(exported bool, thread bool, common bool) {
	p.expect(TokData)
	nameTok := p.tok
	p.expect(TokGlobal)
	p.registerGlobal(nameTok.Val)

	p.expect(TokEqual)
	align := uint64(0)
	if p.tok.Kind == TokIdent && p.tok.Val == "align" {
		p.next()
		align = p.parseUint()
		if align == 0 || align&(align-1) != 0 {
			p.failf("invalid data alignment %d", align)
		}
	}
	p.expect(TokLBrace)

	d := &ir.Data{Label: nameTok.Val, Exported: exported, Thread: thread, Common: common, Align: align}
	for p.tok.Kind != TokRBrace {
		if p.tok.Kind == TokEOF {
			p.failf("unexpected end of file in data definition")
		}
		typ := p.tok.Val
		p.expect(TokIdent)
		if typ != "b" && typ != "h" && typ != "w" && typ != "l" && typ != "s" && typ != "d" && typ != "z" {
			p.failf("unknown data item type %q", typ)
		}

		for {
			item := ir.DataItem{Type: typ}
			switch typ {
			case "z":
				item.Value = p.parseDataNumber()
			case "b", "h", "w", "l", "s", "d":
				switch p.tok.Kind {
				case TokString:
					if typ != "b" {
						p.failf("string literal is only valid for b data items")
					}
					item.String = p.tok.Val
					item.IsString = true
					p.next()
				case TokNumber:
					item.Value = p.parseDataNumber()
				case TokGlobal:
					item.Label = p.tok.Val
					p.next()
					if p.tok.Kind == TokPlus {
						p.next()
						item.Value = p.parseDataNumber()
					}
				case TokIdent:
					if typ != "s" && typ != "d" {
						p.failf("expected data value, got %v (%q)", p.tok.Kind, p.tok.Val)
					}
					item.Value = p.parseDataFloat(typ)
				default:
					p.failf("expected data value, got %v (%q)", p.tok.Kind, p.tok.Val)
				}
			}
			d.Items = append(d.Items, item)
			if p.tok.Kind != TokComma && p.tok.Kind != TokRBrace {
				continue
			}
			break
		}
		if p.tok.Kind == TokComma {
			p.next()
		}
	}
	p.expect(TokRBrace)
	if common {
		if thread {
			p.failf("common data cannot be thread-local")
		}
		if _, ok := d.CommonSize(); !ok {
			p.failf("common data must be entirely zero-initialized")
		}
	}
	p.data = append(p.data, d)
}

// parseBits parses a decimal or hexadecimal bit pattern. Values above
// MaxInt64 are accepted as their two's-complement representation, since QBE
// printers emit unsigned constants for negative bit patterns.
func parseBits(text string) (uint64, error) {
	if strings.HasPrefix(text, "-") {
		v, err := strconv.ParseInt(text, 0, 64)
		return uint64(v), err
	}
	if v, err := strconv.ParseUint(text, 0, 64); err == nil {
		return v, nil
	}
	v, err := strconv.ParseInt(text, 0, 64)
	return uint64(v), err
}

// parseDataNumber parses and consumes a data value.
func (p *Parser) parseDataNumber() int64 {
	val, err := parseBits(p.tok.Val)
	if err != nil {
		p.failf("invalid number %q", p.tok.Val)
	}
	p.next()
	return int64(val)
}

// parseDataFloat parses a QBE float/double constant (for example s_1.5 or
// d_inf) and returns its bit pattern.
func (p *Parser) parseDataFloat(typ string) int64 {
	text := p.tok.Val
	bits := 64
	if typ == "s" {
		bits = 32
	}
	prefix := "d_"
	if typ == "s" {
		prefix = "s_"
	}
	if !strings.HasPrefix(text, prefix) {
		p.failf("invalid %s literal %q", typ, text)
	}
	f, err := strconv.ParseFloat(strings.TrimPrefix(text, prefix), bits)
	if err != nil {
		p.failf("invalid %s literal %q", typ, text)
	}
	p.next()
	if typ == "s" {
		return int64(math.Float32bits(float32(f)))
	}
	return int64(math.Float64bits(f))
}

// lookupOp maps a textual QBE operation to its IR opcode. It returns false for
// unknown names so the parser can report a useful error instead of silently
// emitting a NOP.
func lookupOp(name string) (ir.Opcode, bool) {
	switch name {
	case "add":
		return ir.Oadd, true
	case "sub":
		return ir.Osub, true
	case "mul":
		return ir.Omul, true
	case "div":
		return ir.Odiv, true
	case "udiv":
		return ir.Oudiv, true
	case "rem":
		return ir.Orem, true
	case "urem":
		return ir.Ourem, true
	case "neg":
		return ir.Oneg, true
	case "and":
		return ir.Oand, true
	case "or":
		return ir.Oor, true
	case "xor":
		return ir.Oxor, true
	case "sar":
		return ir.Osar, true
	case "shr":
		return ir.Oshr, true
	case "shl":
		return ir.Oshl, true

	case "ceqw":
		return ir.Oceqw, true
	case "cnew":
		return ir.Ocnew, true
	case "csltw":
		return ir.Ocsltw, true
	case "cslew":
		return ir.Ocslew, true
	case "csgtw":
		return ir.Ocsgtw, true
	case "csgew":
		return ir.Ocsgew, true
	case "cugew":
		return ir.Ocugew, true
	case "cugtw":
		return ir.Ocugtw, true
	case "culew":
		return ir.Oculew, true
	case "cultw":
		return ir.Ocultw, true
	case "ceql":
		return ir.Oceql, true
	case "cnel":
		return ir.Ocnel, true
	case "csltl":
		return ir.Ocsltl, true
	case "cslel":
		return ir.Ocslel, true
	case "csgtl":
		return ir.Ocsgtl, true
	case "csgel":
		return ir.Ocsgel, true
	case "cugel":
		return ir.Ocugel, true
	case "cugtl":
		return ir.Ocugtl, true
	case "culel":
		return ir.Oculel, true
	case "cultl":
		return ir.Ocultl, true
	case "ceqs":
		return ir.Oceqs, true
	case "cnes":
		return ir.Ocnes, true
	case "clts":
		return ir.Oclts, true
	case "cles":
		return ir.Ocles, true
	case "cgts":
		return ir.Ocgts, true
	case "cges":
		return ir.Ocges, true
	case "cos":
		return ir.Ocos, true
	case "cuos":
		return ir.Ocuos, true
	case "ceqd":
		return ir.Oceqd, true
	case "cned":
		return ir.Ocned, true
	case "cltd":
		return ir.Ocltd, true
	case "cled":
		return ir.Ocled, true
	case "cgtd":
		return ir.Ocgtd, true
	case "cged":
		return ir.Ocged, true
	case "cod":
		return ir.Ocod, true
	case "cuod":
		return ir.Ocuod, true

	case "load", "loadw", "loadl", "loads", "loadd":
		return ir.Oload, true
	case "loadsb":
		return ir.Oloadsb, true
	case "loadub":
		return ir.Oloadub, true
	case "loadsh":
		return ir.Oloadsh, true
	case "loaduh":
		return ir.Oloaduh, true
	case "loadsw":
		return ir.Oloadsw, true
	case "loaduw":
		return ir.Oloaduw, true

	case "store":
		return ir.Ostorel, true
	case "storeb":
		return ir.Ostoreb, true
	case "storeh":
		return ir.Ostoreh, true
	case "storew":
		return ir.Ostorew, true
	case "storel":
		return ir.Ostorel, true
	case "stores":
		return ir.Ostores, true
	case "stored":
		return ir.Ostored, true

	case "extsb":
		return ir.Oextsb, true
	case "extub":
		return ir.Oextub, true
	case "extsh":
		return ir.Oextsh, true
	case "extuh":
		return ir.Oextuh, true
	case "extsw":
		return ir.Oextsw, true
	case "extuw":
		return ir.Oextuw, true
	case "exts":
		return ir.Oexts, true
	case "truncd":
		return ir.Otruncd, true
	case "stosi":
		return ir.Ostosi, true
	case "stoui":
		return ir.Ostoui, true
	case "dtosi":
		return ir.Odtosi, true
	case "dtoui":
		return ir.Odtoui, true
	case "swtof":
		return ir.Oswtof, true
	case "uwtof":
		return ir.Ouwtof, true
	case "sltof":
		return ir.Osltof, true
	case "ultof":
		return ir.Oultof, true
	case "cast":
		return ir.Ocast, true

	case "alloc4":
		return ir.Oalloc4, true
	case "alloc8":
		return ir.Oalloc8, true
	case "alloc16":
		return ir.Oalloc16, true
	case "vaarg":
		return ir.Ovaarg, true
	case "vastart":
		return ir.Ovastart, true
	case "copy":
		return ir.Ocopy, true
	}
	return ir.Oxxx, false
}
