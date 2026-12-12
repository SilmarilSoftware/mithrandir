import type { Reroute } from '@sveltejs/kit/hooks';
import { routablePath } from '#lib/shell/routes.ts';

// A URL with a malformed escape, such as a hand-typed old chat link, would
// make the router throw before any page loads. Route it by a path that
// decodes; the page still sees the URL as typed (issue #232).
export const reroute: Reroute = ({ url }) => routablePath(url.pathname);
