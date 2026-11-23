export type SignInKind = 'login' | 'setup' | 'member';

// safeReturnTo keeps a returnTo only when it is a path on this site, the same
// rule the server applies (ADR 0007), so a crafted link cannot send a person
// elsewhere after sign-in. Anything else becomes '/'.
export function safeReturnTo(value: string | null | undefined): string {
	if (!value || !value.startsWith('/') || value.startsWith('//')) return '/';
	// eslint-disable-next-line no-control-regex
	if (/[\\\u0000-\u001f\u007f]/.test(value)) return '/';
	return value;
}

// signInPath is where a signed-out person goes to sign in before seeing path.
export function signInPath(path: string): string {
	const returnTo = safeReturnTo(path);
	return returnTo === '/' ? '/signin' : `/signin?returnTo=${encodeURIComponent(returnTo)}`;
}

// capabilityFrom reads a setup or invitation link's capability from its URL
// fragment, which never reaches the server's logs.
export function capabilityFrom(hash: string): string {
	return decodeURIComponent(hash.replace(/^#/, '')).trim();
}
