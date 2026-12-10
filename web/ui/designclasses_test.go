package ui

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode"

	"github.com/stretchr/testify/require"
)

// budget is how many times view packages (the subdirectories of web/ui) may still
// spell each design class of tailwind.css. It only goes down: move a use to the
// primitive, then lower the number. A class whose primitive is "" has none yet;
// raise its budget only in the commit that adds the use.
var budget = map[string]struct {
	n         int
	primitive string
}{
	"segment-panel": {0, "ui.Panel, ui.FormPanel, ui.PanelAs or ui.CollapsiblePanel"},

	"btn":      {0, "ui.Button, ui.SubmitButton or ui.LinkButton"},
	"btn-blue": {0, "ui.Button, ui.SubmitButton or ui.LinkButton"},
	"btn-red":  {0, "ui.Button(ui.Danger, …)"},

	"badge":       {0, "ui.Pill"},
	"badge-lite":  {0, "ui.Badge"},
	"badge-red":   {0, "ui.Badge(ui.Danger, …)"},
	"badge-green": {0, "ui.Badge(ui.Success, …)"},
	"badge-blue":  {0, "ui.Badge(ui.Primary, …)"},

	"form-input":       {0, "ui.Input"},
	"form-select":      {0, "ui.Select"},
	"form-select-mini": {1, ""},
	"form-textarea":    {0, "ui.Textarea"},
	"form-checkbox":    {0, "ui.Checkbox or ui.CheckboxInput"},
	"form-radio":       {0, "ui.Radio"},
	"form-label":       {5, "ui.Field"}, // left: text beside a control that is not its label

	"alert":        {0, "ui.Alert"},
	"alert-green":  {0, "ui.Alert(ui.Success, …)"},
	"alert-red":    {0, "ui.Alert(ui.Danger, …)"},
	"alert-yellow": {0, "ui.Alert(ui.Warning, …)"},

	"kn-table":               {0, "ui.Table"},
	"kn-table-auto":          {0, "ui.Table"},
	"kn-table-compact":       {0, "ui.Table(ui.Compact, …)"},
	"kn-table-slim":          {0, ""},
	"kn-table-cell":          {0, "ui.Table, which styles plain Th and Td"},
	"kn-table-row":           {0, "ui.Table, which styles plain Tr"},
	"kn-table-simple":        {0, "ui.Table, which styles plain Tr"},
	"kn-table-simple-border": {0, ""},

	"page-holder":               {0, "ui.Page"},
	"page-content":              {0, "ui.PageContent with a ui.Panel inside"},
	"page-content-wrapper":      {0, "ui.PageContent"},
	"page-content-full":         {0, "ui.PageFull with a ui.Panel inside"},
	"page-content-full-wrapper": {0, "ui.PageFull"},
	"page-sidebar":              {0, "ui.Sidebar"},

	"list-group":      {11, ""},
	"list-group-head": {7, ""},
	"list-group-item": {7, ""},

	"modal-container":       {1, ""},
	"modal-container-large": {1, ""},
	"modal-header":          {2, ""},
	"modal-close":           {2, ""},
	"modal-content":         {1, ""},
	"modal-footer":          {1, ""},

	"tag":                {6, ""},
	"dropdown-list":      {1, ""},
	"dropdown-list-item": {2, ""},
}

// TestDesignClassBudget keeps design classes out of the views: it counts each one
// as a whole token inside the string literals of the non-test Go files below web/ui
// (files directly in web/ui are where the classes belong) and fails on any
// difference from budget.
func TestDesignClassBudget(t *testing.T) {
	files := map[string]map[string]int{} // class -> file -> uses
	eachClassToken(t, func(path, tok string) {
		if _, ok := budget[tok]; ok && filepath.Dir(path) != "." {
			if files[tok] == nil {
				files[tok] = map[string]int{}
			}
			files[tok][path]++
		}
	})

	for _, class := range slices.Sorted(maps.Keys(budget)) {
		b, got := budget[class], 0
		var where []string
		for _, path := range slices.Sorted(maps.Keys(files[class])) {
			got += files[class][path]
			where = append(where, fmt.Sprintf("%s (%d)", path, files[class][path]))
		}
		switch {
		case got > b.n && b.primitive != "":
			t.Errorf("%q is spelled %d times in views, budget is %d: use %s instead. Files: %s", class, got, b.n, b.primitive, strings.Join(where, ", "))
		case got > b.n:
			t.Errorf("%q is spelled %d times in views, budget is %d. It has no primitive yet: raise the budget to %d if the new use is needed. Files: %s", class, got, b.n, got, strings.Join(where, ", "))
		case got < b.n:
			t.Errorf("%q is spelled %d times in views, budget is %d: lower the budget to %d", class, got, b.n, got)
		}
	}
}

// classTokens splits s into runs of class-name characters, so `lg:btn` and `?x=btn`
// are not the token `btn` but `.btn` and `'btn'` are.
func classTokens(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("-_:/=", r)
	})
}

// eachClassToken calls fn for every class token in the string literals of the
// non-test Go files of web/ui, the root package included.
func eachClassToken(t *testing.T, fn func(path, tok string)) {
	fset := token.NewFileSet()
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
				s, _ := strconv.Unquote(lit.Value)
				for _, tok := range classTokens(s) {
					fn(path, tok)
				}
			}
			return true
		})
		return nil
	})
	require.NoError(t, err)
}

var (
	// bg-red-700, hover:text-gray-600/50, border-black, var(--color-blue-500): a colour of Tailwind's palette.
	paletteColour = regexp.MustCompile(`^(?:[\w-]+:)*([a-z-]+)-(?:(slate|gray|zinc|neutral|stone|red|orange|amber|yellow|lime|green|emerald|teal|cyan|sky|blue|indigo|violet|purple|fuchsia|pink|rose)-\d{2,3}|black|white)(?:/\d+)?$`)
	darkVariant   = regexp.MustCompile(`(?:^|:)dark:`)
	// The role that replaces a palette family; the others have no single answer.
	paletteRole = map[string]string{"red": "danger", "green": "success", "blue": "primary", "teal": "accent", "yellow": "warning"}
)

// colourProblem says what is wrong with a class token that names a colour outside
// the tokens of tailwind.css, or returns "" for any other token.
func colourProblem(tok string) string {
	const tokens = "a token utility (text-fg, text-fg-soft, text-fg-muted, bg-surface, bg-raised, border-line, text-danger, bg-primary, …)"
	if darkVariant.MatchString(tok) {
		return "is a dark: variant, but the tokens carry the mode: use " + tokens
	}
	m := paletteColour.FindStringSubmatch(tok)
	if m == nil {
		return ""
	}
	if role, ok := paletteRole[m[2]]; ok {
		return fmt.Sprintf("names a palette colour: use %s-%s or another token utility", m[1], role)
	}
	return "names a palette colour: use " + tokens
}

// TestNoPaletteColoursInViews keeps colours in the token block of tailwind.css:
// no Go file of web/ui may spell a Tailwind palette utility or a dark: variant.
func TestNoPaletteColoursInViews(t *testing.T) {
	eachClassToken(t, func(path, tok string) {
		if problem := colourProblem(tok); problem != "" {
			t.Errorf("%s: %q %s", path, tok, problem)
		}
	})
}

// TestNoPaletteColoursInStylesheet does the same for the component styles: outside
// the block between tokens:start and tokens:end, tailwind.css names tokens only.
func TestNoPaletteColoursInStylesheet(t *testing.T) {
	css, err := os.ReadFile("../assets/tailwind.css")
	require.NoError(t, err)
	inBlock, blocks := false, 0
	for i, line := range strings.Split(string(css), "\n") {
		switch {
		case strings.Contains(line, "/* tokens:start */"):
			inBlock = true
		case strings.Contains(line, "/* tokens:end */"):
			inBlock = false
			blocks++
		case !inBlock:
			for _, tok := range classTokens(line) {
				if problem := colourProblem(tok); problem != "" {
					t.Errorf("tailwind.css:%d: %q %s", i+1, tok, problem)
				}
			}
		}
	}
	require.Equal(t, 1, blocks, "tailwind.css must have one tokens:start … tokens:end block")
}
