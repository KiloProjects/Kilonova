package ui

import (
	"strings"
	"testing"

	"github.com/KiloProjects/kilonova/web/ui/uitest"
	"github.com/stretchr/testify/require"
	. "maragu.dev/gomponents"
	h "maragu.dev/gomponents/html"
)

func TestField(t *testing.T) {
	t.Run("label gets a colon and wraps the control", func(t *testing.T) {
		require.Equal(t, `<label class="block my-2"><span class="form-label">Name:</span> <input type="text" name="name" class="form-input"></label>`,
			uitest.Render(t, Field(Text("Name"), Input(h.Type("text"), h.Name("name")))))
	})
	t.Run("caller attributes land on the label", func(t *testing.T) {
		got := uitest.Render(t, Field(Text("Name"), h.ID("f"), h.Class("hidden")))
		uitest.Contains(t, got, `<label id="f" class="hidden block my-2">`)
	})
}

func TestInput(t *testing.T) {
	t.Run("merges a width class", func(t *testing.T) {
		require.Equal(t, `<input type="text" class="w-full form-input">`, uitest.Render(t, Input(h.Type("text"), h.Class("w-full"))))
	})
}

func TestSelect(t *testing.T) {
	t.Run("keeps its options", func(t *testing.T) {
		require.Equal(t, `<select name="l" class="form-select"><option value="ro">ro</option></select>`,
			uitest.Render(t, Select(h.Name("l"), h.Option(h.Value("ro"), Text("ro")))))
	})
}

func TestTextarea(t *testing.T) {
	t.Run("escapes its content", func(t *testing.T) {
		require.Equal(t, `<textarea class="form-textarea">&lt;b&gt;</textarea>`, uitest.Render(t, Textarea(Text("<b>"))))
	})
}

func TestCheckbox(t *testing.T) {
	t.Run("attributes reach the input and the label follows it", func(t *testing.T) {
		require.Equal(t, `<div class="block my-2"><label class="inline-flex items-center text-lg"><input type="checkbox" name="visible" checked class="form-checkbox"><span class="ml-2">Visible</span></label></div>`,
			uitest.Render(t, Checkbox(Text("Visible"), h.Name("visible"), h.Checked())))
	})
	t.Run("disabled box is followed by the span the stylesheet mutes", func(t *testing.T) {
		// tailwind.css: .form-checkbox:disabled + span
		uitest.Contains(t, uitest.Render(t, Checkbox(Text("Whitelist"), h.Disabled())), `<input type="checkbox" disabled class="form-checkbox"><span class="ml-2">Whitelist</span>`)
	})
}

func TestCheckboxInput(t *testing.T) {
	t.Run("bare box", func(t *testing.T) {
		require.Equal(t, `<input type="checkbox" id="c" class="form-checkbox">`, uitest.Render(t, CheckboxInput(h.ID("c"))))
	})
}

func TestRadio(t *testing.T) {
	t.Run("same row shape as a checkbox", func(t *testing.T) {
		require.Equal(t, `<div class="block my-2"><label class="inline-flex items-center text-lg"><input type="radio" name="vote" value="easier" class="form-radio"><span class="ml-2">Easier</span></label></div>`,
			uitest.Render(t, Radio(Text("Easier"), h.Name("vote"), h.Value("easier"))))
	})
}

func TestRadioGroup(t *testing.T) {
	t.Run("fieldset named by its legend", func(t *testing.T) {
		got := uitest.Render(t, RadioGroup(Text("Difficulty"),
			Radio(Text("Easier"), h.Name("vote"), h.Value("easier")),
			Radio(Text("Harder"), h.Name("vote"), h.Value("harder")),
		))
		require.True(t, strings.HasPrefix(got, `<fieldset class="my-2 flex flex-wrap gap-x-6"><legend class="form-label">Difficulty</legend>`), got)
		require.Equal(t, 2, strings.Count(got, `name="vote"`))
		require.Equal(t, 2, strings.Count(got, "<label"))
	})
}

func TestHelp(t *testing.T) {
	t.Run("small muted paragraph", func(t *testing.T) {
		require.Equal(t, `<p class="text-sm text-muted">Optional</p>`, uitest.Render(t, Help(Text("Optional"))))
	})
}
