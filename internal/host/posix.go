package host

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-extras/godexer/diag"
)

// posix is a machine that is used through its shell "sh" and a few standard
// programs. Nothing is installed there.
//
// Every operation is a short script that reaches the shell on its standard
// input, followed by the input of the operation. So no value of a scenario is
// part of a command line, where other users of the machine could see it.
type posix struct {
	// run runs a program on the machine, like Host.Exec. output gets the
	// standard output if it is not nil.
	run func(ctx context.Context, args []string, input io.Reader, output io.Writer) (Exit, error)
	// refused explains why the machine did not run the script. raw is what
	// the program returned instead.
	refused func(raw Exit) error
}

// bootstrap reads a script from the standard input and runs it. The input has
// lines that others can have put there, the first argument as a line, the
// number of the lines of the script, the script, and the input of the
// operation. "read" takes single bytes, so the rest stays for the operation.
// A shell that gets a script with "sh -s" can read too much.
//
// The text has no line feed, no "!" and no single quote, because the shell of
// the user can be one that treats them in its own way.
const bootstrap = `while IFS= read -r gdx_l; do [ "$gdx_l" = "$1" ] && break; done; IFS= read -r gdx_n; ` +
	`gdx_e=$(printf "\n."); gdx_e=${gdx_e%.}; gdx_s=; ` +
	`while [ "${gdx_n:-0}" -gt 0 ] && IFS= read -r gdx_l; do gdx_s=$gdx_s$gdx_l$gdx_e; gdx_n=$((gdx_n-1)); done; ` +
	`eval "$gdx_s"`

// prelude defines what the scripts use. Each output starts with a line that
// says that what follows comes from the operation: a login script or sudo can
// write something before it. gdx_fail ends a script with a code of the
// language.
const prelude = `gdx_mark=$1
gdx_begin() { printf '%s ok\n' "$gdx_mark"; printf '%s ok\n' "$gdx_mark" >&2; }
gdx_fail() { printf '\n%s fail %s %s\n' "$gdx_mark" "$1" "$2" >&2; exit 1; }
`

// quote returns a word of the shell with this text.
func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// script runs a script with an input. Its outputs start at the mark. output
// gets the standard output if it is not nil.
func (m *posix) script(ctx context.Context, text string, input io.Reader, output io.Writer) (Exit, error) {
	mark := "gdx-" + rand.Text()
	text = prelude + text
	if !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	in := io.MultiReader(strings.NewReader(mark+"\n"+strconv.Itoa(strings.Count(text, "\n"))+"\n"+text), input)
	if output != nil {
		output = &afterMark{w: output, mark: []byte(mark + " ok\n")}
	}
	raw, err := m.run(ctx, []string{"sh", "-c", bootstrap, "sh", mark}, in, output)

	out := raw
	_, out.Stdout, _ = strings.Cut(raw.Stdout, mark+" ok\n")
	_, out.Stderr, out.Started = strings.Cut(raw.Stderr, mark+" ok\n")
	if rest, record, failed := strings.Cut(out.Stderr, "\n"+mark+" fail "); failed {
		return Exit{}, scriptError(record, rest)
	}
	if _, record, failed := strings.Cut(raw.Stderr, "\n"+mark+" fail "); failed {
		return Exit{}, scriptError(record, "")
	}
	if err != nil || out.Started {
		return out, err
	}
	return Exit{}, m.refused(raw)
}

// scriptError reads the record that gdx_fail writes. said is what the
// programs wrote before it.
func scriptError(record, said string) error {
	code, msg, _ := strings.Cut(strings.TrimSuffix(record, "\n"), " ")
	if msg == "" {
		msg = lastLine(said)
	}
	return &Error{Code: code, Msg: Decode(msg)}
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return lines[len(lines)-1]
}

// identifier matches the names of variables that a shell can set.
var identifier = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// reserved has variables that a shell does not let a script set, or that mean
// something to it.
var reserved = []string{
	"_", "BASHOPTS", "BASHPID", "DIRSTACK", "EUID", "FUNCNAME", "GROUPS", "IFS", "LINENO", "OLDPWD", "OPTIND", "PIPESTATUS",
	"PPID", "PWD", "RANDOM", "SECONDS", "SHELLOPTS", "SHLVL", "UID",
}

// Exec implements Host.
func (m *posix) Exec(ctx context.Context, p Process) (Exit, error) {
	var b strings.Builder
	b.WriteString("gdx_env=$(command -v env)\n")
	var other []string // variables that only the program "env" can set
	for _, name := range slices.Sorted(maps.Keys(p.Env)) {
		if identifier.MatchString(name) && !slices.Contains(reserved, name) {
			fmt.Fprintf(&b, "export %s=%s\n", name, quote(p.Env[name]))
			continue
		}
		if p.Private {
			return Exit{}, &Error{
				Code: diag.NoPrivateDelivery,
				Msg:  fmt.Sprintf("the variable %q cannot be set on this machine without showing its value", name),
			}
		}
		other = append(other, quote(name+"="+p.Env[name]))
	}
	if p.Dir != "" {
		fmt.Fprintf(&b, "cd %s 2>/dev/null || gdx_fail %s %s\n",
			quote(operand(p.Dir)), diag.StartFailed, quote("the working directory "+p.Dir+" cannot be used"))
	}
	if p.InputFile != "" {
		b.WriteString(inputScript(p.InputFile))
	}
	b.WriteString(findScript(p.Args[0]))
	b.WriteString(startScript)
	var args strings.Builder
	for _, arg := range p.Args[1:] {
		args.WriteString(" " + quote(arg))
	}
	if other != nil {
		// The program gets its path as the first argument.
		fmt.Fprintf(&b, `exec "$gdx_env" %s "$gdx_path"%s`, strings.Join(other, " "), &args)
	} else {
		fmt.Fprintf(&b, `if [ -n "$gdx_a" ]; then exec -a "$gdx_name" "$gdx_path"%s; else exec "$gdx_prog"%s; fi`, &args, &args)
	}
	b.WriteString("\ngdx_lost\n")
	var input io.Reader = strings.NewReader(p.Stdin)
	if p.Input != nil {
		input = p.Input
	}
	if p.InputFile != "" {
		input = strings.NewReader("")
	}
	return m.script(ctx, b.String(), input, p.Output)
}

// inputScript makes a file of the machine the standard input of the
// program, so that its bytes do not leave the machine.
func inputScript(path string) string {
	f := quote(operand(path))
	return fmt.Sprintf(`[ -e %[1]s ] || gdx_fail %[2]s %[3]s
[ -f %[1]s ] || gdx_fail %[4]s %[5]s
[ -r %[1]s ] || gdx_fail %[6]s %[7]s
exec <%[1]s
`, f, diag.FileNotFound, quote(path+": no such file"), diag.WrongFileKind, quote(path+" is not a regular file"),
		diag.PermissionDenied, quote(path+": permission denied"))
}

// operand returns a path that no program takes for an option.
func operand(path string) string {
	if strings.HasPrefix(path, "-") {
		return "./" + path
	}
	return path
}

// findScript searches a program by the rules of operations.md, section 3.1.
// It sets gdx_path to its path. The program gets its name as the first
// argument: with "exec -a" where the shell has it, and otherwise by the name
// in gdx_prog, unless the shell would find another file with that name. Then
// gdx_prog is the path too.
func findScript(name string) string {
	word, missing := quote(name), quote("no program "+name)
	start := "gdx_name=" + word + "\nif (exec -a gdx true) 2>/dev/null; then gdx_a=1; else gdx_a=; fi\n"
	if strings.Contains(name, "/") {
		return start + fmt.Sprintf("gdx_path=%s\n[ -e \"$gdx_path\" ] || gdx_fail %s %s\ngdx_prog=$gdx_path\n", word, diag.ProgramNotFound, missing)
	}
	return start + fmt.Sprintf(`gdx_path= gdx_prog=%s
set -f; IFS=:
for gdx_d in $PATH; do
case $gdx_d in /*) [ -f "$gdx_d/$gdx_prog" ] && [ -x "$gdx_d/$gdx_prog" ] && gdx_path=$gdx_d/$gdx_prog && break;; esac
done
set +f; unset IFS
[ -n "$gdx_path" ] || gdx_fail %s %s
case :$PATH:$gdx_prog in *:[!/]*:*|::*|*:-*) gdx_prog=$gdx_path;; esac
[ "$(command -v "$gdx_prog")" = "$gdx_path" ] || gdx_prog=$gdx_path
`, word, diag.ProgramNotFound, missing)
}

// startScript prepares the moment in which the program replaces the shell.
// If that fails, some shells go on with "execfail" and the others only run
// the trap. gdx_lost reports it in both cases.
const startScript = `gdx_lost() { trap - EXIT; gdx_fail ` + diag.StartFailed + `; }
shopt -s execfail 2>/dev/null
trap gdx_lost EXIT
gdx_begin
`

// ---------------------------------------------------------------------------
// Files

// files defines what the scripts for files use. gdx_stat prints the mode as a
// hexadecimal number, the size, the time of the last change, the owner, the
// group and the name. The option for the format is not part of POSIX.
const files = `LC_ALL=C; export LC_ALL
if stat -c %s / >/dev/null 2>&1; then gdx_stat() { stat -c '%f %s %Y %u %g %n' "$@"; }
else gdx_stat() { stat -f '%Xp %z %m %u %g %N' "$@"; }; fi
gdx_begin
`

// file runs a script for files. If it fails, the last line that a program
// wrote says why. The output is valid also then.
func (m *posix) file(ctx context.Context, text, input string) (string, error) {
	return m.fileWith(ctx, text, strings.NewReader(input), nil)
}

// fileWith is file with an input that can be large, and an output that can
// go to a writer.
func (m *posix) fileWith(ctx context.Context, text string, input io.Reader, output io.Writer) (string, error) {
	out, err := m.script(ctx, files+text, input, output)
	if known, ok := errors.AsType[*Error](err); ok && known.Code == diag.EndedBySignal {
		return "", &Error{Code: diag.FileError, Msg: known.Msg}
	}
	if err == nil && *out.Code != 0 {
		err = said(out)
	}
	return out.Stdout, err
}

// reasons has the ends of the messages that name an error of the file system,
// as the C library and the shells write them.
var reasons = []struct{ text, code string }{
	{"no such file or directory", diag.FileNotFound},
	{"no such file", diag.FileNotFound},
	{"nonexistent directory", diag.FileNotFound},
	{"directory nonexistent", diag.FileNotFound},
	{"permission denied", diag.PermissionDenied},
	{"operation not permitted", diag.PermissionDenied},
	{"not a directory", diag.WrongFileKind},
	{"is a directory", diag.WrongFileKind},
	{"not a regular file", diag.WrongFileKind},
}

// said finds the reason why a script ended with a failure.
func said(out Exit) error {
	msg := Decode(lastLine(out.Stderr))
	code := diag.FileError
	if *out.Code == 127 { // the shell did not find a program
		code = diag.StartFailed
	}
	for _, r := range reasons {
		if strings.HasSuffix(strings.ToLower(msg), r.text) {
			code = r.code
			break
		}
	}
	return &Error{Code: code, Msg: cmp.Or(msg, "the script for the file failed")}
}

// ReadFile implements Host.
func (m *posix) ReadFile(ctx context.Context, path string) (string, error) {
	text, err := m.file(ctx, "f="+quote(operand(path))+`
if [ -e "$f" ] && [ ! -f "$f" ] && [ ! -d "$f" ]; then
	echo "$f: not a regular file" >&2
	exit 1
fi
cat "$f"`, "")
	if err != nil {
		return "", err
	}
	if !utf8.ValidString(text) {
		return "", &Error{Code: diag.NotText, Msg: "the content of " + path + " is not valid UTF-8"}
	}
	return text, nil
}

// entry is a line of gdx_stat.
type entry struct {
	mode, size, modified int64
	owner                string // the numbers of the user and the group
}

// The kinds of files in a POSIX mode.
const (
	kindBits    = 0o170000
	regularFile = 0o100000
	directory   = 0o040000
	link        = 0o120000
)

// cutEntry takes the line about a file from the output of gdx_stat.
func cutEntry(out, name string) (e entry, rest string, ok bool) {
	fields := strings.SplitN(out, " ", 6)
	if len(fields) < 6 {
		return e, out, false
	}
	rest, ok = strings.CutPrefix(fields[5], name+"\n")
	if !ok {
		return e, out, false
	}
	var errs [3]error
	e.mode, errs[0] = strconv.ParseInt(fields[0], 16, 64)
	e.size, errs[1] = strconv.ParseInt(fields[1], 10, 64)
	e.modified, errs[2] = strconv.ParseInt(fields[2], 10, 64)
	e.owner = fields[3] + ":" + fields[4]
	return e, rest, cmp.Or(errs[0], errs[1], errs[2]) == nil
}

func (e entry) info(path, name string) Info {
	out := Info{
		Name: name, Path: path, Kind: "other",
		Modified: time.Unix(e.modified, 0).UTC(), Permissions: int(e.mode & 0o7777),
	}
	switch e.mode & kindBits {
	case regularFile:
		out.Kind, out.Size = "file", e.size
	case directory:
		out.Kind = "directory"
	case link:
		out.Kind = "link"
	}
	return out
}

func unreadable(what string) error {
	return &Error{Code: diag.FileError, Msg: "the machine described " + what + " in an unknown form"}
}

// Stat implements Host.
func (m *posix) Stat(ctx context.Context, path string) (Info, bool, error) {
	name := operand(path)
	text, err := m.file(ctx, "gdx_stat "+quote(name), "")
	if known, ok := errors.AsType[*Error](err); ok &&
		(known.Code == diag.FileNotFound || strings.HasSuffix(strings.ToLower(known.Msg), "not a directory")) {
		return Info{}, false, nil
	}
	if err != nil {
		return Info{}, false, err
	}
	e, _, ok := cutEntry(text, name)
	if !ok {
		return Info{}, false, unreadable(path)
	}
	return e.info(path, baseName(path)), true, nil
}

// baseName returns the last part of a path of the machine.
func baseName(path string) string {
	trimmed := strings.TrimRight(path, "/")
	if trimmed == "" {
		return "/"
	}
	return trimmed[strings.LastIndexByte(trimmed, '/')+1:]
}

// List implements Host.
func (m *posix) List(ctx context.Context, path string) ([]Info, error) {
	dir := quote(operand(path))
	// A glob that matches nothing stays as it is, so every name is tested.
	text, err := m.file(ctx, `[ -d `+dir+` ] || { gdx_stat `+dir+` >/dev/null && gdx_fail `+diag.WrongFileKind+` `+
		quote(path+" is not a directory")+`; exit 1; }
ls `+dir+` >/dev/null || exit 1
cd `+dir+` || exit 1
for gdx_f in * .*; do
case $gdx_f in .|..) continue;; esac
if [ -e "./$gdx_f" ] || [ -L "./$gdx_f" ]; then printf '%s\0' "$gdx_f"; fi
done`, "")
	if err != nil {
		return nil, err
	}
	names := strings.Split(text, "\x00")
	names = names[:len(names)-1]
	for _, name := range names {
		if !utf8.ValidString(name) {
			return nil, &Error{Code: diag.NotText, Msg: fmt.Sprintf("the name %q in %s is not valid UTF-8", name, path)}
		}
	}
	slices.Sort(names)
	out := make([]Info, 0, len(names))
	if len(names) == 0 {
		return out, nil
	}
	var b strings.Builder
	fmt.Fprintf(&b, "cd %s || exit 1\n", dir)
	for part := range slices.Chunk(names, 200) { // a command line has a limit
		b.WriteString("gdx_stat")
		for _, name := range part {
			b.WriteString(" " + quote("./"+name))
		}
		b.WriteString(" 2>/dev/null\n")
	}
	b.WriteString(":") // an entry can be gone
	if text, err = m.file(ctx, b.String(), ""); err != nil {
		return nil, err
	}
	prefix := path
	if !strings.HasSuffix(prefix, "/") {
		prefix += "/"
	}
	for _, name := range names {
		e, rest, ok := cutEntry(text, "./"+name)
		if !ok { // removed in the meantime
			continue
		}
		text = rest
		out = append(out, e.info(prefix+name, name))
	}
	if text != "" {
		return nil, unreadable("the entries of " + path)
	}
	return out, nil
}

// lookScript follows the symbolic links at the end of a path, and prints the
// path, what it is and, if it has the wanted size, its content. The file is
// opened in every case: whether the engine can read it must not depend on
// the content.
const lookScript = `gdx_n=0
while [ -L "$gdx_f" ]; do
gdx_n=$((gdx_n+1)); [ $gdx_n -le 40 ] || gdx_fail ` + diag.FileError + ` 'too many levels of symbolic links'
gdx_t=$(readlink "$gdx_f" && printf .) || exit 1
gdx_t=${gdx_t%??}
case $gdx_t in
/*) gdx_f=$gdx_t;;
*) case $gdx_f in */*) gdx_f=${gdx_f%/*}/$gdx_t;; *) gdx_f=./$gdx_t;; esac;;
esac
done
printf '%s\0' "$gdx_f"
gdx_stat "$gdx_f" || exit 1
[ -f "$gdx_f" ] || exit 0
cat < "$gdx_f" >/dev/null || exit 1
set -- $(gdx_stat "$gdx_f"); [ "$2" = "$gdx_size" ] && cat "$gdx_f"
:`

// target is the file that a path names after its links.
type target struct {
	path    string
	entry   *entry // nil if there is no such file
	content string // if it has the wanted size
}

func (m *posix) look(ctx context.Context, f File) (*target, error) {
	size := len(f.Content)
	if f.Source != nil || f.SourceFile != "" {
		size = -1 // the content is not printed
	}
	out, err := m.file(ctx, fmt.Sprintf("gdx_f=%s gdx_size=%d\n%s", quote(operand(f.Path)), size, lookScript), "")
	path, rest, found := strings.Cut(out, "\x00")
	if known, ok := errors.AsType[*Error](err); ok && known.Code == diag.FileNotFound && found {
		return &target{path: path}, nil
	}
	if err != nil {
		return nil, err
	}
	e, content, ok := cutEntry(rest, path)
	if !ok {
		return nil, unreadable(path)
	}
	if e.mode&kindBits != regularFile {
		return nil, &Error{Code: diag.WrongFileKind, Msg: path + " is not a regular file"}
	}
	return &target{path: path, entry: &e, content: content}, nil
}

// WriteFile implements Host.
func (m *posix) WriteFile(ctx context.Context, f File) (bool, error) {
	old, err := m.look(ctx, f)
	if err != nil {
		return false, err
	}
	if f.Source != nil || f.SourceFile != "" {
		return m.writeStream(ctx, f, old)
	}
	mode, owner, same := f.newMode(), "", false
	if e := old.entry; e != nil {
		owner = e.owner
		have := int(e.mode & 0o7777)
		if f.Permissions == nil {
			mode = have
		}
		if same = e.size == int64(len(f.Content)) && old.content == f.Content; same && have == mode {
			return false, nil
		}
	}
	if same {
		_, err = m.file(ctx, fmt.Sprintf("chmod %04o %s", mode, quote(old.path)), "")
	} else {
		_, err = m.file(ctx, fmt.Sprintf("gdx_f=%s gdx_mode=%04o gdx_owner=%s gdx_size=%d\n%s",
			quote(old.path), mode, owner, len(f.Content), replaceScript), f.Content)
	}
	return err == nil, err
}

// replaceScript writes the standard input to a file next to the target and
// renames it, so that nobody sees a part of the content. The file has its
// permissions before it has its content. The size is compared, because the
// input also ends if the connection is lost.
const replaceScript = `case $gdx_f in */*) gdx_d=${gdx_f%/*}/;; *) gdx_d=./;; esac
gdx_stat "$gdx_d." >/dev/null || exit 1
gdx_t=$gdx_d.godexer-$gdx_mark
umask 077; set -C
exec 3> "$gdx_t" || exit 1
set +C
trap 'rm -f "$gdx_t"' EXIT
if [ -n "$gdx_owner" ]; then
set -- $(gdx_stat "$gdx_t"); [ "$4:$5" = "$gdx_owner" ] || chown "$gdx_owner" "$gdx_t" || exit 1
fi
chmod "$gdx_mode" "$gdx_t" || exit 1
cat >&3 || exit 1
exec 3>&-
set -- $(gdx_stat "$gdx_t"); [ "$2" = "$gdx_size" ] || gdx_fail ` + diag.FileError + ` 'the content did not arrive completely'
case $gdx_mode in 0*) ;; *) chmod "$gdx_mode" "$gdx_t" || exit 1;; esac
mv -f "$gdx_t" "$gdx_f" || exit 1
trap - EXIT`
