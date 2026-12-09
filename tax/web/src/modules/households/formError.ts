// Showing a refused request in a dialog: on the field it names when the dialog has a control with
// that name (the inline error under the box), else in the error banner at the top. The server also
// names fields that have no box of their own (for example "file" for an uploaded household file, or
// "year"), and those must still be seen.
import { ApiError } from '@/api/client';
import type { FormErrorsState } from '@/components';

export function showFormError(fe: FormErrorsState, e: unknown, controls: string[] = []): void {
  if (e instanceof ApiError && e.code === 'cancelled') return;
  const message = e instanceof Error && e.message ? e.message : 'Something went wrong. Please try again.';
  if (e instanceof ApiError && e.field && controls.includes(e.field)) fe.setErrors({ [e.field]: message });
  else fe.setErrors({}, message);
}
