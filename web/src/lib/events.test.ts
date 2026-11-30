import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { connectTimeout, JobFollower, type Job } from './events';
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

	it('gives up when the stream does not connect in time', async () => {
		vi.useFakeTimers();
		const f = new JobFollower(() => {});
		const connected = f.connect();
		await vi.advanceTimersByTimeAsync(connectTimeout);
		expect(await connected).toBe(false);
		expect(FakeEventSource.last!.closed).toBe(true);
	});
});
