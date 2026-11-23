import createClient from 'openapi-fetch';
import type { paths } from './schema';

// The typed client for the Go API. Types come from api/openapi.json through
// openapi-typescript (`make gen`); never edit schema.d.ts by hand.
export const api = createClient<paths>({ baseUrl: '' });
