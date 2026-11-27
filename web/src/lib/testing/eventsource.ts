import { vi } from 'vitest';

/** Stands in for the browser's EventSource so a test can send events down the stream. */
export class FakeEventSource extends EventTarget {
	static last: FakeEventSource | undefined;
	closed = false;
	constructor(public url: string) {
		super();
		FakeEventSource.last = this;
	}
	close() {
		this.closed = true;
	}
	/** Waits for the page to open a stream, then connects it as the server would. */
	static async connect() {
		await vi.waitFor(() => {
			if (!FakeEventSource.last) throw new Error('no event stream opened');
		});
		FakeEventSource.last!.send('ready', {});
	}
	send(type: string, data: unknown) {
		this.dispatchEvent(new MessageEvent(type, { data: JSON.stringify(data) }));
	}
}
