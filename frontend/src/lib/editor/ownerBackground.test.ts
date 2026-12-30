import { describe, it, expect } from 'vitest';
import { wireFixture } from '../../test/wireShape';
import { backgroundOf, withOwnerBackground } from './editorActions';
import type { TreeDashboard } from '#lib/types/layout.ts';

// Task 48: a dashboard's, tab's or folder's background set from Settings › Backgrounds (outside edit
// mode): only that background changes; a tab or folder that isn't there is refused, never added.
const img = (picture: string) => ({ kind: 'picture' as const, picture });
const dash = (): TreeDashboard => (wireFixture({
	id: 'd1', name: 'Home', path: '/home', position: 0, adminOnly: false, revision: 3, background: img('/a.jpg'),
	tabs: [{
		id: 't1', name: 'Media', stopsStatusChecks: false, background: img('/a.jpg'),
		items: [{
			id: 'f1', kind: 'folder', name: 'Outer', placement: { x: 0, y: 0, w: 8, h: 6 }, folder: { background: img('/a.jpg'), items: [{ id: 'f2', kind: 'folder', name: 'Inner', folder: { background: img('/a.jpg'), items: [], open: false, showTitle: true, stopsStatusChecks: false } }], open: false, showTitle: true, stopsStatusChecks: false }
		}]
	}]
} as unknown as TreeDashboard)) as unknown as TreeDashboard;

describe('withOwnerBackground / backgroundOf', () => {
	it('sets the one background asked for (dashboard, tab, nested folder) and leaves the rest', () => {
		const d = dash();
		const t = withOwnerBackground(d, { kind: 'tab', id: 't1' }, img('/b.jpg'));
		expect(backgroundOf(t, { kind: 'tab', id: 't1' })).toEqual({ found: true, background: img('/b.jpg') });
		expect(t.background).toEqual(img('/a.jpg'));
		expect(backgroundOf(t, { kind: 'folder', id: 'f1'  }).background).toEqual(img('/a.jpg'));
		const f = withOwnerBackground(d, { kind: 'folder', id: 'f2'  }, img('/c.jpg'));
		expect(backgroundOf(f, { kind: 'folder', id: 'f2'  }).background).toEqual(img('/c.jpg'));
		expect(backgroundOf(f, { kind: 'folder', id: 'f1'  }).background).toEqual(img('/a.jpg'));
		const top = withOwnerBackground(d, { kind: 'dashboard' }, undefined);
		expect('background' in top).toBe(false);
		// The original is untouched.
		expect(d.background).toEqual(img('/a.jpg'));
	});

	it('undefined removes the key (no picture of its own)', () => {
		const t = withOwnerBackground(dash(), { kind: 'tab', id: 't1' }, undefined);
		expect('background' in t.tabs[0]).toBe(false);
	});

	it('a tab or folder that is gone is refused, and backgroundOf says not found', () => {
		const d = dash();
		expect(() => withOwnerBackground(d, { kind: 'tab', id: 'nope' }, img('/b.jpg'))).toThrow('That tab no longer exists.');
		expect(() => withOwnerBackground(d, { kind: 'folder', id: 'nope'  }, img('/b.jpg'))).toThrow('That folder no longer exists.');
		expect(backgroundOf(d, { kind: 'folder', id: 'nope'  })).toEqual({ found: false });
		expect(backgroundOf(d, { kind: 'tab', id: 'nope' })).toEqual({ found: false });
	});
});
