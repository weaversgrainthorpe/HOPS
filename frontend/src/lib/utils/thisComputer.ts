/**
 * Whether HOPS is open at an address that only this computer can open: localhost, a 127.x address or [::1]
 * (`hostname` as window.location gives it). Any other name or address is taken as one that others can open:
 * nothing is guessed.
 */
export function opensOnlyOnThisComputer(hostname: string): boolean {
  return hostname === 'localhost' || hostname === '[::1]' || /^127(\.\d{1,3}){3}$/.test(hostname);
}
