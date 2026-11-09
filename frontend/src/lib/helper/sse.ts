// Server-sent events, read from a fetch body (EventSource can't send Last-Event-ID on a first
// connect, set headers, or tell an HTTP refusal from a dropped stream, so HOPS reads them itself).

export interface SSEMessage {
	event: string;
	data: string;
	id: string;
}

/**
 * An SSE parser per the HTML spec's event-stream rules: lines end with CRLF,
 * LF or CR (a CR at a chunk's end waits to see whether LF follows); ':' lines
 * are comments (HOPS's pings); a blank line dispatches; the last id carries
 * over to events without one.
 */
export class SSEParser {
	private buf = '';
	private data: string[] = [];
	private event = '';
	private lastId = '';

	push(chunk: string): SSEMessage[] {
		const out: SSEMessage[] = [];
		const buf = this.buf + chunk;
		let start = 0;
		for (let i = 0; i < buf.length; i++) {
			const c = buf[i];
			if (c !== '\n' && c !== '\r') continue;
			if (c === '\r' && i + 1 === buf.length) break; // wait: LF may follow in the next chunk
			const line = buf.slice(start, i);
			if (c === '\r' && buf[i + 1] === '\n') i++;
			start = i + 1;
			this.line(line, out);
		}
		this.buf = buf.slice(start);
		return out;
	}

	private line(line: string, out: SSEMessage[]) {
		if (line === '') {
			if (this.data.length > 0) {
				out.push({ event: this.event || 'message', data: this.data.join('\n'), id: this.lastId });
			}
			this.data = [];
			this.event = '';
			return;
		}
		if (line.startsWith(':')) return;
		const colon = line.indexOf(':');
		const field = colon < 0 ? line : line.slice(0, colon);
		let value = colon < 0 ? '' : line.slice(colon + 1);
		if (value.startsWith(' ')) value = value.slice(1);
		if (field === 'data') this.data.push(value);
		else if (field === 'event') this.event = value;
		else if (field === 'id' && !value.includes('\0')) this.lastId = value;
	}
}
