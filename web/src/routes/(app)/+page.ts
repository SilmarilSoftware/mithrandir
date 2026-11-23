import { redirect } from '@sveltejs/kit';

// Libraries is the home page.
export const load = () => redirect(307, '/libraries');
