import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/svelte';

// Task 123: the From address form's previewed picture, before it is added, has THE bigger view on hover
// (PreviewThumb), as it has once added: the name from the Name field, "From address, not added yet",
// hover, focus and Escape as everywhere else. One form for icons and backgrounds (Settings › Icons and
// › Backgrounds, the icon picker and the background picker).
const api = vi.hoisted(() => ({
	previewIconFromAddress: vi.fn(),
	addIconFromAddress: vi.fn(),
	previewBackgroundFromAddress: vi.fn(),
	addBackgroundFromAddress: vi.fn()
}));
vi.mock('#lib/utils/api.ts', async () => ({
	...(await vi.importActual<object>('#lib/utils/api.ts')),
	...api
}));

import IconFromAddress from './IconFromAddress.svelte';
import { HOVER_DELAY_MS } from '#lib/utils/hoverCard.ts';

const DATA = 'data:image/png;base64,AAAA';
const pop = () => document.querySelector('[data-preview-pop]') as HTMLElement | null;
const wait = (ms: number) => new Promise((r) => setTimeout(r, ms));

async function previewed(kind: 'icon' | 'background', address: string) {
	render(IconFromAddress, { props: { kind, onAdded: vi.fn() } });
	await fireEvent.input(screen.getByLabelText(kind === 'icon' ? "Icon's web address" : "Background's web address"), { target: { value: address } });
	await fireEvent.click(screen.getByRole('button', { name: 'Preview' }));
}

describe('IconFromAddress: the bigger view before the picture is added (Task 123)', () => {
	beforeEach(() => {
		vi.clearAllMocks();
		api.previewIconFromAddress.mockResolvedValue({ dataUrl: DATA, contentType: 'image/png', bytes: 3 });
		api.previewBackgroundFromAddress.mockResolvedValue({ dataUrl: DATA, contentType: 'image/png', bytes: 3 });
	});

	it('a background: hovering the small picture shows the bigger view, the Backgrounds list width, with the name and where it comes from; Escape closes it', async () => {
		await previewed('background', 'https://example.invalid/sky.png');
		const thumb = await screen.findByRole('button', { name: 'Preview sky' });
		expect(pop()).toBeNull();
		await fireEvent.mouseEnter(thumb);
		await wait(HOVER_DELAY_MS + 20);
		expect(pop()).not.toBeNull();
		expect(pop()!.textContent).toContain('sky');
		expect(pop()!.textContent).toContain('From address, not added yet');
		expect((pop()!.querySelector('.large') as HTMLElement).style.width).toBe('320px');
		expect(pop()!.querySelector('img')!.getAttribute('src')).toBe(DATA);
		await fireEvent.keyDown(window, { key: 'Escape' });
		expect(pop()).toBeNull();
	});

	it('an icon: focusing the small picture shows the bigger view at the icon size; Escape closes it; the name follows the Name field', async () => {
		await previewed('icon', 'https://example.invalid/img/logo.png');
		const thumb = await screen.findByRole('button', { name: 'Preview logo' });
		await fireEvent.input(screen.getByLabelText('Name'), { target: { value: 'My router' } });
		expect(screen.getByRole('button', { name: 'Preview My router' })).toBe(thumb);
		await fireEvent.focus(thumb);
		expect(pop()).not.toBeNull();
		expect(pop()!.textContent).toContain('My router');
		expect(pop()!.textContent).toContain('From address, not added yet');
		expect((pop()!.querySelector('.large') as HTMLElement).style.width).toBe('160px');
		await fireEvent.keyDown(thumb, { key: 'Escape' });
		expect(pop()).toBeNull();
	});

	it('a picture that cannot be shown has the unavailable mark, and its bigger view says the same (never blank)', async () => {
		await previewed('background', 'https://example.invalid/broken.png');
		const thumb = await screen.findByRole('button', { name: 'Preview broken' });
		await fireEvent.error(thumb.querySelector('img')!);
		expect(thumb.querySelector('img')).toBeNull();
		expect(thumb.querySelector('[role="img"]')!.getAttribute('aria-label')).toBe('Background unavailable');
		await fireEvent.focus(thumb);
		expect(pop()!.querySelector('[role="img"]')!.getAttribute('aria-label')).toBe('Background unavailable');
		expect(pop()!.textContent).toContain('broken');
	});

	it('an icon that cannot be shown says Icon unavailable', async () => {
		await previewed('icon', 'https://example.invalid/x.png');
		const thumb = await screen.findByRole('button', { name: 'Preview x' });
		await fireEvent.error(thumb.querySelector('img')!);
		expect(thumb.querySelector('[role="img"]')!.getAttribute('aria-label')).toBe('Icon unavailable');
	});
});

describe('IconFromAddress: the name follows the address (A24-6)', () => {
	beforeEach(() => {
		vi.clearAllMocks();
		api.previewIconFromAddress.mockResolvedValue({ dataUrl: DATA, contentType: 'image/png', bytes: 3 });
	});
	const again = async (address: string) => {
		await fireEvent.input(screen.getByLabelText("Icon's web address"), { target: { value: address } });
		await fireEvent.click(screen.getByRole('button', { name: 'Preview' }));
		return (await screen.findByLabelText('Name')) as HTMLInputElement;
	};

	it("another address previewed: the name HOPS filled in for the first is replaced by the new picture's", async () => {
		await previewed('icon', 'https://example.invalid/plex.png');
		expect(((await screen.findByLabelText('Name')) as HTMLInputElement).value).toBe('plex');
		expect((await again('https://example.invalid/sonarr.png')).value).toBe('sonarr');
	});

	it('a name the admin typed stays', async () => {
		await previewed('icon', 'https://example.invalid/plex.png');
		await fireEvent.input(await screen.findByLabelText('Name'), { target: { value: 'My films' } });
		expect((await again('https://example.invalid/sonarr.png')).value).toBe('My films');
	});
});
