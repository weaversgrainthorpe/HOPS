import { describe, it, expect } from 'vitest';
import { maskUrlSecrets } from './urlSecrets';

// Task 166: a password or key is never quoted in a message (the same rule as the server's
// configdoc.StripURLSecrets).
describe('maskUrlSecrets', () => {
	it('takes out a user:password@ and the key, token and password parameters, keeping the rest', () => {
		expect(maskUrlSecrets('https://admin:hunter2@sonarr.example.com/?apikey=K&x=1')).toBe('https://sonarr.example.com/?x=1');
		expect(maskUrlSecrets('https://cdn.example.com/a.png?API_KEY=1&Api-Key=2&access_token=3&auth=4&password=5&pass=6&secret=7&sig=8&signature=9&key=10&token=11&size=64')).toBe(
			'https://cdn.example.com/a.png?size=64'
		);
		expect(maskUrlSecrets('https://example.com/#access_token=t&state=1')).toBe('https://example.com/#state=1');
		expect(maskUrlSecrets('https://example.com/app#/p?token=t')).toBe('https://example.com/app#/p');
	});
	it('leaves an address with no secret exactly as it is', () => {
		for (const u of ['ssh://admin@192.0.2.9', 'https://example.com/a?keyboard=1#section', 'https://example.com/p%20q?x=%2F', '/pictures/a.png']) {
			expect(maskUrlSecrets(u)).toBe(u);
		}
	});
});

// The page's copy of THE rule is the server's (logbuf.IsSensitiveParam): the same lists, and the same
// answer for every case in the shared table.
import table from '../../../../backend/internal/logbuf/testdata/sensitive_params.json';
import { isSensitiveParam, SENSITIVE_LAST_WORDS, SENSITIVE_PARAMS, SENSITIVE_PARTS, SENSITIVE_SUFFIXES, SENSITIVE_WORDS } from './urlSecrets';

describe('isSensitiveParam is the server rule', () => {
	it('has the same lists', () => {
		expect(SENSITIVE_PARTS).toEqual(table.parts);
		expect(SENSITIVE_SUFFIXES).toEqual(table.suffixes);
		expect(SENSITIVE_WORDS).toEqual(table.words);
		expect([...SENSITIVE_PARAMS].sort()).toEqual(table.params);
		expect(SENSITIVE_LAST_WORDS).toEqual(table.lastWords);
	});
	it.each(Object.entries(table.cases))('%s → %s', (name, want) => {
		expect(isSensitiveParam(name)).toBe(want);
	});
	it('masks the names the review found', () => {
		expect(maskUrlSecrets('https://plex.example.com/web?X-Plex-Token=S&page=1&api_token=S&passwd=S&jwt=S')).toBe('https://plex.example.com/web?page=1');
	});
});
