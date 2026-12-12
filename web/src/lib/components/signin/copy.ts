import type { SignInKind } from '#lib/signin.ts';

// The words each kind of sign-in page uses, kept apart from the page logic so
// they are easy to change.
export const headings: Record<SignInKind, string> = {
	login: 'Sign in',
	member: 'Accept your invitation'
};

export const intros: Record<SignInKind, string> = {
	login: 'Sign in with the Plex account you use on your server.',
	member: 'Sign in with your Plex account to join this Mithrandir.'
};

// Before anyone has set Mithrandir up, signing in makes the Plex server's
// owner its admin.
export const setup = {
	heading: 'Set up Mithrandir',
	intro:
		'Sign in with the Plex account that owns your Plex server. That account becomes this Mithrandir’s admin, and can invite everyone else.',
	notOwner:
		'This Plex account doesn’t own a Plex server. Sign in with the account that owns the server you want Mithrandir to use.',
	wrongAddress: 'Open Mithrandir at its IP address to set it up.',
	wrongAddressHelp:
		'For safety, Mithrandir is set up from its IP address or home network name, such as http://192.168.1.10:8484. Once you’re the admin, you can add this address in Settings > Network.'
};

// What to do about an invitation link the server no longer accepts.
export const deadLinkHelp =
	'Ask your admin for a new invitation. If you already accepted this one, sign in instead.';
