import '@testing-library/jest-dom/vitest';

// jsdom lays nothing out, so it has no scrollIntoView; components call it to
// bring a row into view. Tests that care spy on it.
HTMLElement.prototype.scrollIntoView ??= () => {};
