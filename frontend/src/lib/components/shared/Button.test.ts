import { describe, it, expect, vi } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/svelte';
import userEvent from '@testing-library/user-event';
import { createRawSnippet } from 'svelte';
import Button from './Button.svelte';

// Helper to create a Snippet from a string for testing children
function textSnippet(text: string) {
	return createRawSnippet(() => ({
		render: () => `<span>${text}</span>`
	}));
}

describe('Button component', () => {
	it('renders the children content', () => {
		render(Button, { props: { children: textSnippet('Click me') } });
		expect(screen.getByRole('button')).toHaveTextContent('Click me');
	});

	it('defaults to primary variant', () => {
		const { container } = render(Button, { props: { children: textSnippet('Btn') } });
		expect(container.querySelector('button')).toHaveClass('btn-primary');
	});

	it('applies the requested variant class', () => {
		const { container } = render(Button, {
			props: { variant: 'danger', children: textSnippet('Delete') }
		});
		expect(container.querySelector('button')).toHaveClass('btn-danger');
	});

	it('draws small as the shared .btn-sm, medium as the plain kind', () => {
		const small = render(Button, { props: { size: 'small', children: textSnippet('Small') } });
		expect(small.container.querySelector('button')).toHaveClass('btn-sm');
		const medium = render(Button, { props: { children: textSnippet('Medium') } });
		expect(medium.container.querySelector('button')).not.toHaveClass('btn-sm');
	});

	it('applies full-width modifier', () => {
		const { container } = render(Button, {
			props: { fullWidth: true, children: textSnippet('Wide') }
		});
		expect(container.querySelector('button')).toHaveClass('full-width');
	});

	it('disabled prop disables the button', () => {
		render(Button, { props: { disabled: true, children: textSnippet('No') } });
		expect(screen.getByRole('button')).toBeDisabled();
	});

	it('loading prop disables the button', () => {
		render(Button, { props: { loading: true, children: textSnippet('Wait') } });
		expect(screen.getByRole('button')).toBeDisabled();
	});

	it('loading prop adds loading class', () => {
		const { container } = render(Button, {
			props: { loading: true, children: textSnippet('Wait') }
		});
		expect(container.querySelector('button')).toHaveClass('loading');
	});

	it('fires onclick when clicked', async () => {
		const handler = vi.fn();
		render(Button, { props: { onclick: handler, children: textSnippet('Click') } });

		await fireEvent.click(screen.getByRole('button'));
		expect(handler).toHaveBeenCalledOnce();
	});

	it('does not fire onclick when disabled (using realistic user interaction)', async () => {
		const user = userEvent.setup();
		const handler = vi.fn();
		render(Button, {
			props: { onclick: handler, disabled: true, children: textSnippet('Click') }
		});

		// userEvent respects the `disabled` attribute (unlike fireEvent.click)
		await user.click(screen.getByRole('button'));
		expect(handler).not.toHaveBeenCalled();
	});

	it('renders with submit type when specified', () => {
		render(Button, { props: { type: 'submit', children: textSnippet('Submit') } });
		expect(screen.getByRole('button')).toHaveAttribute('type', 'submit');
	});

	it('defaults to button type', () => {
		render(Button, { props: { children: textSnippet('Btn') } });
		expect(screen.getByRole('button')).toHaveAttribute('type', 'button');
	});

	it('applies custom class alongside built-in classes', () => {
		const { container } = render(Button, {
			props: { class: 'my-custom', children: textSnippet('X') }
		});
		const btn = container.querySelector('button');
		expect(btn).toHaveClass('btn-primary');
		expect(btn).toHaveClass('my-custom');
	});
});

describe('T6: the one disabled look — dimmed and greyed, never a dashed edge', async () => {
	const { readFileSync } = await import('node:fs');
	const { join, resolve } = await import('node:path');
	const { contrastRatio } = await import('$lib/utils/colorContrast');
	const { TEXT_PRIMARY, THEME_PRESET_IDS, themeTokens } = await import('$lib/stores/theme');
	const src = (f: string) => readFileSync(join(resolve(process.cwd(), 'src'), f), 'utf8');
	const app = src('app.css');

	it('no disabled rule anywhere draws a dashed outline; every one dims by the shared token', () => {
		const files = [
			'app.css', 'lib/components/shared/Button.svelte', 'lib/components/admin/BackupsPanel.svelte',
			'lib/components/editor/SelectionBar.svelte', 'lib/components/editor/NodeContextMenu.svelte',
			'lib/components/tabbar/TabRail.svelte', 'lib/components/Navbar.svelte', 'lib/components/LoginDialog.svelte',
			'lib/components/shared/PasswordField.svelte', 'lib/components/shared/SizeSlider.svelte',
			'lib/components/admin/BackgroundSection.svelte', 'lib/components/editor/DestinationTree.svelte'
		];
		for (const f of files) {
			const css = src(f);
			// Each rule whose selector says disabled.
			for (const m of css.matchAll(/([^{}]*(?::disabled|aria-disabled[^\]]*\])[^{}]*)\{([^}]*)\}/g)) {
				expect(m[2], `${f}: ${m[1].trim()}`).not.toMatch(/dashed/);
				// A one-off fade is the shared token (review fix 5), never its own number.
				expect(m[2], `${f}: ${m[1].trim()}`).not.toMatch(/opacity:\s*0?\.\d/);
				expect(m[2], `${f}: ${m[1].trim()}`).not.toMatch(/cursor:\s*default/);
			}
		}
		expect(app).toMatch(/--disabled-opacity:\s*0\.45;/);
		// A disabled secondary button has no fill, a thin edge (review fix 3).
		expect(app).toMatch(/\.btn-secondary:disabled,\s*\.btn-secondary\[aria-disabled="true"\] \{\s*background: transparent;\s*box-shadow: inset 0 0 0 1px var\(--field-border\);/);
		expect(app).not.toMatch(/--disabled-edge/);
		const rule = app.match(/button:disabled,\s*button\[aria-disabled="true"\]\s*\{([^}]*)\}/)![1];
		expect(rule).toMatch(/opacity: var\(--disabled-opacity\)/);
		expect(rule).toMatch(/cursor: not-allowed/);
		expect(rule).not.toMatch(/outline/); // the normal focus ring shows on a focusable disabled button
	});

	it('dimmed by its preset\'s token (the lowest from 0.45 that reads), a disabled button\'s text stays >= 3:1 on its grey fill, the bare surfaces and the bar', () => {
		const hex = (c: number[]) => '#' + c.map((v) => Math.round(v).toString(16).padStart(2, '0')).join('');
		const rgb = (h: string) => [1, 3, 5].map((i) => parseInt(h.slice(i, i + 2), 16));
		for (const id of THEME_PRESET_IDS) {
			for (const mode of ['light', 'dark'] as const) {
				const t = themeTokens(id, mode)!;
				const o = Number(t['--disabled-opacity']);
				expect(o, `${id}/${mode}`).toBeGreaterThanOrEqual(0.45);
				expect(o, `${id}/${mode}`).toBeLessThanOrEqual(0.7);
				const over = (fg: string, bg: string) => hex(rgb(fg).map((v, i) => v * o + rgb(bg)[i] * (1 - o)));
				for (const bg of ['--bg-tertiary', '--bg-primary', '--bg-secondary']) {
					expect(contrastRatio(over(TEXT_PRIMARY[mode], t[bg]), t[bg]), `${id}/${mode} on ${bg}`).toBeGreaterThanOrEqual(3);
				}
				const bar = t['--accent-solid'];
				expect(contrastRatio(over(TEXT_PRIMARY[mode], bar), over(t['--bg-primary'], bar)), `${id}/${mode} on the bar`).toBeGreaterThanOrEqual(3);
				// The lowest: one step dimmer would fall below 3:1 somewhere (unless it is already at the floor).
				if (o > 0.45) {
					const d = o - 0.05;
					const under = (fg: string, bg: string) => hex(rgb(fg).map((v, i) => v * d + rgb(bg)[i] * (1 - d)));
					const worst = Math.min(
						...['--bg-tertiary', '--bg-primary', '--bg-secondary'].map((bg) => contrastRatio(under(TEXT_PRIMARY[mode], t[bg]), t[bg])),
						contrastRatio(under(TEXT_PRIMARY[mode], bar), under(t['--bg-primary'], bar))
					);
					expect(worst, `${id}/${mode}: ${d} would be too faint`).toBeLessThan(3);
				}
			}
		}
	});
});
