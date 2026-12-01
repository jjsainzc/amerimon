/** Converts a raw EchoLink number to the seven-digit app_rpt destination. */
export function echoLinkDestination(value: string): string | null {
  const number = value.trim();
  if (/^3\d{6}$/.test(number) && number !== '3000000') { return number; }
  if (!/^\d{1,6}$/.test(number) || Number(number) === 0) { return null; }
  return `3${number.padStart(6, '0')}`;
}
