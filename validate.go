package godexer

import (
	"encoding/json"
	stderrors "errors"
	"maps"
	"strings"

	"github.com/expr-lang/expr"
	"github.com/go-extras/errors"
	"gopkg.in/Knetic/govaluate.v3"
)

// Validator is implemented by commands that can check themselves without
// being executed, usually because they contain other commands.
type Validator interface {
	Validate() error
}

// Validate checks the loaded commands without executing them: the syntax of
// requires expressions and everything that commands implementing Validator check.
// All problems are reported, joined into one error.
func (ex *Executor) Validate() error {
	var errs []error
	for _, cmd := range ex.commands {
		if err := ex.parseRequires(cmd.GetRequires()); err != nil {
			errs = append(errs, NewCommandAwareError(errors.Wrap(err, "invalid requires expression"), cmd, nil))
		}
		if v, ok := cmd.(Validator); ok {
			if err := v.Validate(); err != nil {
				errs = append(errs, NewCommandAwareError(err, cmd, nil))
			}
		}
	}
	return stderrors.Join(errs...)
}

// ValidateCommands checks raw nested commands in the context of the executor.
func (ex *Executor) ValidateCommands(commands []json.RawMessage) error {
	return ex.validateScenario(&RawScenario{Commands: commands})
}

func (ex *Executor) validateScenario(scenario *RawScenario, opts ...Option) error {
	script, err := json.Marshal(scenario)
	if err != nil {
		return errors.Wrap(err, "cannot marshal commands script")
	}
	child, err := ex.WithScenario(string(script), opts...)
	if err != nil {
		return err
	}
	return child.Validate()
}

func (ex *Executor) parseRequires(reqs string) error {
	if reqs == "" {
		return nil
	}
	if ex.experimentEnabled(experimentExpr) {
		_, err := expr.Compile(reqs, ex.exprCompileOptions()...)
		return err
	}
	_, err := govaluate.NewEvaluableExpressionWithFunctions(reqs, ex.govaluateEvaluatorFunctions)
	return err
}

// Validate checks the nested commands.
func (r *ForeachCommand) Validate() error {
	if r.Iterable == nil && r.Variable == "" {
		return errors.Errorf("either iterable or variable must be set")
	}
	return r.Ectx.Executor.ValidateCommands(r.RawCommands)
}

// Validate checks the nested commands.
func (r *SubExecuteCommand) Validate() error {
	return r.Ectx.Executor.validateScenario(&RawScenario{Meta: r.RawMeta, Commands: r.RawCommands})
}

// Validate checks the included script. A templated file name is known only at
// run time, so such a script is not checked.
func (r *IncludeCommand) Validate() error {
	if r.File != "" && strings.Contains(r.File, "{{") {
		return nil
	}

	scenario, filename, err := r.load(nil)
	if err != nil {
		return err
	}

	// A script may include itself under a condition, so a cycle is not an error.
	parent := r.Ectx.Executor
	if parent.validatedIncludes[filename] {
		return nil
	}
	seen := maps.Clone(parent.validatedIncludes)
	if seen == nil {
		seen = make(map[string]bool)
	}
	seen[filename] = true

	return errors.Wrapf(parent.validateScenario(scenario, withValidatedIncludes(seen)), "in %q", filename)
}

func withValidatedIncludes(seen map[string]bool) func(ex *Executor) {
	return func(ex *Executor) {
		ex.validatedIncludes = seen
	}
}
