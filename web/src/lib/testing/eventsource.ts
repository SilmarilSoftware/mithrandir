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
	send(type: string, data: unknown) {
		this.dispatchEvent(new MessageEvent(type, { data: JSON.stringify(data) }));
	}
}
