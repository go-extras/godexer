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

func TestCommands(t *testing.T) {
	exec := contract.Commands()["exec"]
	if exec == nil || exec.Primary != "cmd" || exec.Interface != "host" {
		t.Fatalf("got %+v", exec)
	}
	codes := exec.Arg("okCodes")
	if codes == nil || codes.Type.String() != "list[int]" || codes.Default == nil {
		t.Fatalf("got %+v", codes)
	}
	if got, ok := codes.Default.Value.([]any); !ok || len(got) != 1 || got[0] != int64(0) {
		t.Errorf("got the default %v", codes.Default.Value)
	}
	if stat := contract.Commands()["fs.stat"]; stat.Output == nil || stat.Output.String() != "FileInfo?" {
		t.Errorf("got %+v", stat.Output)
	}
}
