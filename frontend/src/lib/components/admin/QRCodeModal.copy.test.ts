import { describe, it, expect, beforeEach, vi } from 'vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';

// Task 49 (X1): QR code Copy goes through the shared copyText (it works on plain http), one wording.
const copyText = vi.hoisted(() => vi.fn(async (_t: string) => {}));
vi.mock('#lib/utils/clipboard.ts', async () => ({ ...(await vi.importActual<object>('#lib/utils/clipboard.ts')), copyText }));

import QRCodeModal from './QRCodeModal.svelte';
import { toast } from '#lib/stores/toast.ts';

const dashboard = { id: 'sample', name: 'Sample', path: '/sample-1' };
function toasts() {
	let list: Array<{ type: string; message: string }> = [];
	toast.subscribe((t) => (list = t as never))();
	return list;
}

beforeEach(() => {
	toast.clear();
	copyText.mockReset();
	copyText.mockResolvedValue(undefined);
});

describe('QRCodeModal copy', () => {
	it('copies the address with copyText and says "Copied the address"', async () => {
		render(QRCodeModal, { props: { dashboard, onClose: () => {} } });
		await fireEvent.click(await waitFor(() => screen.getByLabelText(/copy address/i)));
		await waitFor(() => expect(copyText).toHaveBeenCalledWith(expect.stringContaining('/sample-1')));
		await waitFor(() => expect(toasts().some((t) => t.type === 'success' && t.message === 'Copied the address')).toBe(true));
	});
	it('says so on the screen when copyText throws', async () => {
		copyText.mockRejectedValue(new Error('the browser refused'));
		render(QRCodeModal, { props: { dashboard, onClose: () => {} } });
		await fireEvent.click(await waitFor(() => screen.getByLabelText(/copy address/i)));
		await waitFor(() =>
			expect(toasts().some((t) => t.type === 'error' && /^Couldn't copy the address \(the browser refused\)\. Select it and press (Ctrl|Cmd)\+C\.$/.test(t.message))).toBe(true)
		);
	});
});
