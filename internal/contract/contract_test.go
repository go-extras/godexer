package contract_test

import (
	"testing"

	"github.com/go-extras/godexer/internal/contract"
	"github.com/go-extras/godexer/internal/rt"
)

func TestFunctionsAreImplemented(t *testing.T) {
	special := map[string]bool{"default": true, "render": true} // handled by the checker and the evaluator
	for name := range contract.Functions() {
		if !special[name] && !rt.Implemented(name) {
			t.Errorf("%s has a contract, but no implementation", name)
		}
	}
}
