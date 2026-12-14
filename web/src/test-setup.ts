import '@testing-library/jest-dom/vitest';

// jsdom lays nothing out, so it has no scrollIntoView; components call it to
// bring a row into view. Tests that care spy on it.
HTMLElement.prototype.scrollIntoView ??= () => {};

// Nor does it have ResizeObserver, which bind:clientWidth uses: a chart then
// draws at its default width. The stub takes the callback the real one does,
// so code that passes one calls it correctly.
globalThis.ResizeObserver ??= class {
	constructor(readonly callback: ResizeObserverCallback) {}
	observe() {}
	unobserve() {}
	disconnect() {}
};
