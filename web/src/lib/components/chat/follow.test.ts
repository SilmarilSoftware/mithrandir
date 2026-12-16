import { beforeEach, describe, expect, it, vi } from 'vitest';
import { followEnd } from './follow';

// jsdom lays nothing out, so a fake window stands in: a page of a given
// height in a window of a given height, which the reader scrolls and whose
// watched element grows.
let grown: (() => void)[] = [];
let frames: (() => void)[] = [];

class FakeResizeObserver {
	constructor(private changed: () => void) {}
	observe() {
		grown.push(this.changed);
	}
	unobserve() {}
	disconnect() {
		grown = grown.filter((f) => f !== this.changed);
	}
}

function page(height: number, view = 600) {
	const scrolled = new Set<() => void>();
	const root = { scrollHeight: height };
	const win = {
		scrollY: 0,
		innerHeight: view,
		document: { documentElement: root },
		scrollTo: vi.fn(({ top }: { top: number }) => {
			win.scrollY = Math.max(0, Math.min(top, root.scrollHeight - view));
		}),
		requestAnimationFrame: (f: () => void) => frames.push(f),
		addEventListener: (_: string, f: () => void) => scrolled.add(f),
		removeEventListener: (_: string, f: () => void) => scrolled.delete(f)
	};
	return {
		win,
		follow: followEnd(win as unknown as Window),
		el: {} as HTMLElement,
		/** The reader scrolls to y. */
		scroll(y: number) {
			win.scrollY = y;
			scrolled.forEach((f) => f());
		},
		/** The watched element grows, such as a loaded conversation. */
		grow(by: number) {
			root.scrollHeight += by;
			grown.forEach((f) => f());
		},
		end: () => root.scrollHeight - view,
		/** The page's height changes and changes back within one frame,
		 * which a resize observer never reports. */
		blink(height: number, during: () => void) {
			const was = root.scrollHeight;
			root.scrollHeight = height;
			during();
			root.scrollHeight = was;
		},
		/** The next frame is drawn. */
		frame() {
			const now = frames;
			frames = [];
			now.forEach((f) => f());
		}
	};
}

beforeEach(() => {
	grown = [];
	frames = [];
	vi.stubGlobal('ResizeObserver', FakeResizeObserver);
});

describe('followEnd', () => {
	it('jumps to the end of the page', () => {
		const p = page(2000);
		p.follow.watch(p.el);
		p.follow.jump();
		expect(p.win.scrollY).toBe(p.end());
	});

	it('lands on the end when the page was short for a moment as it opened', () => {
		// Switching chats can empty the page and fill it again before the
		// next frame: the jump lands near the top and no resize is reported.
		const p = page(2000);
		p.follow.watch(p.el);
		p.blink(601, () => p.follow.jump());
		expect(p.win.scrollY).toBe(1);
		p.frame();
		expect(p.win.scrollY).toBe(p.end());
	});

	it('follows the end while what opened loads and lays out', () => {
		// A chat opens empty, then its messages and a draft's posters arrive.
		const p = page(600);
		p.follow.watch(p.el);
		p.follow.jump();
		p.grow(1400);
		expect(p.win.scrollY).toBe(p.end());
		p.grow(300);
		expect(p.win.scrollY).toBe(p.end());
	});

	it.each([
		{ name: 'leaves a reader who scrolled up where they are', to: 500, stays: true },
		{ name: 'still follows a reader a few pixels from the end', to: 1380, stays: false }
	])('$name', ({ to, stays }) => {
		const p = page(2000);
		p.follow.watch(p.el);
		p.follow.jump();
		p.scroll(to);
		p.grow(400);
		expect(p.win.scrollY).toBe(stays ? to : p.end());
	});

	it('follows again once the reader is back at the end', () => {
		const p = page(2000);
		p.follow.watch(p.el);
		p.follow.jump();
		p.scroll(200);
		p.scroll(p.end());
		p.grow(400);
		expect(p.win.scrollY).toBe(p.end());
	});

	it('leaves a page alone that was never jumped to the end', () => {
		const p = page(2000);
		p.follow.watch(p.el);
		p.grow(400);
		expect(p.win.scrollTo).not.toHaveBeenCalled();
	});

	it('stops when the element is gone', () => {
		const p = page(600);
		const stop = p.follow.watch(p.el);
		p.follow.jump();
		stop();
		p.grow(1400);
		expect(p.win.scrollY).toBe(0);
	});
});
