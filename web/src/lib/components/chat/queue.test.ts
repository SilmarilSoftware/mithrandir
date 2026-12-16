import { describe, expect, it } from 'vitest';
import { busyJob, nextBatch, type Queued } from './queue';

const q = (id: number, conversationId: string, rest: Partial<Queued> = {}): Queued => ({
	id,
	conversationId,
	text: `m${id}`,
	sending: false,
	...rest
});

describe('nextBatch', () => {
	it.each([
		{ name: 'an empty queue', queue: [], want: [] },
		{
			name: 'every waiting message of the chat first in line, in order',
			queue: [q(1, 'a'), q(2, 'b'), q(3, 'a')],
			want: [1, 3]
		},
		{
			name: 'past refused messages and ones already on their way',
			queue: [q(1, 'a', { error: 'too long' }), q(2, 'a', { sending: true }), q(3, 'b'), q(4, 'a')],
			want: [3]
		},
		{
			name: 'past a message refused without a reason, as the public demo does',
			queue: [q(1, 'a', { error: '' }), q(2, 'a')],
			want: [2]
		},
		{
			name: 'nothing when every message is refused or on its way',
			queue: [q(1, 'a', { error: 'too long' }), q(2, 'b', { sending: true })],
			want: []
		}
	])('takes $name', ({ queue, want }) => {
		expect(nextBatch(queue).map((x) => x.id)).toEqual(want);
	});

	it('takes only the first waiting message when asked for one at a time', () => {
		expect(nextBatch([q(1, 'a', { error: '' }), q(2, 'a'), q(3, 'a')], true)).toEqual([q(2, 'a')]);
		expect(nextBatch([], true)).toEqual([]);
	});
});

describe('busyJob', () => {
	it.each([
		{
			name: 'the job a refusal names',
			error: { detail: 'running', errors: [{ location: 'job', value: 'j1' }] },
			want: 'j1'
		},
		{ name: 'nothing for a refusal of another kind', error: { detail: 'no model' }, want: '' },
		{
			name: 'nothing for a detail about something else',
			error: { errors: [{ location: 'body.text', value: 'x' }] },
			want: ''
		},
		{
			name: 'nothing for a job that is not an ID',
			error: { errors: [{ location: 'job', value: 7 }] },
			want: ''
		},
		{ name: 'nothing without a body', error: undefined, want: '' },
		{ name: 'nothing for a plain-text body', error: 'Bad Gateway', want: '' }
	])('reads $name', ({ error, want }) => {
		expect(busyJob(error)).toBe(want);
	});
});
