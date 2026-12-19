package cmdline

import (
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"

	"github.com/go-extras/godexer/internal/ir"
	"github.com/go-extras/godexer/internal/types"
)

// Help prints what the declarations of a scenario say. command is the text
// that starts the scenario, and source returns the text of a file by its
// name.
func Help(w io.Writer, p *ir.Program, command string, source func(name string) string) {
	var primary *ir.Param
	// The plan has the parameters in the order of their evaluation, and
	// help in the order of their declaration.
	inputs := make([]*ir.Param, len(p.Inputs))
	for _, in := range p.Inputs {
		inputs[slices.Index(p.Params.Type.FieldNames(), in.Var.Name)] = in
		if in.Primary {
			primary = in
		}
	}
	if p.Doc != "" {
		fmt.Fprintf(w, "%s\n\n", strings.TrimSpace(p.Doc))
	}
	usage := "Usage:\n  " + command + " [options]"
	if primary != nil {
		form := primary.Var.Name
		if primary.Var.Type.Kind == types.List {
			form += "..."
		}
		if primary.Default != nil {
			form = "[" + form + "]"
		}
		usage += " " + form
	}
	fmt.Fprintln(w, usage)

	if primary != nil {
		fmt.Fprintln(w, "\nArgument:")
		describe(w, primary.Var.Name, primary, source)
	}
	fmt.Fprintln(w, "\nOptions:")
	for _, in := range inputs {
		if in == primary {
			continue
		}
		name := "--" + in.Var.Name
		if in.Var.Type.Kind == types.Map {
			name += " key=value"
		}
		describe(w, name, in, source)
	}
	fmt.Fprintf(w, "  --%s path\n      Read arguments from a YAML or JSON file.\n", argsFile)
	var secrets, sessions []*ir.Need
	for _, n := range p.Needs {
		if n.Session == "" {
			secrets = append(secrets, n)
		} else {
			sessions = append(sessions, n)
		}
	}
	if secrets != nil {
		fmt.Fprintf(w, "  --%s name=VARIABLE\n      Take a secret from an environment variable.\n", secretEnv)
		fmt.Fprintf(w, "  --%s name=path\n      Take a secret from a file.\n", secretFile)
	}
	fmt.Fprintf(w, "  -h, --%s\n      Print this text.\n", help)
	needs(w, "Secrets", secrets, func(n *ir.Need) string { return n.Var.Type.String() })
	needs(w, "Sessions", sessions, func(n *ir.Need) string { return n.Session })
}

// needs lists the secrets or the sessions that a scenario requires.
func needs(w io.Writer, title string, list []*ir.Need, typ func(*ir.Need) string) {
	if list == nil {
		return
	}
	fmt.Fprintf(w, "\n%s:\n", title)
	for _, n := range list {
		fmt.Fprintf(w, "  %s  (%s)\n", n.Var.Name, typ(n))
		docLines(w, n.Doc)
	}
}

func docLines(w io.Writer, doc string) {
	for line := range strings.Lines(doc) {
		if line = strings.TrimSpace(line); line != "" {
			fmt.Fprintln(w, "      "+line)
		}
	}
}

// lineBreak is a line break between the parts of an expression.
var lineBreak = regexp.MustCompile(`\s*\n\s*`)

func describe(w io.Writer, name string, in *ir.Param, source func(string) string) {
	notes := []string{in.Var.Type.String()}
	if in.Default == nil {
		notes = append(notes, "required")
	} else {
		at := in.Default.Base().Span
		text := source(at.File)[at.Start.Offset:at.End.Offset]
		notes = append(notes, "default "+lineBreak.ReplaceAllString(text, " "))
	}
	if fileOnly(in) {
		notes = append(notes, "only with --"+argsFile)
	}
	fmt.Fprintf(w, "  %s  (%s)\n", name, strings.Join(notes, ", "))
	docLines(w, in.Doc)
}
