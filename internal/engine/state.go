package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/host"
)

// state performs the calls of a state operation (operations.md, section 9)
// and keeps what is needed for its result.
type state struct {
	c        *call
	dry      bool // changes are left out
	started  bool // a call started
	changed  bool // a change that counts succeeded
	inChange bool // the call that failed is a change that started
	leftOut  bool // a change was left out
}

func newState(c *call) *state { return &state{c: c, dry: c.dry} }

// finish sets changed and the outcome of the operation, and returns err.
func (s *state) finish(err error) error {
	c := s.c
	switch {
	case err == nil:
		c.changed = new(s.changed || s.leftOut)
	case s.changed:
		c.changed = new(true)
	case s.inChange:
		c.changed = nil
	default:
		c.changed = new(false)
	}
	if err != nil && !s.started {
		c.outcome = notStarted
	}
	return err
}

// probe runs a process that only reads, and returns its exit code. accept
// says which codes are answers; nil accepts every code.
func (s *state) probe(ctx context.Context, accept []int, args ...string) (int, string, error) {
	exit, err := s.c.host.Exec(ctx, host.Process{Args: args})
	s.started = s.started || exit.Started
	if err != nil {
		return 0, "", err
	}
	if exit.Code == nil {
		return 0, "", &host.Error{Code: diag.EndedBySignal, Msg: args[0] + " was ended by a signal"}
	}
	if accept != nil && !slices.Contains(accept, *exit.Code) {
		return 0, "", exitError(args[0], *exit.Code)
	}
	return *exit.Code, exit.Stdout, nil
}

// change runs a process that changes the machine and counts for changed.
func (s *state) change(ctx context.Context, env map[string]string, args ...string) error {
	if err := s.apply(ctx, env, args...); err != nil || s.dry {
		return err
	}
	s.changed = true
	return nil
}

// apply runs a process that changes the machine, or leaves it out in a dry
// run.
func (s *state) apply(ctx context.Context, env map[string]string, args ...string) error {
	if s.dry {
		s.leftOut = true
		return nil
	}
	exit, err := s.c.host.Exec(ctx, host.Process{Args: args, Env: env})
	s.started = s.started || exit.Started
	if err == nil && (exit.Code == nil || *exit.Code != 0) {
		if exit.Code == nil {
			err = &host.Error{Code: diag.EndedBySignal, Msg: args[0] + " was ended by a signal"}
		} else {
			err = exitError(args[0], *exit.Code)
		}
	}
	if err != nil {
		s.inChange = exit.Started
	}
	return err
}

func exitError(program string, code int) error {
	return &host.Error{Code: diag.UnacceptedExitCode, Msg: fmt.Sprintf("%s ended with the exit code %d", program, code)}
}

// family returns the family of the system of the machine and its major
// version (operations.md, section 9.2).
func (s *state) family(ctx context.Context) (family string, major int, err error) {
	s.started = true
	text, err := s.c.host.ReadFile(ctx, osReleaseFile)
	if known, ok := errors.AsType[*host.Error](err); ok && known.Code == diag.FileNotFound {
		return "", 0, &host.Error{Code: diag.UnsupportedSystem, Msg: osReleaseFile + " does not exist"}
	}
	if err != nil {
		return "", 0, err
	}
	system := osRelease(text)
	id, _ := system["id"].(string)
	like, _ := system["like"].([]any)
	ids := append([]string{id}, texts(like)...)
	families := map[string]string{
		"debian": "debian", "ubuntu": "debian", "rhel": "redhat", "centos": "redhat", "fedora": "redhat",
		"suse": "suse", "opensuse": "suse", "alpine": "alpine",
	}
	for _, id := range ids {
		if f, ok := families[id]; ok {
			version, _ := system["version"].(string)
			digits := strings.IndexFunc(version, func(r rune) bool { return r < '0' || r > '9' })
			if digits < 0 {
				digits = len(version)
			}
			major, err := strconv.Atoi(version[:digits])
			if err != nil {
				major = -1
			}
			return f, major, nil
		}
	}
	return "", 0, &host.Error{Code: diag.UnsupportedSystem, Msg: "no tool is known for the system " + strings.Join(ids, ", ")}
}

// checkState checks the arguments of a state operation before it starts
// (operations.md, sections 9.1 and 9.5).
func (o *operation) checkState() error {
	var names []string
	switch o.op.Name {
	case "package":
		list, _ := o.args["names"].([]any)
		names = texts(list)
	case "service":
		if o.args["state"] == nil && o.args["enabled"] == nil {
			return failure(o.op.Span, diag.InvalidArgument, "service needs state or enabled")
		}
		name, _ := o.args["name"].(string)
		names = []string{name}
	default:
		return nil
	}
	for _, f := range o.op.Args.Fields {
		if f.Name != "names" && f.Name != "name" {
			continue
		}
		for _, n := range names {
			if n == "" || strings.HasPrefix(n, "-") || o.op.Name == "service" && strings.Contains(n, "/") {
				return failure(f.Value.Base().Span, diag.InvalidArgument, fmt.Sprintf("%q is not a valid name of a %s", n, o.op.Name))
			}
		}
	}
	return nil
}

// directory makes a directory exist (operations.md, section 9.3).
func directory(ctx context.Context, c *call) error {
	s := newState(c)
	return s.finish(s.directory(ctx))
}

func (s *state) directory(ctx context.Context) error {
	path := arg[string](s.c, "path")
	perm, given := s.c.args["permissions"].(int64)
	mode := int64(0o755)
	if given {
		mode = perm
	}
	text := fmt.Sprintf("%04o", mode)
	s.started = true
	info, found, err := s.c.host.Stat(ctx, path)
	switch {
	case err != nil:
		return err
	case !found:
		return s.change(ctx, nil, "mkdir", "-p", "-m", text, "--", path)
	case info.Kind != "directory":
		return &host.Error{Code: diag.WrongFileKind, Msg: path + " is not a directory"}
	case given && int64(info.Permissions&0o777) != mode:
		return s.change(ctx, nil, "chmod", text, "--", path)
	}
	return nil
}

// The tools for packages (operations.md, section 9.4).
var packageTools = map[string]struct {
	probe                    []string
	refresh, install, remove []string
}{
	"apt": {
		probe:   []string{"dpkg-query", "--show", `--showformat=${db:Status-Status}\n`},
		refresh: []string{"apt-get", "update"},
		install: []string{"apt-get", "install", "--yes", "-o", "Dpkg::Options::=--force-confdef", "-o", "Dpkg::Options::=--force-confold"},
		remove:  []string{"apt-get", "remove", "--yes"},
	},
	"dnf": {
		probe:   []string{"rpm", "--query", "--quiet", "--whatprovides"},
		refresh: []string{"dnf", "makecache"}, install: []string{"dnf", "install", "--assumeyes"},
		remove: []string{"dnf", "remove", "--assumeyes"},
	},
	"yum": {
		probe:   []string{"rpm", "--query", "--quiet", "--whatprovides"},
		refresh: []string{"yum", "makecache"}, install: []string{"yum", "install", "--assumeyes"},
		remove: []string{"yum", "remove", "--assumeyes"},
	},
	"zypper": {
		probe:   []string{"rpm", "--query", "--quiet", "--whatprovides"},
		refresh: []string{"zypper", "--non-interactive", "refresh"},
		install: []string{"zypper", "--non-interactive", "install"},
		remove:  []string{"zypper", "--non-interactive", "remove"},
	},
	"apk": {
		probe:   []string{"apk", "info", "--installed"},
		refresh: []string{"apk", "update"}, install: []string{"apk", "add"}, remove: []string{"apk", "del"},
	},
}

// packages installs or removes packages (operations.md, section 9.4).
func packages(ctx context.Context, c *call) error {
	s := newState(c)
	return s.finish(s.packages(ctx))
}

func (s *state) packages(ctx context.Context) error {
	var names []string
	for _, n := range texts(arg[[]any](s.c, "names")) {
		if !slices.Contains(names, n) {
			names = append(names, n)
		}
	}
	manager := arg[string](s.c, "manager")
	if manager == "" {
		family, major, err := s.family(ctx)
		if err != nil {
			return err
		}
		manager = map[string]string{"debian": "apt", "redhat": "dnf", "suse": "zypper", "alpine": "apk"}[family]
		if family == "redhat" && major >= 0 && major < 8 {
			manager = "yum"
		}
	}
	tool := packageTools[manager]
	var env map[string]string
	if manager == "apt" {
		env = map[string]string{"DEBIAN_FRONTEND": "noninteractive"}
	}
	present := arg[string](s.c, "state") != "absent"
	var differ []string
	for _, name := range names {
		code, stdout, err := s.probe(ctx, []int{0, 1}, append(slices.Clone(tool.probe), name)...)
		if err != nil {
			return err
		}
		installed := code == 0
		if manager == "apt" {
			installed = installed && slices.Contains(strings.Split(strings.ReplaceAll(stdout, "\r", ""), "\n"), "installed")
		}
		if installed != present {
			differ = append(differ, name)
		}
	}
	out := map[string]any{"installed": make([]any, 0), "removed": make([]any, 0)}
	s.c.output = out
	if len(differ) == 0 {
		return nil
	}
	cmd, field := tool.remove, "removed"
	if present {
		cmd, field = tool.install, "installed"
		if arg[bool](s.c, "refresh") {
			if err := s.apply(ctx, env, tool.refresh...); err != nil {
				return err
			}
		}
	}
	if err := s.change(ctx, env, append(slices.Clone(cmd), differ...)...); err != nil {
		return err
	}
	list := make([]any, len(differ))
	for i, n := range differ {
		list[i] = n
	}
	out[field] = list
	return nil
}

// service starts or stops a service (operations.md, section 9.5).
func service(ctx context.Context, c *call) error {
	s := newState(c)
	return s.finish(s.service(ctx))
}

func (s *state) service(ctx context.Context) error {
	svc := &serviceCalls{state: s, name: arg[string](s.c, "name"), manager: arg[string](s.c, "manager"), actions: make([]any, 0)}
	if svc.manager == "" {
		family, _, err := s.family(ctx)
		if err != nil {
			return err
		}
		svc.manager = "systemd"
		if family == "alpine" {
			svc.manager = "openrc"
		}
	}
	if err := svc.enable(ctx); err != nil {
		return err
	}
	if want := arg[string](s.c, "state"); want != "" {
		if err := svc.reach(ctx, want); err != nil {
			return err
		}
	}
	s.c.output = map[string]any{"actions": svc.actions}
	return nil
}

// serviceCalls are the calls of one service operation.
type serviceCalls struct {
	*state
	name, manager string
	actions       []any // what the operation did
}

// act makes the change that an action names.
func (v *serviceCalls) act(ctx context.Context, action string) error {
	args := []string{"systemctl", action, v.name}
	switch {
	case v.manager == "openrc" && action == "enable":
		args = []string{"rc-update", "add", v.name, "default"}
	case v.manager == "openrc" && action == "disable":
		args = []string{"rc-update", "del", v.name, "default"}
	case v.manager == "openrc":
		args = []string{"rc-service", v.name, action}
	}
	if err := v.change(ctx, nil, args...); err != nil {
		return err
	}
	v.actions = append(v.actions, action)
	return nil
}

// enable makes the service start, or not, when the machine starts, if the
// argument "enabled" is given.
func (v *serviceCalls) enable(ctx context.Context) error {
	wanted, given := v.c.args["enabled"].(bool)
	if !given {
		return nil
	}
	is, err := v.enabled(ctx, v.manager, v.name)
	if err != nil || is == wanted {
		return err
	}
	if wanted {
		return v.act(ctx, "enable")
	}
	return v.act(ctx, "disable")
}

// reach gives the service the state that the argument "state" names.
func (v *serviceCalls) reach(ctx context.Context, want string) error {
	if want == "restarted" {
		return v.act(ctx, "restart")
	}
	active, err := v.active(ctx, v.manager, v.name)
	if err != nil {
		return err
	}
	switch {
	case want == "started" && !active:
		return v.act(ctx, "start")
	case want == "stopped" && active:
		return v.act(ctx, "stop")
	case want == "reloaded" && active:
		return v.act(ctx, "reload")
	case want == "reloaded":
		return v.act(ctx, "start")
	}
	return nil
}

func (s *state) active(ctx context.Context, manager, name string) (bool, error) {
	args := []string{"systemctl", "is-active", "--quiet", name}
	if manager == "openrc" {
		args = []string{"rc-service", name, "status"}
	}
	code, _, err := s.probe(ctx, nil, args...)
	return code == 0, err
}

func (s *state) enabled(ctx context.Context, manager, name string) (bool, error) {
	if manager == "openrc" {
		s.started = true
		_, found, err := s.c.host.Stat(ctx, "/etc/runlevels/default/"+name)
		return found, err
	}
	code, _, err := s.probe(ctx, nil, "systemctl", "is-enabled", "--quiet", name)
	return code == 0, err
}
