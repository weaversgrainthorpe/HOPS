import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

/**
 * The time zone map's files read from disk, for loadZoneMap in tests: under vitest a file imported with ?url is
 * its source path ("/src/lib/settings/zoneMap/zone-shapes.json?no-inline"), and there is no HOPS to fetch it from.
 */
export async function readMapFileFromDisk(url: string): Promise<unknown> {
	const path = url.replace(/\?.*$/, '').replace(/^\//, '');
	return JSON.parse(readFileSync(resolve(process.cwd(), path), 'utf8'));
}
