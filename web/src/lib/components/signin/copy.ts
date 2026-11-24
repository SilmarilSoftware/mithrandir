import type { SignInKind } from '$lib/signin';

// The words each kind of sign-in page uses, kept apart from the page logic so
// they are easy to change.
export const headings: Record<SignInKind, string> = {
	login: 'Sign in',
	setup: 'Set up Mithrandir',
	member: 'Accept your invitation'
};

export const intros: Record<SignInKind, string> = {
	login: 'Sign in with the Plex account you use on your server.',
	setup: 'Sign in with your Plex account to become this instance’s admin.',
	member: 'Sign in with your Plex account to join this Mithrandir.'
};

// What to do about a setup or invitation link the server no longer accepts.
export const deadLinkHelp: Record<Exclude<SignInKind, 'login'>, string> = {
	setup:
		'If you already set up Mithrandir, sign in instead. Otherwise restart it and open the new setup link from its log.',
	member: 'Ask your admin for a new invitation. If you already accepted this one, sign in instead.'
};
