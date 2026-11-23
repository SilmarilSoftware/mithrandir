import { vi } from 'vitest';

export type Reply = { status: number; body?: unknown };
type Handler = (request: Request) => Reply | Promise<Reply>;

// stubApi replaces fetch with a table of handlers keyed by "METHOD /path".
// Unit tests use it to stand in for the Go API; any request without a handler
// fails the test. It returns the requests it saw.
export function stubApi(routes: Record<string, Handler | Reply | Reply[]>): Request[] {
	const seen: Request[] = [];
	const queues = new Map<string, Reply[]>();
	vi.stubGlobal(
		'fetch',
		vi.fn(async (request: Request) => {
			seen.push(request.clone());
			const key = `${request.method} ${new URL(request.url, 'http://localhost').pathname}`;
			const route = routes[key];
			if (!route) throw new Error(`unexpected request ${key}`);
			let reply: Reply;
			if (typeof route === 'function') reply = await route(request);
			else if (Array.isArray(route)) {
				if (!queues.has(key)) queues.set(key, [...route]);
				const queue = queues.get(key)!;
				reply = queue.length > 1 ? queue.shift()! : queue[0];
			} else reply = route;
			const body = reply.body === undefined ? null : JSON.stringify(reply.body);
			return new Response(body, {
				status: reply.status,
				headers: body ? { 'Content-Type': 'application/json' } : {}
			});
		})
	);
	return seen;
}
