package host

import (
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"strings"

	"github.com/go-extras/godexer/diag"
)

// openScript prints a regular file.
const openScript = `if [ -e "$gdx_f" ] && [ ! -f "$gdx_f" ]; then gdx_fail ` + diag.WrongFileKind + ` "$gdx_f is not a regular file"; fi
cat "$gdx_f"`

// OpenFile implements Host. A script prints the file, and its output is
// read as it arrives: a slow reader slows the machine down.
func (m *posix) OpenFile(ctx context.Context, path string) (io.ReadCloser, error) {
	ctx, cancel := context.WithCancel(ctx)
	r, w := io.Pipe()
	go func() {
		_, err := m.fileWith(ctx, "gdx_f="+quote(operand(path))+"\n"+openScript, strings.NewReader(""), w)
		if err == nil {
			err = io.EOF
		}
		_ = w.CloseWithError(err)
	}()
	return &pipeFile{PipeReader: r, cancel: cancel}, nil
}

// receiveScript writes the standard input, or the file gdx_src of the
// machine, to the new file gdx_t next to the target. The new file has its
// permissions before it has its content. It is removed if the script fails
// or is ended.
const receiveScript = `gdx_stat "${gdx_t%/*}/." >/dev/null || exit 1
umask 077; set -C
exec 3> "$gdx_t" || exit 1
set +C
trap 'rm -f "$gdx_t"' EXIT
trap 'exit 1' HUP INT TERM
if [ -n "$gdx_owner" ]; then
set -- $(gdx_stat "$gdx_t"); [ "$4:$5" = "$gdx_owner" ] || chown "$gdx_owner" "$gdx_t" || exit 1
fi
chmod "$gdx_mode" "$gdx_t" || exit 1
if [ -n "$gdx_src" ]; then
[ -e "$gdx_src" ] || gdx_fail ` + diag.FileNotFound + ` "$gdx_src: no such file"
[ -f "$gdx_src" ] || gdx_fail ` + diag.WrongFileKind + ` "$gdx_src is not a regular file"
[ -r "$gdx_src" ] || gdx_fail ` + diag.PermissionDenied + ` "$gdx_src: permission denied"
cat "$gdx_src" >&3 || exit 1
else
cat >&3 || exit 1
fi
exec 3>&-
trap - EXIT HUP INT TERM`

// settleScript compares the new file gdx_t with the target gdx_f. It removes
// the new file if they are equal and prints "same"; otherwise the new file
// takes the place of the target. The size is compared first, because the
// input also ends if the connection is lost; -1 means that it is not known.
const settleScript = `trap 'rm -f "$gdx_t"' EXIT
trap 'exit 1' HUP INT TERM
if [ "$gdx_size" != -1 ]; then
set -- $(gdx_stat "$gdx_t"); [ "$2" = "$gdx_size" ] || gdx_fail ` + diag.FileError + ` 'the content did not arrive completely'
fi
if [ -n "$gdx_old" ] && cmp -s "$gdx_t" "$gdx_f"; then
rm -f "$gdx_t"; trap - EXIT HUP INT TERM
echo same; exit 0
fi
case $gdx_mode in 0*) ;; *) chmod "$gdx_mode" "$gdx_t" || exit 1;; esac
mv -f "$gdx_t" "$gdx_f" || exit 1
trap - EXIT HUP INT TERM
echo new`

// writeStream writes a file from a stream in two scripts. The first one
// receives the content into a new file, and the second one compares it and
// puts it in place. So the machine knows the size of the content before it
// replaces the target. old is the target.
func (m *posix) writeStream(ctx context.Context, f File, old *target) (bool, error) {
	mode, owner, have := f.newMode(), "", -1
	if e := old.entry; e != nil {
		owner, have = e.owner, int(e.mode&0o7777)
		if f.Permissions == nil {
			mode = have
		}
	}
	dir := "./"
	if i := strings.LastIndexByte(old.path, '/'); i >= 0 {
		dir = old.path[:i+1]
	}
	tmp := dir + ".godexer-" + rand.Text()
	var in io.Reader = strings.NewReader("")
	var sent *watched
	if f.SourceFile == "" {
		sent = &watched{r: f.Source}
		in = sent
	}
	_, err := m.fileWith(ctx, fmt.Sprintf("gdx_t=%s gdx_mode=%04o gdx_owner=%s gdx_src=%s\n%s",
		quote(tmp), mode, owner, quote(srcOperand(f.SourceFile)), receiveScript), in, nil)
	if sent != nil && sent.failure() != nil {
		m.discard(ctx, tmp)
		return false, sent.failure()
	}
	if err != nil {
		m.discard(ctx, tmp)
		return false, err
	}
	size := int64(-1)
	if sent != nil {
		size = sent.count()
	}
	oldFile := ""
	if old.entry != nil {
		oldFile = "1"
	}
	out, err := m.file(ctx, fmt.Sprintf("gdx_t=%s gdx_f=%s gdx_mode=%04o gdx_size=%d gdx_old=%s\n%s",
		quote(tmp), quote(old.path), mode, size, oldFile, settleScript), "")
	switch {
	case err != nil:
		return false, err
	case strings.TrimSpace(out) != "same":
		return true, nil
	case have == mode:
		return false, nil
	}
	if _, err := m.file(ctx, fmt.Sprintf("chmod %04o %s", mode, quote(old.path)), ""); err != nil {
		return false, err
	}
	return true, nil
}

func srcOperand(path string) string {
	if path == "" {
		return ""
	}
	return operand(path)
}

// discard removes the new file of a write that failed, if the script could
// not do that itself. The work goes on after a cancellation, for a short
// time.
func (m *posix) discard(ctx context.Context, tmp string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), stopGrace)
	defer cancel()
	_, _ = m.file(ctx, "rm -f "+quote(tmp), "")
}
