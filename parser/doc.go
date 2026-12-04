// Package parser reads QBE's textual SSA language.
//
// Parse is intentionally error-friendly: syntax errors are recovered into
// Parser.Err instead of escaping as panics. The caller must check Err before
// using the returned functions.
//
// Example:
//
//	p := parser.NewParser(src)
//	funcs := p.Parse()
//	if err := p.Err(); err != nil {
//		return err
//	}
//
// Parsed input is already in SSA form. It may contain explicit phi nodes,
// so the CLI uses analysis.Prepare instead of analysis.SSA.
package parser
