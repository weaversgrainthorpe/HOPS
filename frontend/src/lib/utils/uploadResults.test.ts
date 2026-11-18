import { describe, expect, it } from 'vitest';
import { uploadSummary } from './uploadResults';

const icons = { one: 'icon', many: 'icons' };
const backgrounds = { one: 'background', many: 'backgrounds' };

describe('uploadSummary', () => {
	it('says how many were uploaded and how many failed, in the noun given', () => {
		expect(uploadSummary([{ file: 'a', ok: true, message: '' }, { file: 'b', ok: true, message: '' }], icons)).toBe('Uploaded 2 icons.');
		expect(uploadSummary([{ file: 'a', ok: true, message: '' }, { file: 'b', ok: false, message: 'x' }], icons)).toBe('Uploaded 1 icon; 1 failed.');
		expect(uploadSummary([{ file: 'a', ok: true, message: '' }], backgrounds)).toBe('Uploaded 1 background.');
		expect(uploadSummary([{ file: 'a', ok: false, message: 'x' }], backgrounds)).toBe('The upload failed.');
		expect(uploadSummary([{ file: 'a', ok: false, message: 'x' }, { file: 'b', ok: false, message: 'x' }], icons)).toBe('All 2 uploads failed.');
	});
});
