package host

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-extras/godexer/diag"
)

// Network performs the network operations of the extension godexer/http
// (spec/network.md) on a machine. NetworkOf gives one for every Host.
type Network interface {
	// Request sends a request and returns the answer. The answer is also
	// valid with an error of the code DataTooLarge.
	Request(ctx context.Context, r Request) (Response, error)
	// Download makes a file have the content of a URL, and reports whether
	// it changed the file.
	Download(ctx context.Context, d Download) (bool, error)
	// Plan is Download in a dry run: it changes nothing and sends no
	// request. It reports whether Download would change the file, or nil
	// if that depends on the content of the URL.
	Plan(ctx context.Context, d Download) (*bool, error)
}

// NetworkOf returns the network of a machine. A Host that is no Network uses
// the program curl through its Exec.
func NetworkOf(h Host) Network {
	if n, ok := h.(Network); ok {
		return n
	}
	return curl{h}
}

// Transfer has what every network operation has.
type Transfer struct {
	URL      string
	Headers  map[string]string
	User     string
	Password *string // nil for none
	CA       string  // certificates as PEM text, or ""
	// ConnectTimeout limits the time to reach the server; 0 for no limit.
	ConnectTimeout time.Duration
	// Redirects is how many redirections are followed.
	Redirects int
	// Private says that the URL is sensitive: no message may hold it.
	Private bool
}

// Request is a request with an answer.
type Request struct {
	Transfer
	Operation string // the name of the operation, as http.get
	Method    string // GET, POST, PUT, PATCH or DELETE
	// Body is the body of the request, or nil for none. BodyFile and
	// BodySource replace it.
	Body *string
	// BodyFile is the path of a file of the machine whose content is the
	// body, or "". Its bytes do not leave the machine.
	BodyFile string
	// BodySource is a reader whose bytes are the body, or nil. Its length is
	// not known before the end, so HTTP/1.1 sends it in chunks. If a Read
	// fails, the request is ended and Request returns the error of the Read.
	BodySource io.Reader
	// Upload is the path of a file on the machine whose content is the body,
	// or "".
	Upload string
	// MaxBody is the largest body that the answer can hold, or -1 if the
	// body is not wanted.
	MaxBody int64
}

// Response is the answer to a request.
type Response struct {
	Status  *int // nil for a scheme without a status
	Headers map[string]string
	Body    string
}

// Download is a file to fetch.
type Download struct {
	Transfer
	To          string // the path of the file
	SHA256      string // the wanted digest in lower case, or ""
	Permissions *int
}

// HTTP reports whether a URL has the scheme http or https.
func HTTP(u string) bool {
	parsed, err := url.Parse(u)
	return err == nil && (strings.EqualFold(parsed.Scheme, "http") || strings.EqualFold(parsed.Scheme, "https"))
}

// curl is the network of a Host that has the program curl (curl 7.76.0 or
// later; spec/network.md, section 3). Every value reaches curl in a
// configuration that it reads from a named pipe in a private directory,
// never on a command line and never from a file: a script that is killed
// leaves no secret on the disk of the machine.
type curl struct{ h Host }

// prepare is the part that both scripts share. It defines gdx_fail, makes a
// private directory gdx_t that the script removes at its end, and reads
// the configuration from the standard input into the variable gdx_cfg. The
// configuration ends at an empty line; the rest of the input stays for
// curl. gdx_conf makes the named pipe gdx_t/c and writes gdx_cfg into it in
// the background, for curl --config; the builtin printf puts no value on a
// command line. The first argument is the directory in which gdx_t is
// made, or "" for the one of temporary files; the second one is the
// certificates of "ca".
const prepare = `gdx_fail() { printf 'F %s %s\n' "$1" "$2"; exit 0; }
command -v curl >/dev/null 2>&1 || gdx_fail ` + diag.StartFailed + ` 'the machine has no program curl'
umask 077
if [ -n "$1" ]; then gdx_t=$(mktemp -d "$1.godexer-XXXXXXXX" 2>/dev/null)
else gdx_t=$(mktemp -d 2>/dev/null); fi
[ -n "$gdx_t" ] || gdx_fail ` + diag.PermissionDenied + ` 'no private directory can be made for the transfer'
gdx_p= gdx_w=
trap '[ -z "$gdx_w" ] || kill "$gdx_w" 2>/dev/null; rm -rf "$gdx_t"' EXIT
trap '[ -z "$gdx_p" ] || kill "$gdx_p" 2>/dev/null; exit 143' HUP INT TERM
gdx_cfg=$(while IFS= read -r gdx_l && [ -n "$gdx_l" ]; do printf '%s\n' "$gdx_l"; done)
if [ -n "$2" ]; then printf '%s' "$2" > "$gdx_t/ca"; gdx_cfg="$gdx_cfg
cacert = \"$gdx_t/ca\""; fi
gdx_conf() {
mkfifo "$gdx_t/c" || gdx_fail ` + diag.PermissionDenied + ` 'no private pipe can be made for the transfer'
{ printf '%s\n' "$gdx_cfg" > "$gdx_t/c"; } &
gdx_w=$!
}
: > "$gdx_t/h"; : > "$gdx_t/w"; : > "$gdx_t/e"
exec 3<&0
gdx_size() { wc -c < "$1" | tr -d ' '; }
`

// requestScript performs a request. Its arguments after those of prepare
// are the largest body, or -1 if the body is not wanted; 1 if the request
// has a body; the path of a file to upload, or ""; the path of a file whose
// content is the body, or "" if the rest of the input is the body; and 1 if
// the script gives the length of that file in the header Content-Length.
// curl reads the body in pieces (-T -). It writes "C", the exit code of curl
// and the status; then the length of the headers and the headers; then the
// length of the body and the body, or the length and "-" if the body is too
// large or not wanted.
const requestScript = prepare + `gdx_max=$3 gdx_data=$4 gdx_up=$5 gdx_in=$6 gdx_len=$7
for gdx_f in "$gdx_up" "$gdx_in"; do
[ -n "$gdx_f" ] || continue
[ -e "$gdx_f" ] || gdx_fail ` + diag.FileNotFound + ` "$gdx_f does not exist"
[ -f "$gdx_f" ] || gdx_fail ` + diag.WrongFileKind + ` "$gdx_f is not a regular file"
[ -r "$gdx_f" ] || gdx_fail ` + diag.PermissionDenied + ` "$gdx_f cannot be read"
done
if [ -n "$gdx_in" ]; then
exec 3< "$gdx_in" || gdx_fail ` + diag.PermissionDenied + ` "$gdx_in cannot be read"
[ "$gdx_len" != 1 ] || gdx_cfg="$gdx_cfg
header = \"Content-Length: $(gdx_size "$gdx_in")\"
header = \"Transfer-Encoding:\""
fi
: > "$gdx_t/b"
gdx_o=$gdx_t/b; [ "$gdx_max" -ge 0 ] || gdx_o=/dev/null
gdx_conf
if [ "$gdx_data" = 1 ]; then
curl -q --config "$gdx_t/c" -D "$gdx_t/h" -o "$gdx_o" -w '%{response_code}' -T - <&3 > "$gdx_t/w" 2> "$gdx_t/e" &
else
curl -q --config "$gdx_t/c" -D "$gdx_t/h" -o "$gdx_o" -w '%{response_code}' < /dev/null > "$gdx_t/w" 2> "$gdx_t/e" &
fi
gdx_p=$!
wait "$gdx_p"; gdx_r=$?; gdx_p=
cat "$gdx_t/e" >&2
printf 'C %s %s\n' "$gdx_r" "$(cat "$gdx_t/w")"
gdx_size "$gdx_t/h"; cat "$gdx_t/h"
gdx_n=$(gdx_size "$gdx_t/b")
if [ "$gdx_max" -ge 0 ] && [ "$gdx_n" -le "$gdx_max" ]; then printf '%s\n' "$gdx_n"; cat "$gdx_t/b"
else printf '%s -\n' "$gdx_n"; fi
`

// downloadScript fetches a file. Its arguments after those of prepare are
// the path of the file after its links, the digest or "", the permissions
// as an octal number or "", and 1 if the status must be from 200 to 299. It
// writes "C", the exit code of curl and the status, if the transfer failed;
// otherwise "D" and 1 if it changed the file, or 0.
const downloadScript = `if stat -c %s / >/dev/null 2>&1; then gdx_stat() { stat -c '%f %u:%g' "$1"; }
else gdx_stat() { stat -f '%Xp %u:%g' "$1"; }; fi
gdx_digest() {
if command -v sha256sum >/dev/null 2>&1; then sha256sum < "$1" | awk '{print $1}'
elif command -v shasum >/dev/null 2>&1; then shasum -a 256 < "$1" | awk '{print $1}'
elif command -v openssl >/dev/null 2>&1; then openssl dgst -sha256 < "$1" | awk '{print $NF}'
else return 1; fi
}
gdx_f=$3 gdx_sum=$4 gdx_mode=$5 gdx_http=$6
case $gdx_f in */*) gdx_d=${gdx_f%/*}/;; *) gdx_d=./;; esac
set -- "$gdx_d" "$2"
` + prepare + `[ -z "$gdx_sum" ] || gdx_digest /dev/null >/dev/null || gdx_fail ` + diag.StartFailed + ` 'the machine has no program for SHA-256'
gdx_old= gdx_owner=
if [ -e "$gdx_f" ]; then
set -- $(gdx_stat "$gdx_f")
gdx_old=$((0x$1 & 07777)) gdx_owner=$2
[ -r "$gdx_f" ] || gdx_fail ` + diag.PermissionDenied + ` "$gdx_f cannot be read"
fi
gdx_want=$gdx_old
[ -z "$gdx_mode" ] || gdx_want=$((gdx_mode))
[ -n "$gdx_want" ] || gdx_want=420
gdx_keep() {
[ "$gdx_old" = "$gdx_want" ] && { echo 'D 0'; exit 0; }
chmod "$(printf %o "$gdx_want")" "$gdx_f" || gdx_fail ` + diag.PermissionDenied + ` "the permissions of $gdx_f cannot be set"
echo 'D 1'; exit 0
}
if [ -n "$gdx_sum" ] && [ -n "$gdx_old" ] && [ "$(gdx_digest "$gdx_f")" = "$gdx_sum" ]; then gdx_keep; fi
gdx_conf
curl -q --config "$gdx_t/c" -o "$gdx_t/f" -w '%{response_code}' < /dev/null > "$gdx_t/w" 2> "$gdx_t/e" &
gdx_p=$!
wait "$gdx_p"; gdx_r=$?; gdx_p=
gdx_c=$(cat "$gdx_t/w")
if [ "$gdx_r" != 0 ]; then cat "$gdx_t/e" >&2; echo "C $gdx_r $gdx_c"; exit 0; fi
if [ "$gdx_http" = 1 ]; then case $gdx_c in 2??) ;; *) echo "C 0 $gdx_c"; exit 0;; esac; fi
[ -f "$gdx_t/f" ] || : > "$gdx_t/f"
if [ -n "$gdx_sum" ]; then
gdx_got=$(gdx_digest "$gdx_t/f")
[ "$gdx_got" = "$gdx_sum" ] || gdx_fail ` + diag.DigestMismatch + ` "the content has the SHA-256 digest $gdx_got"
fi
if [ -n "$gdx_old" ] && cmp -s "$gdx_t/f" "$gdx_f"; then gdx_keep; fi
if [ -n "$gdx_owner" ]; then
set -- $(gdx_stat "$gdx_t/f")
[ "$2" = "$gdx_owner" ] || chown "$gdx_owner" "$gdx_t/f" 2>/dev/null || gdx_fail ` + diag.PermissionDenied + ` "the owner of $gdx_f cannot be kept"
fi
chmod "$(printf %o "$gdx_want")" "$gdx_t/f" || gdx_fail ` + diag.PermissionDenied + ` "the permissions of $gdx_f cannot be set"
mv -f "$gdx_t/f" "$gdx_f" || gdx_fail ` + diag.FileError + ` "$gdx_f cannot be replaced"
echo 'D 1'
`

// planScript is downloadScript in a dry run. It compares the file with the
// digest and the permissions, and writes "D" and 0, 1, or "-" if the content
// of the URL decides. It changes nothing.
const planScript = `gdx_fail() { printf 'F %s %s\n' "$1" "$2"; exit 0; }
if stat -c %s / >/dev/null 2>&1; then gdx_stat() { stat -c '%f' "$1"; }
else gdx_stat() { stat -f '%Xp' "$1"; }; fi
gdx_digest() {
if command -v sha256sum >/dev/null 2>&1; then sha256sum < "$1" | awk '{print $1}'
elif command -v shasum >/dev/null 2>&1; then shasum -a 256 < "$1" | awk '{print $1}'
elif command -v openssl >/dev/null 2>&1; then openssl dgst -sha256 < "$1" | awk '{print $NF}'
else return 1; fi
}
gdx_f=$1 gdx_sum=$2 gdx_mode=$3
command -v curl >/dev/null 2>&1 || gdx_fail ` + diag.StartFailed + ` 'the machine has no program curl'
[ -z "$gdx_sum" ] || gdx_digest /dev/null >/dev/null || gdx_fail ` + diag.StartFailed + ` 'the machine has no program for SHA-256'
[ -e "$gdx_f" ] || { echo 'D 1'; exit 0; }
[ -r "$gdx_f" ] || gdx_fail ` + diag.PermissionDenied + ` "$gdx_f cannot be read"
[ -n "$gdx_sum" ] || { echo 'D -'; exit 0; }
[ "$(gdx_digest "$gdx_f")" = "$gdx_sum" ] || { echo 'D 1'; exit 0; }
[ -z "$gdx_mode" ] || [ $((0x$(gdx_stat "$gdx_f") & 07777)) = $((gdx_mode)) ] || { echo 'D 1'; exit 0; }
echo 'D 0'
`

// linkScript prints the path of the file that a path names after its
// symbolic links, the way that writefile follows them.
const linkScript = `gdx_f=$1 gdx_n=0
while [ -L "$gdx_f" ]; do
gdx_n=$((gdx_n+1)); [ $gdx_n -le 40 ] || { printf 'F ` + diag.FileError + ` too many levels of symbolic links\n'; exit 0; }
gdx_l=$(readlink "$gdx_f" && printf .) || exit 1
gdx_l=${gdx_l%??}
case $gdx_l in
/*) gdx_f=$gdx_l;;
*) case $gdx_f in */*) gdx_f=${gdx_f%/*}/$gdx_l;; *) gdx_f=./$gdx_l;; esac;;
esac
done
case $gdx_f in */*) gdx_d=${gdx_f%/*}/;; *) gdx_d=./;; esac
[ -d "$gdx_d" ] || { printf 'F ` + diag.FileNotFound + ` the directory of %s does not exist\n' "$gdx_f"; exit 0; }
if [ -e "$gdx_f" ] && [ ! -f "$gdx_f" ]; then printf 'F ` + diag.WrongFileKind + ` %s is not a regular file\n' "$gdx_f"; exit 0; fi
printf 'P %s' "$gdx_f"
`

// Request implements Network.
func (c curl) Request(ctx context.Context, r Request) (Response, error) {
	out, err := c.exec(ctx, c.request(r))
	if err != nil {
		return Response{}, err
	}
	line, err := result(out, r.Transfer)
	if err != nil {
		return Response{}, err
	}
	var resp Response
	if code, err := strconv.Atoi(line.status); err == nil && code > 0 && HTTP(r.URL) {
		resp.Status = &code
	}
	headers, rest, ok := sized(line.rest)
	if !ok {
		return Response{}, unreadableAnswer()
	}
	resp.Headers = lastHeaders(headers)
	size, rest, _ := strings.Cut(rest, "\n")
	size, dropped := strings.CutSuffix(size, " -")
	n, err := strconv.Atoi(size)
	switch {
	case err != nil:
		return Response{}, unreadableAnswer()
	case line.rc == 63, dropped && r.MaxBody >= 0:
		return resp, &Error{Code: diag.DataTooLarge, Msg: fmt.Sprintf("the answer has more than %d bytes", r.MaxBody)}
	case line.rc == 47: // the last redirection is the answer
	case line.rc != 0:
		return Response{}, curlError(line.rc, out.Stderr, r.Transfer)
	case !dropped && len(rest) != n:
		return Response{}, unreadableAnswer()
	case !dropped:
		resp.Body = Decode(rest)
	}
	return resp, nil
}

// request returns the process that performs a request. The configuration
// and the body are its input.
func (c curl) request(r Request) Process {
	data, length := "0", ""
	if r.hasBody() {
		data = "1"
	}
	if r.BodyFile != "" && !r.header("Content-Length") && !r.header("Transfer-Encoding") {
		length = "1"
	}
	p := c.script(requestScript, "", r.CA, strconv.FormatInt(r.MaxBody, 10), data, r.Upload, r.BodyFile, length)
	p.Stdin = r.config() + "\n"
	switch {
	case r.BodyFile != "":
	case r.BodySource != nil:
		p.Input = io.MultiReader(strings.NewReader(p.Stdin), r.BodySource)
	case r.Body != nil:
		p.Stdin += *r.Body
	}
	return p
}

// config returns the configuration of curl for a request.
func (r Request) config() string {
	var cfg strings.Builder
	protocols := webProtocols
	if r.Upload != "" {
		protocols = fileProtocols
	}
	r.Transfer.config(&cfg, protocols)
	switch {
	case r.Upload != "":
		option(&cfg, "upload-file", operand(r.Upload))
		if r.Method == "POST" && HTTP(r.URL) { // curl sends a file with PUT
			option(&cfg, "request", r.Method)
		}
	case r.Method != "GET":
		option(&cfg, "request", r.Method)
	}
	if r.MaxBody > 0 {
		option(&cfg, "max-filesize", strconv.FormatInt(r.MaxBody, 10))
	}
	if r.hasBody() && !r.header("Content-Type") {
		option(&cfg, "header", "Content-Type:") // curl would add one for the body
	}
	if r.Body != nil && r.BodyFile == "" && r.BodySource == nil && !r.header("Content-Length") && !r.header("Transfer-Encoding") {
		// The length is known, so the body is not sent in chunks.
		option(&cfg, "header", "Content-Length: "+strconv.Itoa(len(*r.Body)))
		option(&cfg, "header", "Transfer-Encoding:")
	}
	return cfg.String()
}

func (r Request) hasBody() bool { return r.Body != nil || r.BodyFile != "" || r.BodySource != nil }

// header reports whether the author gives a header.
func (r Request) header(name string) bool {
	return slices.ContainsFunc(slices.Collect(maps.Keys(r.Headers)), func(h string) bool { return strings.EqualFold(h, name) })
}

// Download implements Network.
func (c curl) Download(ctx context.Context, d Download) (bool, error) {
	out, err := c.run(ctx, linkScript, "", d.To)
	if err != nil {
		return false, err
	}
	path, ok := strings.CutPrefix(out.Stdout, "P ")
	if !ok {
		return false, unreadableAnswer()
	}
	var cfg strings.Builder
	d.config(&cfg, fileProtocols)
	mode := ""
	if d.Permissions != nil {
		mode = fmt.Sprintf("0%o", *d.Permissions)
	}
	check := "0"
	if HTTP(d.URL) {
		check = "1"
	}
	out, err = c.run(ctx, downloadScript, cfg.String()+"\n", "", d.CA, path, d.SHA256, mode, check)
	if err != nil {
		return false, err
	}
	if changed, ok := strings.CutPrefix(out.Stdout, "D "); ok {
		return strings.TrimSpace(changed) == "1", nil
	}
	line, err := result(out, d.Transfer)
	switch {
	case err != nil:
		return false, err
	case line.rc != 0:
		return false, curlError(line.rc, out.Stderr, d.Transfer)
	}
	return false, &Error{Code: diag.UnacceptedStatus, Msg: "the server answered with the status " + line.status}
}

// Plan implements Network.
func (c curl) Plan(ctx context.Context, d Download) (*bool, error) {
	out, err := c.run(ctx, linkScript, "", d.To)
	if err != nil {
		return nil, err
	}
	path, ok := strings.CutPrefix(out.Stdout, "P ")
	if !ok {
		return nil, unreadableAnswer()
	}
	mode := ""
	if d.Permissions != nil {
		mode = fmt.Sprintf("0%o", *d.Permissions)
	}
	if out, err = c.run(ctx, planScript, "", path, d.SHA256, mode); err != nil {
		return nil, err
	}
	switch strings.TrimSpace(out.Stdout) {
	case "D 0":
		return new(false), nil
	case "D 1":
		return new(true), nil
	case "D -":
		return nil, nil
	}
	return nil, unreadableAnswer()
}

// run runs a script with sh. A script that writes a line "F", a code and a
// message fails with them.
func (c curl) run(ctx context.Context, script, input string, args ...string) (Exit, error) {
	p := c.script(script, args...)
	p.Stdin = input
	return c.exec(ctx, p)
}

// script returns the process that runs a script with sh.
func (curl) script(script string, args ...string) Process {
	return Process{Args: append([]string{"sh", "-c", script, "sh"}, args...), Private: true}
}

// exec runs a script, as run does.
func (c curl) exec(ctx context.Context, p Process) (Exit, error) {
	out, err := c.h.Exec(ctx, p)
	if known, ok := errors.AsType[*Error](err); ok && known.Code == diag.ProgramNotFound {
		return out, &Error{Code: diag.StartFailed, Msg: "the machine has no program sh"}
	}
	if err != nil {
		return out, err
	}
	if record, ok := strings.CutPrefix(out.Stdout, "F "); ok {
		code, msg, _ := strings.Cut(strings.TrimSuffix(record, "\n"), " ")
		return out, &Error{Code: code, Msg: Decode(msg)}
	}
	if *out.Code != 0 {
		msg := lastLine(out.Stderr)
		if msg == "" {
			msg = fmt.Sprintf("the script for the transfer ended with the exit code %d", *out.Code)
		}
		return out, &Error{Code: diag.OperationFailed, Msg: Decode(msg)}
	}
	return out, nil
}

// curlLine is the line "C" of a script: the exit code of curl and the
// status. rest is what follows the line.
type curlLine struct {
	rc           int
	status, rest string
}

func result(out Exit, t Transfer) (curlLine, error) {
	var l curlLine
	line, rest, _ := strings.Cut(out.Stdout, "\n")
	fields := strings.Fields(line)
	if len(fields) < 2 || fields[0] != "C" {
		return l, unreadableAnswer()
	}
	var err error
	if l.rc, err = strconv.Atoi(fields[1]); err != nil {
		return l, unreadableAnswer()
	}
	if len(fields) > 2 {
		l.status = fields[2]
	}
	if l.status == "000" && l.rc == 0 && HTTP(t.URL) {
		return l, curlError(52, out.Stderr, t)
	}
	l.rest = rest
	return l, nil
}

// sized takes a length on a line and that many bytes.
func sized(s string) (part, rest string, ok bool) {
	line, rest, _ := strings.Cut(s, "\n")
	n, err := strconv.Atoi(line)
	if err != nil || n < 0 || n > len(rest) {
		return "", "", false
	}
	return rest[:n], rest[n:], true
}

func unreadableAnswer() error {
	return &Error{Code: diag.OperationFailed, Msg: "the machine described the transfer in an unknown form"}
}

// lastHeaders reads the headers of the last answer from what curl dumps.
// Every answer starts with a status line.
func lastHeaders(dump string) map[string]string {
	out := make(map[string]string)
	for line := range strings.Lines(dump) {
		line = strings.TrimRight(line, "\r\n")
		if strings.HasPrefix(line, "HTTP/") {
			clear(out)
			continue
		}
		name, value, ok := strings.Cut(line, ":")
		if !ok || name == "" || strings.ContainsAny(name[:1], " \t") {
			continue
		}
		name, value = strings.ToLower(strings.TrimSpace(name)), Decode(strings.TrimSpace(value))
		if old, ok := out[name]; ok {
			value = old + ", " + value
		}
		out[name] = value
	}
	return out
}

// curlErrors gives the codes of the exit codes of curl.
var curlErrors = map[int]struct{ code, text string }{
	1:  {diag.StartFailed, "the program curl of the machine does not support the scheme of the URL"},
	3:  {diag.InvalidArgument, "the URL is not valid"},
	4:  {diag.StartFailed, "the program curl of the machine was built without a feature that the transfer needs"},
	5:  {diag.ServerUnreachable, "the name of the proxy cannot be resolved"},
	6:  {diag.ServerUnreachable, "the name of the server cannot be resolved"},
	7:  {diag.ServerUnreachable, "the server cannot be reached"},
	9:  {diag.RequestRefused, "the server denied the access"},
	16: {diag.TransferInterrupted, "the HTTP/2 connection failed"},
	18: {diag.TransferInterrupted, "the transfer ended before the data was complete"},
	23: {diag.FileError, "the data cannot be written"},
	25: {diag.RequestRefused, "the server did not accept the upload"},
	26: {diag.FileError, "the file cannot be read"},
	28: {diag.ServerUnreachable, "the server did not answer in time"},
	35: {diag.ServerUnreachable, "the secure connection cannot be made"},
	51: {diag.ServerNotTrusted, "the certificate or the key of the server is not trusted"},
	52: {diag.TransferInterrupted, "the server closed the connection without an answer"},
	55: {diag.TransferInterrupted, "the request cannot be sent completely"},
	56: {diag.TransferInterrupted, "the connection ended before the answer was complete"},
	60: {diag.ServerNotTrusted, "the certificate or the key of the server is not trusted"},
	67: {diag.RequestRefused, "the server does not accept the login"},
	77: {diag.ServerNotTrusted, "the certificates of the argument ca cannot be used"},
	78: {diag.RequestRefused, "the server has no such file"},
	79: {diag.RequestRefused, "the SFTP server refused the request"},
	83: {diag.ServerNotTrusted, "the issuer of the certificate of the server is not trusted"},
	92: {diag.TransferInterrupted, "the HTTP/2 stream failed"},
	95: {diag.TransferInterrupted, "the HTTP/3 connection failed"},
	97: {diag.ServerUnreachable, "the proxy refused the connection"},
}

// curlError describes an exit code of curl. Its message holds what curl
// said only if the URL is public.
func curlError(rc int, stderr string, t Transfer) error {
	known, ok := curlErrors[rc]
	if !ok {
		known.code, known.text = diag.OperationFailed, "the transfer failed"
		if rc >= 10 && rc <= 21 || rc == 30 || rc == 36 {
			known.code = diag.RequestRefused // errors of FTP
		}
	}
	msg := fmt.Sprintf("%s (curl exit code %d)", known.text, rc)
	if said := lastLine(stderr); said != "" && !t.Private {
		msg += ": " + Decode(said)
	}
	return &Error{Code: known.code, Msg: msg}
}

// The schemes of curl that the operations allow (network.md, section 4.1).
const (
	webProtocols  = "=http,https"
	fileProtocols = "=http,https,ftp,ftps,sftp"
)

// config writes the options that every transfer has.
func (t Transfer) config(b *strings.Builder, protocols string) {
	option(b, "url", t.URL)
	option(b, "proto", protocols)
	option(b, "proto-redir", protocols)
	b.WriteString("silent\nshow-error\n")
	if t.ConnectTimeout > 0 {
		option(b, "connect-timeout", strconv.FormatFloat(t.ConnectTimeout.Seconds(), 'f', -1, 64))
	}
	if t.Redirects > 0 {
		b.WriteString("location\n")
		option(b, "max-redirs", strconv.Itoa(t.Redirects))
	}
	for _, name := range slices.Sorted(maps.Keys(t.Headers)) {
		if t.Headers[name] == "" {
			option(b, "header", name+";") // curl sends a header without a value so
			continue
		}
		option(b, "header", name+": "+t.Headers[name])
	}
	if t.User != "" || t.Password != nil {
		password := ""
		if t.Password != nil {
			password = *t.Password
		}
		option(b, "user", t.User+":"+password)
	}
}

// option writes an option of a configuration of curl with a quoted value.
func option(b *strings.Builder, name, value string) {
	b.WriteString(name + ` = "`)
	for _, r := range value {
		switch r {
		case '\\', '"':
			b.WriteRune('\\')
			b.WriteRune(r)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		case '\v':
			b.WriteString(`\v`)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteString("\"\n")
}
