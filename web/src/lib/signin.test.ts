import { describe, expect, it } from 'vitest';
import { capabilityFrom, safeReturnTo, signInPath } from './signin';

describe('safeReturnTo', () => {
	it.each([
		['/servers', '/servers'],
		['/servers?x=1', '/servers?x=1'],
		[null, '/'],
		['', '/'],
		['servers', '/'],
		['//evil.example.com', '/'],
		['https://evil.example.com/', '/'],
		['/\\evil.example.com', '/'],
		['/a\nb', '/']
	])('%j becomes %j', (input, want) => {
		expect(safeReturnTo(input)).toBe(want);
	});
});

describe('signInPath', () => {
	it('carries the page to come back to', () => {
		expect(signInPath('/servers')).toBe('/signin?returnTo=%2Fservers');
	});
	it('leaves out returnTo for the home page', () => {
		expect(signInPath('/')).toBe('/signin');
	});
});

describe('capabilityFrom', () => {
	it('reads the fragment', () => {
		expect(capabilityFrom('#abc123')).toBe('abc123');
		expect(capabilityFrom('')).toBe('');
	});
});
