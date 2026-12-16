// A chat scrolls with the window and its composer stays pinned to the
// bottom, so the latest message is the end of the page.

/** How near the end of the page still counts as at the end, in pixels. */
const slack = 32;

/**
 * Keeps the window on the end of the page. `jump` scrolls to the end, such
 * as when a chat opens. While the reader stays at the end, it is followed
 * as the watched element grows: a conversation that loads after it opens,
 * a notice above it, a reply streaming in. Scrolling up stops following
 * until the reader scrolls back down to the end.
 */
export function followEnd(win: Window = window) {
	const root = win.document.documentElement;
	let following = false;
	let lastY = 0;

	const atEnd = () => win.scrollY + win.innerHeight >= root.scrollHeight - slack;
	function toEnd() {
		win.scrollTo({ top: root.scrollHeight, behavior: 'instant' });
		lastY = win.scrollY;
	}

	function onscroll() {
		const y = win.scrollY;
		if (atEnd()) following = true;
		else if (y < lastY) following = false;
		lastY = y;
	}

	return {
		/**
		 * Scrolls to the end and follows it. It scrolls again after the next
		 * frame: switching chats can empty the page and fill it again before
		 * then, which leaves the jump near the top while a resize observer,
		 * seeing the same size from frame to frame, reports nothing.
		 */
		jump() {
			following = true;
			toEnd();
			win.requestAnimationFrame(() => {
				if (following) toEnd();
			});
		},
		/** An attachment: follows the end while the element grows. */
		watch(el: HTMLElement) {
			lastY = win.scrollY;
			const observer = new ResizeObserver(() => {
				if (following) toEnd();
			});
			observer.observe(el);
			win.addEventListener('scroll', onscroll, { passive: true });
			return () => {
				observer.disconnect();
				win.removeEventListener('scroll', onscroll);
			};
		}
	};
}
