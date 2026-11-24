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
		for (const u of ['ssh://admin@192.0.2.9', 'https://example.com/a?keyboard=1#section', 'https://example.com/p%20q?x=%2F', '/icons/a.png']) {
			expect(maskUrlSecrets(u)).toBe(u);
		}
	});
});
