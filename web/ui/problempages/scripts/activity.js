// Tells the server when the statement is first on screen and, unless data-first-view-only is
// set, how many seconds it was visible, focused and in use. Input events only move an
// in-memory timestamp; nothing about them is stored or sent.
(() => {
	const { url, firstViewOnly, reportSeconds, idleSeconds } = document.currentScript.dataset;
	let seen = false;
	let seconds = 0;
	let lastInput = Date.now();

	function report() {
		const body = new URLSearchParams({ seconds });
		seconds = 0;
		fetch(url, { method: "POST", body, keepalive: true }).catch(() => {});
	}

	function onVisible() {
		if (seen || document.prerendering || document.visibilityState !== "visible") return;
		seen = true;
		lastInput = Date.now();
		report();
	}
	document.addEventListener("visibilitychange", onVisible);
	document.addEventListener("prerenderingchange", onVisible);
	onVisible();
	if (firstViewOnly !== undefined) return;

	for (const name of ["pointermove", "pointerdown", "keydown", "wheel", "scroll", "touchstart"]) {
		document.addEventListener(name, () => { lastInput = Date.now() }, { passive: true, capture: true });
	}
	setInterval(() => {
		if (!seen || document.visibilityState !== "visible" || !document.hasFocus()) return;
		if (Date.now() - lastInput > Number(idleSeconds) * 1000) return;
		seconds++;
		if (seconds >= Number(reportSeconds)) report();
	}, 1000);

	const flush = () => { if (seconds > 0) report() };
	document.addEventListener("visibilitychange", () => { if (document.visibilityState === "hidden") flush() });
	window.addEventListener("pagehide", flush);
})()
