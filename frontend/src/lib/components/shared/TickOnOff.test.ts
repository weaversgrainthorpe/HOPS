import { describe, it, expect } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/svelte';
import TickOnOff from './TickOnOff.svelte';

describe('TickOnOff', () => {
	it('the word always says what the box says, and the box has its name', async () => {
		render(TickOnOff, { props: { id: 't', label: 'Title bar', checked: true } });
		const box = screen.getByRole('checkbox', { name: 'Title bar' }) as HTMLInputElement;
		expect(box.checked).toBe(true);
		expect(box.closest('label')!.textContent!.trim()).toBe('On');
		await fireEvent.click(box);
		expect(box.checked).toBe(false);
		expect(box.closest('label')!.textContent!.trim()).toBe('Off');
	});
});
