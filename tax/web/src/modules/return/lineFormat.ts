/** A small set of IRS rows carries rates or counts in the calculator's legacy numeric slots.
 * This only formats their declared units; the server still supplies every tax result. */
export function formatReturnLine(ref: string, value: number): string {
  const [instance, key] = ref.split(':');
  const form = instance?.split(/[#@]/)[0];
  if (form === 'f2441' && key === '8') return (value / 100).toFixed(2);
  if (form === 'f8880' && key === '9') return (value / 10).toFixed(1);
  if (form === 'f8863' && key?.startsWith('ws.ratio.')) return (value / 1000).toFixed(3);
  if (key === 'ws.eic.children' || (form === 'f1040sei' && /^[36]\.child\d+$/.test(key))) return String(value);
  return new Intl.NumberFormat('en-US', { style: 'currency', currency: 'USD', maximumFractionDigits: 0 }).format(value);
}

export function formatExplanationInput(ref: string | undefined, cents: number): string {
  if (ref && !formatReturnLine(ref, 0).includes('$')) return formatReturnLine(ref, cents / 100);
  return new Intl.NumberFormat('en-US', { style: 'currency', currency: 'USD' }).format(cents / 100);
}
