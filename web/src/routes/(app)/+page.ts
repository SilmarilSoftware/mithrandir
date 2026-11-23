import { redirect } from '@sveltejs/kit';

// Servers is the home page until the library pages arrive.
export const load = () => redirect(307, '/servers');
