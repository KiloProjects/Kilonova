(() => {
	const language = document.getElementById("executionLanguage");
	const source = document.getElementById("executionSource");
	const mode = () => bundled.languages[language.value] ?? "text";
	const editor = new vendored.KNEditor({ textArea: source, language: mode(), dynamicSize: true });
	// htmx reads the textarea, which the editor hides.
	editor.onChange(() => { source.value = editor.getText(); });
	language.addEventListener("change", () => editor.setLanguage(mode()));
})();
