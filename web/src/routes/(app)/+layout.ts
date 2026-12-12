import { requireSession } from '#lib/auth.ts';
import type { LayoutLoad } from './$types';

// Every page in the app frame needs a signed-in user; others go to sign-in.
export const load: LayoutLoad = async ({ url }) => ({ user: await requireSession(url) });
