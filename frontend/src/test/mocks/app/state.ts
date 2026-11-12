// Stand-in for SvelteKit's $app/state in unit tests; a test that needs params mocks this module.
export const page = { params: {} as Record<string, string>, url: new URL('http://localhost/') };
