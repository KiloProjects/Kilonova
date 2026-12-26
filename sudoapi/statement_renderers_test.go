package sudoapi

import (
	"testing"

	"github.com/KiloProjects/kilonova"
	"github.com/KiloProjects/kilonova/sudoapi/mdrenderer"
)

// The view kind (root package) and the renderer binding (here) must agree.
func TestStatementRenderersMatchFormats(t *testing.T) {
	rds := newStatementRenderers(mdrenderer.NewRenderer())
	for ext, f := range kilonova.StatementFormats {
		if _, ok := rds[ext]; ok != (f.View == kilonova.StatementViewHTML) {
			t.Errorf("format %q: view %v, renderer bound: %v", ext, f.View, ok)
		}
	}
	for ext := range rds {
		if _, ok := kilonova.StatementFormats[ext]; !ok {
			t.Errorf("renderer bound for unregistered format %q", ext)
		}
	}
	if got := rds["md"].cacheName; got != "mdhtml-katex018" {
		t.Errorf("markdown cache name = %q, want mdhtml-katex018 (existing cached renders depend on it)", got)
	}
}
