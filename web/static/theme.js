// Sets <html data-theme> before the page paints, so a person who picked the
// light theme never sees a dark flash. src/lib/shell/theme.svelte.ts keeps it
// current after that; the two read the same storage key.
(function () {
	var choice = 'system';
	try {
		choice = localStorage.getItem('mithrandir.theme') || 'system';
	} catch {
		// Storage can be blocked; follow the system.
	}
	var light =
		choice === 'light' ||
		(choice !== 'dark' && window.matchMedia('(prefers-color-scheme: light)').matches);
	document.documentElement.dataset.theme = light ? 'light' : 'dark';
})();
