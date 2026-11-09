import { describe, it, expect } from 'vitest';
import { SSEParser } from './sse';

describe('SSEParser', () => {
	it('dispatches on a blank line, with the event, data and id', () => {
		const p = new SSEParser();
		expect(p.push('id: 3\nevent: out\ndata: {"line":"hi"}\n\n')).toEqual([{ event: 'out', data: '{"line":"hi"}', id: '3' }]);
	});

	it('handles CRLF, CR and LF, and a CR at a chunk end waiting for its LF', () => {
		const p = new SSEParser();
		expect(p.push('id: 1\r\nevent: out\rdata: a\r')).toEqual([]);
		expect(p.push('\n\r\n')).toEqual([{ event: 'out', data: 'a', id: '1' }]);
	});

	it('skips comments (pings), joins multi-line data, and keeps the last id for events without one', () => {
		const p = new SSEParser();
		expect(p.push(': ping\n\nid: 7\ndata: a\ndata: b\n\ndata: c\n\n')).toEqual([
			{ event: 'message', data: 'a\nb', id: '7' },
			{ event: 'message', data: 'c', id: '7' }
		]);
	});

	it('keeps a line split across chunks', () => {
		const p = new SSEParser();
		expect(p.push('event: e')).toEqual([]);
		expect(p.push('rr\ndata: x\n')).toEqual([]);
		expect(p.push('\n')).toEqual([{ event: 'err', data: 'x', id: '' }]);
	});
});
