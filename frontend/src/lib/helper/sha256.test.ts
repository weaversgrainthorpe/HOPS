// The SHA-256 and HMAC the helper client uses to check the helper's proof,
// checked against Node's own crypto on fixed and random inputs.
import { describe, it, expect } from 'vitest';
import { createHash, createHmac, randomBytes } from 'node:crypto';
import { sha256, hmacSha256, toHex, fromHex, utf8 } from './sha256';

describe('sha256', () => {
	it('matches the standard test vectors', () => {
		expect(toHex(sha256(utf8('')))).toBe('e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855');
		expect(toHex(sha256(utf8('abc')))).toBe('ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad');
		expect(toHex(sha256(utf8('abcdbcdecdefdefgefghfghighijhijkijkljklmklmnlmnomnopnopq')))).toBe(
			'248d6a61d20638b8e5c026930c3e6039a33ce45964ff2167f6ecedd419db06c1'
		);
	});

	it('matches Node for every length around the block boundaries, and random data', () => {
		for (let n = 0; n < 200; n++) {
			const b = randomBytes(n);
			expect(toHex(sha256(b))).toBe(createHash('sha256').update(b).digest('hex'));
		}
		const big = randomBytes(100_000);
		expect(toHex(sha256(big))).toBe(createHash('sha256').update(big).digest('hex'));
	});
});

describe('hmacSha256', () => {
	it('matches RFC 4231 test case 2', () => {
		expect(toHex(hmacSha256(utf8('Jefe'), utf8('what do ya want for nothing?')))).toBe(
			'5bdcc146bf60754e6a042426089575c75a003f089d2739839dec58b964ec3843'
		);
	});

	it('matches Node for short, block-sized and long keys', () => {
		for (const kl of [0, 1, 32, 63, 64, 65, 200]) {
			const key = randomBytes(kl);
			const msg = randomBytes(kl * 3 + 7);
			expect(toHex(hmacSha256(key, msg))).toBe(createHmac('sha256', key).update(msg).digest('hex'));
		}
	});
});

describe('hex and utf8', () => {
	it('round-trips hex and encodes text as UTF-8', () => {
		const b = randomBytes(40);
		expect(toHex(fromHex(toHex(b)))).toBe(b.toString('hex'));
		expect(Array.from(utf8('é✓'))).toEqual(Array.from(Buffer.from('é✓', 'utf8')));
	});
});
