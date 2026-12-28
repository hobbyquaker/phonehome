// Before the first paint, so the page does not flash in the wrong colours.
(() => {
	let t = null;
	try {
		t = localStorage.getItem('theme');
	} catch {}
	if (t !== 'light' && t !== 'dark') t = matchMedia('(prefers-color-scheme: light)').matches ? 'light' : 'dark';
	document.documentElement.dataset.theme = t;
})();
