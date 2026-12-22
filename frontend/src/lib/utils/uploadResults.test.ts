import { describe, expect, it } from 'vitest';
import { uploadSummary } from './uploadResults';

const icons = { one: 'icon', many: 'icons' };
const backgrounds = { one: 'background', many: 'backgrounds' };

describe('uploadSummary', () => {
	it('says how many were uploaded and how many failed, in the noun given', () => {
		expect(uploadSummary([{ file: 'a', ok: true, message: '' }, { file: 'b', ok: true, message: '' }], icons)).toBe('Uploaded 2 icons.');
		expect(uploadSummary([{ file: 'a', ok: true, message: '' }, { file: 'b', ok: false, message: 'x' }], icons)).toBe("Uploaded 1 icon; couldn't upload 1.");
		expect(uploadSummary([{ file: 'a', ok: true, message: '' }], backgrounds)).toBe('Uploaded 1 background.');
		expect(uploadSummary([{ file: 'a', ok: false, message: 'x' }], backgrounds)).toBe('Couldn\'t upload "a".');
		expect(uploadSummary([{ file: 'a', ok: false, message: 'x' }, { file: 'b', ok: false, message: 'x' }], icons)).toBe("Couldn't upload any of the 2 files.");
	});
});

describe('uploadSummary over 999 files', () => {
	it('groups the digits, as every count in HOPS (formatCount)', () => {
		const many = (ok: number, bad: number) => [
			...Array.from({ length: ok }, (_, i) => ({ file: `ok${i}`, ok: true, message: '' })),
			...Array.from({ length: bad }, (_, i) => ({ file: `bad${i}`, ok: false, message: 'x' }))
		];
		expect(uploadSummary(many(1200, 0), icons)).toBe('Uploaded 1,200 icons.');
		expect(uploadSummary(many(1500, 1001), icons)).toBe("Uploaded 1,500 icons; couldn't upload 1,001.");
		expect(uploadSummary(many(0, 1001), backgrounds)).toBe("Couldn't upload any of the 1,001 files.");
	});
});
