import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { setSession } from '#lib/session.svelte.ts';
import {
	connectTimeout,
	JobFollower,
	lostTrack,
	readBackDelays,
	subscribeJobs,
	type Job
} from './events';
import { FakeEventSource } from './testing/eventsource';
import { stubApi } from './testing/fetch';

const job = (over: Partial<Job> = {}): Job => ({
	id: 'j1',
	type: 'output.update',
	status: 'queued',
	attempts: 0,
	progressDone: 0,
	progressTotal: 0,
	...over
});
const get = 'GET /api/v1/jobs/j1';

beforeEach(() => {
	FakeEventSource.last = undefined;
	vi.stubGlobal('EventSource', FakeEventSource);
});
afterEach(() => {
	vi.useRealTimers();
	vi.unstubAllGlobals();
});

describe('JobFollower', () => {
	it('passes on the events of the job it follows, including ones sent before it knew the ID', async () => {
		stubApi({});
		const seen: Job[] = [];
		const f = new JobFollower((j) => seen.push(j));
		const connected = f.connect();
		await FakeEventSource.connect();
		expect(await connected).toBe(true);
		FakeEventSource.last!.send('job', job({ status: 'running' }));
		FakeEventSource.last!.send('job', job({ id: 'other', status: 'running' }));
		f.follow(job());
		FakeEventSource.last!.send('job', job({ status: 'succeeded' }));
		expect(seen.map((j) => j.status)).toEqual(['running', 'succeeded']);
		f.stop();
		expect(FakeEventSource.last!.closed).toBe(true);
	});

	it('reads the job back after the stream reconnects mid-job', async () => {
		const seen = stubApi({ [get]: { status: 200, body: { job: job({ status: 'succeeded' }) } } });
		const updates: Job[] = [];
		const f = new JobFollower((j) => updates.push(j));
		const connected = f.connect();
		await FakeEventSource.connect();
		await connected;
		f.follow(job());
		expect(seen).toHaveLength(0);
		// The stream dropped; the job ended while it was down, and EventSource
		// reconnected on its own.
		FakeEventSource.last!.send('ready', {});
		await vi.waitFor(() => expect(updates.map((j) => j.status)).toEqual(['queued', 'succeeded']));
		expect(seen.map((r) => new URL(r.url, 'http://localhost').pathname)).toEqual([
			'/api/v1/jobs/j1'
		]);
	});

	it('reads the job back when the stream reconnected before the job was known', async () => {
		stubApi({ [get]: { status: 200, body: { job: job({ status: 'failed', error: 'gone' }) } } });
		const updates: Job[] = [];
		const f = new JobFollower((j) => updates.push(j));
		const connected = f.connect();
		await FakeEventSource.connect();
		await connected;
		FakeEventSource.last!.send('ready', {});
		f.follow(job());
		await vi.waitFor(() => expect(updates.map((j) => j.status)).toEqual(['queued', 'failed']));
	});

	it('does not read back a job that already ended', async () => {
		const seen = stubApi({});
		const f = new JobFollower(() => {});
		const connected = f.connect();
		await FakeEventSource.connect();
		await connected;
		FakeEventSource.last!.send('ready', {});
		f.follow(job({ status: 'succeeded' }));
		expect(seen).toHaveLength(0);
	});

	it('passes nothing on once stopped', async () => {
		stubApi({ [get]: { status: 200, body: { job: job({ status: 'running' }) } } });
		const updates: Job[] = [];
		const f = new JobFollower((j) => updates.push(j));
		const connected = f.connect();
		await FakeEventSource.connect();
		await connected;
		f.follow(job());
		FakeEventSource.last!.send('ready', {});
		f.stop();
		FakeEventSource.last!.send('job', job({ status: 'succeeded' }));
		await Promise.resolve();
		expect(updates.map((j) => j.status)).toEqual(['queued']);
	});

	// Connects a follower, follows the job, then has the stream reconnect, as
	// when the network blipped: the follower reads the job back.
	async function reconnected(onjob: (j: Job) => void, onlost: (m: string) => void) {
		const f = new JobFollower(onjob, onlost);
		const connected = f.connect();
		await FakeEventSource.connect();
		await connected;
		f.follow(job());
		FakeEventSource.last!.send('ready', {});
		return f;
	}
	const totalDelay = readBackDelays.reduce((a, b) => a + b, 0);

	it('retries a failed read-back, then passes on the job', async () => {
		vi.useFakeTimers();
		const seen = stubApi({
			[get]: [{ status: 503 }, { status: 200, body: { job: job({ status: 'succeeded' }) } }]
		});
		const updates: Job[] = [];
		const lost = vi.fn();
		await reconnected((j) => updates.push(j), lost);
		await vi.advanceTimersByTimeAsync(readBackDelays[0]);
		expect(updates.map((j) => j.status)).toEqual(['queued', 'succeeded']);
		expect(seen).toHaveLength(2);
		await vi.advanceTimersByTimeAsync(totalDelay);
		expect(lost).not.toHaveBeenCalled();
		expect(seen).toHaveLength(2);
	});

	it.each([
		['the server fails', () => ({ status: 500 })],
		[
			'the network is down',
			() => {
				throw new TypeError('Failed to fetch');
			}
		]
	])('says it lost track of the job when every read-back fails because %s', async (_, reply) => {
		vi.useFakeTimers();
		const seen = stubApi({ [get]: reply });
		const updates: Job[] = [];
		const lost = vi.fn();
		await reconnected((j) => updates.push(j), lost);
		await vi.advanceTimersByTimeAsync(totalDelay);
		expect(seen).toHaveLength(readBackDelays.length + 1);
		expect(lost).toHaveBeenCalledExactlyOnceWith(lostTrack);
		expect(updates.map((j) => j.status)).toEqual(['queued']);
	});

	it('stops reading back once an event for the job arrives', async () => {
		vi.useFakeTimers();
		const seen = stubApi({ [get]: { status: 500 } });
		const updates: Job[] = [];
		const lost = vi.fn();
		await reconnected((j) => updates.push(j), lost);
		await vi.advanceTimersByTimeAsync(0);
		FakeEventSource.last!.send('job', job({ status: 'running' }));
		await vi.advanceTimersByTimeAsync(totalDelay);
		expect(seen).toHaveLength(1);
		expect(lost).not.toHaveBeenCalled();
		expect(updates.map((j) => j.status)).toEqual(['queued', 'running']);
	});

	it('stops reading back once stopped', async () => {
		vi.useFakeTimers();
		const seen = stubApi({ [get]: { status: 500 } });
		const lost = vi.fn();
		const f = await reconnected(() => {}, lost);
		await vi.advanceTimersByTimeAsync(0);
		f.stop();
		await vi.advanceTimersByTimeAsync(totalDelay);
		expect(seen).toHaveLength(1);
		expect(lost).not.toHaveBeenCalled();
	});

	it('gives up when the stream does not connect in time', async () => {
		vi.useFakeTimers();
		const f = new JobFollower(() => {});
		const connected = f.connect();
		await vi.advanceTimersByTimeAsync(connectTimeout);
		expect(await connected).toBe(false);
		expect(FakeEventSource.last!.closed).toBe(true);
	});
});

describe('an event stream on the public demo', () => {
	it('asks whether the demo started afresh when it drops', async () => {
		setSession({ id: 'u1', username: 'mike', displayName: 'Mike', role: 'admin' }, 'tok', {
			resetsAt: '2026-12-16T03:00:00Z',
			prompts: []
		});
		try {
			const seen = stubApi({
				'GET /api/v1/auth/session': {
					status: 200,
					body: {
						user: { id: 'u1', username: 'mike', displayName: 'Mike', role: 'admin' },
						csrfToken: 'tok',
						demo: { resetsAt: '2026-12-16T03:00:00Z', prompts: [] }
					}
				}
			});
			const close = subscribeJobs(
				() => {},
				() => {}
			);
			FakeEventSource.last!.dispatchEvent(new Event('error'));
			await vi.waitFor(() => expect(seen).toHaveLength(1));
			expect(new URL(seen[0].url).pathname).toBe('/api/v1/auth/session');
			close();
		} finally {
			setSession(null);
		}
	});
});
