import { describe, expect, it } from 'vitest';
import { splitOneIcon } from './oneIcon';

describe('one stored icon string as the icon editor’s two fields', () => {
	it('splits each shape the server stores', () => {
		expect(splitOneIcon('')).toEqual({ icon: '', iconUrl: '' });
		expect(splitOneIcon(undefined)).toEqual({ icon: '', iconUrl: '' });
		expect(splitOneIcon('mdi:server')).toEqual({ icon: 'mdi:server', iconUrl: '' });
		expect(splitOneIcon('/icons/addr-1.png')).toEqual({ icon: '', iconUrl: '/icons/addr-1.png' });
		expect(splitOneIcon('/api/icons/dashboard/plex.svg')).toEqual({ icon: '', iconUrl: '/api/icons/dashboard/plex.svg' });
		// A built-in detector's slug is its packaged Dashboard Icons picture.
		expect(splitOneIcon('https://example.invalid/x.png')).toEqual({ icon: '', iconUrl: 'https://example.invalid/x.png' });
		expect(splitOneIcon('proxmox')).toEqual({ icon: '', iconUrl: '/api/icons/dashboard/proxmox.svg' });
	});
});
