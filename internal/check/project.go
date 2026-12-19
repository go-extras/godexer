package check

import (
	"errors"
	"slices"
	"strings"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/ir"
	"github.com/go-extras/godexer/syntax"
)

// Sources returns the text of a file of a project. The name of a file is its
// path from the root of the project, with "/" between its parts. An error
// that wraps ErrOutside or ErrTooLarge gets its own code.
type Sources func(name string) (string, error)

// ErrOutside means that a file lies outside the root of the project once
// symbolic links were followed (gdx.md, section 13.2).
var ErrOutside = errors.New("the file lies outside the root of the project")

// ErrTooLarge means that a file, or the files of a project together, exceed
// a limit of size (portability.md, section 18).
var ErrTooLarge = errors.New("the file is too large")

// project holds the files that the entry file reaches (gdx.md, section
// 13.2).
type project struct {
	read  Sources
	files map[string]*file
	// syntax has the errors of syntax, and diags those of the check.
	syntax diag.List
	diags  diag.List
}

// file is a module of a project.
type file struct {
	name string
	tree *syntax.File
	refs []*reference
	// checker is set when the file was checked, also if it has errors.
	checker *checker
}

// reference is a path that names another file.
type reference struct {
	path   *syntax.String
	target *file // nil if there is no such file, or if the path is part of a cycle
	// name is that of the file of a resource or an external template, and
	// text the parsed template.
	name    string
	content string
	found   bool
	text    *syntax.String
}

func (f *file) reference(path *syntax.String) *reference {
	for _, r := range f.refs {
		if r.path == path {
			return r
		}
	}
	return nil
}

// Check checks a scenario together with the files that it uses. entry is the
// name of its file. The program is valid if the list has no errors.
func Check(entry string, read Sources) (*ir.Program, diag.List) {
	p := &project{read: read, files: make(map[string]*file)}
	text, err := read(entry)
	if err != nil {
		return nil, diag.List{{Span: diag.Span{File: entry}, Code: diag.ModuleNotFound, Message: err.Error()}}
	}
	first := p.add(entry, text)
	if len(p.syntax) > 0 {
		p.syntax.Sort()
		return nil, p.syntax
	}
	p.cycles()
	p.module(first)
	for _, f := range p.files {
		p.module(f) // the rest of a cycle
	}
	p.diags.Sort()
	return first.checker.program, p.diags
}

// add parses a file and loads the files that it names.
func (p *project) add(name, text string) *file {
	tree, diags := syntax.ParseFile(name, text)
	p.syntax = append(p.syntax, diags...)
	f := &file{name: name, tree: tree}
	p.files[name] = f
	if tree == nil {
		return f
	}
	for _, path := range paths(tree) {
		r := &reference{path: path}
		f.refs = append(f.refs, r)
		at, err := resolvePath(name, path)
		if err != nil {
			p.report(f, path, diag.InvalidPath, err.Error())
			continue
		}
		if r.target = p.files[at]; r.target != nil {
			continue
		}
		text, err := p.read(at)
		if err != nil {
			p.readError(f, path, at, err)
			continue
		}
		r.target = p.add(at, text)
	}
	p.static(f)
	return f
}

// static loads the resources and the external templates of a file.
func (p *project) static(f *file) {
	load := func(path *syntax.String) *reference {
		r := &reference{path: path}
		f.refs = append(f.refs, r)
		var err error
		if r.name, err = resolvePath(f.name, path); err != nil {
			p.report(f, path, diag.InvalidPath, err.Error())
			return r
		}
		if r.content, err = p.read(r.name); err != nil {
			p.readError(f, path, r.name, err)
			return r
		}
		r.found = true
		return r
	}
	for _, d := range f.tree.Decls {
		switch d := d.(type) {
		case *syntax.Resources:
			for _, a := range d.Assets {
				load(a.Path)
			}
		case *syntax.Template:
			if d.Source == nil {
				continue
			}
			if r := load(d.Source); r.found {
				var diags diag.List
				r.text, diags = syntax.ParseText(r.name, r.content)
				p.syntax = append(p.syntax, diags...)
			}
		}
	}
}

// readError reports that the file name, which a path names, cannot be read.
func (p *project) readError(f *file, path *syntax.String, name string, err error) {
	code := diag.ModuleNotFound
	switch {
	case errors.Is(err, ErrOutside):
		code = diag.InvalidPath
	case errors.Is(err, ErrTooLarge):
		code = diag.FileTooLarge
	}
	p.report(f, path, code, "the file "+name+" cannot be read: "+err.Error())
}

func (p *project) report(f *file, at syntax.Node, code, msg string) {
	r := at.Position()
	p.diags = append(p.diags, diag.Diagnostic{
		Span: diag.Span{File: f.name, Start: r.Start, End: r.End}, Code: code, Message: msg,
	})
}

// resolvePath returns the name of the file that a path in another file
// names.
func resolvePath(from string, path *syntax.String) (string, error) {
	text, _ := path.Plain()
	if !strings.HasPrefix(text, "./") && !strings.HasPrefix(text, "../") {
		return "", errors.New(`a path starts with "./" or "../"`)
	}
	dir := strings.Split(from, "/")
	dir = dir[:len(dir)-1]
	for part := range strings.SplitSeq(text, "/") {
		switch part {
		case "":
			return "", errors.New("the path has an empty part")
		case ".":
		case "..":
			if len(dir) == 0 {
				return "", errors.New("the path leaves the root of the project")
			}
			dir = dir[:len(dir)-1]
		default:
			dir = append(slices.Clone(dir), part)
		}
	}
	return strings.Join(dir, "/"), nil
}

// cycles reports every reference that is part of a cycle of files, and cuts
// it.
func (p *project) cycles() {
	var cyclic []*reference
	for _, f := range p.files {
		for _, r := range f.refs {
			if r.target != nil && r.target.reaches(f, make(map[*file]bool)) {
				p.report(f, r.path, diag.DependencyCycle, f.name+" uses itself through "+r.target.name)
				cyclic = append(cyclic, r)
			}
		}
	}
	for _, r := range cyclic {
		r.target = nil
	}
}

func (f *file) reaches(goal *file, seen map[*file]bool) bool {
	if f == goal {
		return true
	}
	if seen[f] {
		return false
	}
	seen[f] = true
	return slices.ContainsFunc(f.refs, func(r *reference) bool { return r.target != nil && r.target.reaches(goal, seen) })
}

// module checks a file, if this was not done before. The files that it uses
// are checked when they are needed.
func (p *project) module(f *file) *file {
	if f.checker == nil {
		f.checker = newChecker(p, f)
		f.checker.file(f.tree)
		p.diags = append(p.diags, f.checker.diags...)
	}
	return f
}

// at returns the checked file that a path of this file names, or nil.
func (f *file) at(p *project, path *syntax.String) *file {
	if r := f.reference(path); r != nil && r.target != nil {
		return p.module(r.target)
	}
	return nil
}

// paths returns the paths of other scenario files in a file.
func paths(f *syntax.File) []*syntax.String {
	var out []*syntax.String
	for _, d := range f.Imports {
		out = append(out, d.Path)
	}
	add := func(steps []syntax.Step) {
		walkSteps(steps, func(s syntax.Step) {
			if x, ok := s.(*syntax.Invoke); ok && x.Path != nil {
				out = append(out, x.Path)
			}
		})
	}
	add(f.Steps)
	for _, d := range f.Decls {
		if h, ok := d.(*syntax.Handler); ok {
			add(h.Steps)
		}
	}
	return out
}
